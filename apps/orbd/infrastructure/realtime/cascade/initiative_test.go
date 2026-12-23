package cascade

import (
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestInitiativeBeforeDelivery(t *testing.T) {
	for _, work := range []bool{false, true} {
		mode := "conversation"
		if work {
			mode = "work"
		}
		t.Run(mode, func(t *testing.T) {
			const promise = "I will do it now."
			const question = "Which hour did you mean?"
			const release = `{"decision":"release"}`
			model := &scriptModel{script: [][]llm.Delta{
				{{Text: `{"mode":"` + mode + `"}`, Done: true}},
				{{Text: promise}, {Done: true}},
				{{Text: `{"decision":"withhold"}`, Done: true}},
			}}
			request := "You marked the..."
			if work {
				request = "Research this report."
				model.script = append(model.script, []llm.Delta{{Text: promise, Done: true, ToolCalls: []llm.ToolCall{{ID: "job", Name: realtime.ToolSpawnThinking, Arguments: "{}"}}}})
			} else {
				model.script = append(model.script, []llm.Delta{{Text: question, Done: true}}, []llm.Delta{{Text: release, Done: true}})
			}
			p := &Provider{model: model, ear: &fakeEar{}, voice: fakeSpeech{}, close: func() {}}
			conn, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}, {Name: realtime.ToolSpawnThinking}}})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			s := conn.(*session)
			s.mu.Lock()
			if !work {
				s.canvas = canvasState{LastPoint: "weather at four", recent: true}
			}
			s.mu.Unlock()
			if err := s.SendText(request); err != nil {
				t.Fatal(err)
			}
			var text strings.Builder
			calls := 0
			timeout := time.After(3 * time.Second)
			for {
				select {
				case <-timeout:
					t.Fatal("timeout")
				case e, ok := <-s.Events():
					if !ok {
						t.Fatal("closed")
					}
					switch e.Kind {
					case realtime.ToolCall:
						calls++
						if !work || e.Tool != realtime.ToolSpawnThinking || text.Len() != 0 {
							t.Fatal("unexpected dispatch or early speech")
						}
						if err := s.RespondTool(e.CallID, `{"accepted":true,"task_id":"task"}`); err != nil {
							t.Fatal(err)
						}
					case realtime.ResponseText:
						text.WriteString(e.Text)
					case realtime.ResponseDone:
						if e.Interrupted || strings.Contains(text.String(), promise) || text.Len() == 0 || work && calls != 1 || !work && text.String() != question {
							t.Fatalf("calls=%d text=%q interrupted=%t", calls, text.String(), e.Interrupted)
						}
						requests := model.requests()
						if len(requests[2].Tools) != 1 || requests[2].Tools[0].Name != "review_draft" || len(requests[1].Tools) != len(requests[3].Tools) {
							t.Fatal("review changed capabilities")
						}
						return
					}
				}
			}
		})
	}
}

func TestInitiativeInvalidReviewCannotSpeak(t *testing.T) {
	for _, raw := range []string{`{"decision":"release","decision":"withhold"}`, `{"decision":"dispatch"}`, `{"decision":"release","tool":"work"}`} {
		model := &scriptModel{script: [][]llm.Delta{{{Text: "Let me try again.", Done: true}}, {{Text: raw, Done: true}}}}
		s := session{provider: &Provider{model: model}}
		_, err := s.streamResponse(t.Context(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "Why?"}}}, func(realtime.EventKind, string) { t.Fatal("caption leaked") }, func(string) error { t.Fatal("speech leaked"); return nil }, true, &windowHistory{}, nil, deliveryGate{review: true})
		if err == nil {
			t.Fatal("invalid review accepted")
		}
	}
}

func TestInitiativeDuplicateRedesign(t *testing.T) {
	const old = `{"points":["100,100","200,200","300,100"]}`
	const duplicate = `{"points": ["100,100", "200,200", "300,100"]}`
	const changed = `{"points":["100,100","200,250","300,100"]}`
	choice := turnContext{Color: "green", Width: 4}
	first := inkStream{display: choice.displayStyle()}
	if !first.finishDisplay([]llm.ToolCall{{ID: "old", Name: realtime.AnnotateScreen, Arguments: old}}) {
		t.Fatal("invalid fixture")
	}
	model := &scriptModel{script: [][]llm.Delta{
		{{Text: `{"mode":"ink","drawing":{"edit":"replace_latest","redesign":true,"design":"a sharper angle","color":"green","width":4,"connected":true,"caption":"Updated."}}`, Done: true}},
		{{ToolCalls: []llm.ToolCall{{ID: "same", Name: realtime.AnnotateScreen, Arguments: duplicate}}, Done: true}},
		{{ToolCalls: []llm.ToolCall{{ID: "changed", Name: realtime.AnnotateScreen, Arguments: changed}}, Done: true}},
	}}
	p := &Provider{model: model, ear: &fakeEar{}, voice: fakeSpeech{}, close: func() {}}
	conn, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	s := conn.(*session)
	s.mu.Lock()
	s.recordCanvas(&response{nextInk: "prior", drawing: &canvasPlan{Design: "angle", Color: "green", brush: "pen"}, contours: old, pathDigest: first.pathDigest}, readyAck("prior", 0))
	s.mu.Unlock()
	if err := s.SendText("Try a sharper angle."); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(3 * time.Second)
	calls := 0
	var caption string
	for {
		select {
		case <-timeout:
			t.Fatal("timeout")
		case e, ok := <-s.Events():
			if !ok {
				t.Fatal("closed")
			}
			switch e.Kind {
			case realtime.ToolCall:
				calls++
				if e.CallID == "" || e.CallID == "changed" || !strings.Contains(e.Arguments, `"path":"100,100 200,250 300,100"`) || e.PriorInk != "prior" || calls > 1 {
					t.Fatal("duplicate reached host or wrong target")
				}
				for _, req := range model.requests()[1:] {
					data := req.Messages[1].Content
					if strings.Contains(data, `"previous"`) || strings.Contains(data, `"previous_geometry"`) || !strings.Contains(data, `"a sharper angle"`) {
						t.Fatal("resolved redesign exposed the retired subject or missed the new one")
					}
				}
				if err := s.RespondTool(e.CallID, readyFor(t, e)); err != nil {
					t.Fatal(err)
				}
			case realtime.ResponseText:
				caption += e.Text
			case realtime.ResponseDone:
				state, last := s.canvasFacts()
				if e.Interrupted || calls != 1 || caption != "Applied." || len(model.reports) != 1 || last == nil || last.Status != "confirmed" || state == nil || state.Uncertain || len(state.Layers) != 1 || state.mark == "prior" || state.Committed == nil || state.Committed.contours != changed {
					t.Fatal("replacement not confirmed")
				}
				return
			}
		}
	}
}
