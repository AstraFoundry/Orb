package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

type probeVoice struct {
	fail   atomic.Bool
	cached bool
}

func (v *probeVoice) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	if v.fail.Load() {
		return nil, errors.New("injected synthesis error")
	}
	if v.cached {
		return fakeSpeech{}.Speak(ctx, text, lang, voice)
	}
	// Make the artificial cue one sample too long for the short-audio cache.
	out := make(chan []float32, 1)
	out <- make([]float32, 48001)
	close(out)
	return out, nil
}

func TestCanvasHistorySurvivesFailures(t *testing.T) {
	choice := func(args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: "pick", Name: "select_context", Arguments: args}}}}
	}
	stroke := func(id string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: id, Name: realtime.AnnotateScreen, Arguments: `{"points":["100,150","200,300","150,210"]}`}}}}
	}

	for _, scenario := range []string{"ok", "cached_cue", "generation_error", "synthesis_error"} {
		t.Run(scenario, func(t *testing.T) {
			second := stroke("stroke2")
			if scenario == "generation_error" {
				second = []llm.Delta{{Err: errors.New("injected generation error")}}
			}
			model := &scriptModel{script: [][]llm.Delta{choice(`{"mode":"ink","brush":"pen","color":"green","width":4}`), stroke("stroke1"), choice(`{"mode":"ink","brush":"pen","color":"red","edit":"replace_latest","width":4,"correction":true}`), second, choice(`{"mode":"conversation"}`), {{Text: "Probe complete.", Done: true}}, {{Text: `{"decision":"release"}`, Done: true}}}}
			if scenario == "cached_cue" {
				model.reportScript = [][]llm.Delta{{{Done: true, Text: "Here."}}, {{Done: true, Text: "Here."}}}
			}
			voice := &probeVoice{cached: scenario == "cached_cue"}
			p := &Provider{model: model, ear: &fakeEar{}, voice: voice, close: func() {}}
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen, Parameters: map[string]any{"type": "object"}}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			const revision = "Change the stripe to crimson."
			for index, text := range []string{"Draw a green stripe.", revision, "Go on."} {
				voice.fail.Store(index == 1 && (scenario == "synthesis_error" || scenario == "cached_cue"))
				if err := s.SendText(text); err != nil {
					t.Fatal(err)
				}
				deadline := time.After(3 * time.Second)
				calls, failed := 0, false
				var caption string
			Loop:
				for {
					select {
					case ev, ok := <-s.Events():
						if !ok {
							t.Fatal("closed")
						}
						switch ev.Kind {
						case realtime.ToolCall:
							if ev.Tool != realtime.AnnotateScreen {
								t.Fatal("unexpected tool")
							}
							if (index == 1) != (ev.PriorInk != "") {
								t.Fatal("wrong target", index)
							}
							calls++
							if err := s.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
								t.Fatal(err)
							}
						case realtime.ResponseText:
							caption += ev.Text
						case realtime.Error:
							failed = true
							if scenario == "generation_error" && ev.FailureStage != "geometry_generation" || scenario == "synthesis_error" && ev.FailureStage != "speech_synthesis" {
								t.Fatal(ev.FailureStage)
							}
						case realtime.ResponseDone:
							if scenario == "generation_error" && index == 1 && (ev.Interrupted || caption == "" || strings.Contains(caption, "injected generation error")) {
								t.Fatal("pre-dispatch failure lost its safe terminal caption", ev.Interrupted, caption)
							}
							break Loop
						}
					case <-deadline:
						t.Fatal("timeout")
					}
				}
				expected := 1
				if index == 2 || (index == 1 && scenario == "generation_error") {
					expected = 0
				}
				if calls != expected || failed != (index == 1 && scenario != "ok" && scenario != "cached_cue") {
					t.Fatalf("turn=%d calls=%d error=%t modelRequests=%d", index+1, calls, failed, len(model.requests()))
				}
			}
			requests := model.requests()
			if len(requests) != 7 && !(scenario == "generation_error" && len(requests) == 6) {
				t.Fatalf("requests=%d", len(requests))
			}
			for _, index := range []int{1, 3} {
				instructions := requests[index].Messages[0].Content
				if strings.Contains(instructions, "filled silhouette") || !strings.Contains(instructions, "points array") {
					t.Fatal("point geometry must use the line drawing contract")
				}
			}
			input := requests[4].Messages[1].Content
			var got struct{ Canvas canvasState }
			if json.Unmarshal([]byte(input), &got) != nil || got.Canvas.Committed == nil || strings.Contains(input, "The host confirmed") || strings.Contains(input, "100,150") {
				t.Fatal("invalid selector input", input)
			}
			if scenario == "generation_error" {
				if got.Canvas.Pending == nil || got.Canvas.Pending.Request != revision || got.Canvas.Interruption != "generation" || got.Canvas.Committed.Color != "green" {
					t.Fatal(input)
				}
			} else if got.Canvas.Pending != nil || got.Canvas.Committed.Request != revision || (got.Canvas.Interruption == "speech") != (scenario == "synthesis_error") {
				t.Fatal(input)
			}
		})
	}
}

func TestRepairCancellation(t *testing.T) {
	cancel, err := decodeContext([]byte(`{"mode":"cancel_drawing"}`))
	if err != nil || cancel.Mode != "feedback" || cancel.Edit != "cancel" {
		t.Fatal(cancel, err)
	}
	if _, err := decodeContext([]byte(`{"mode":"cancel_drawing","edit":"resume"}`)); err == nil {
		t.Fatal("cancel must not carry an edit")
	}
}

func TestRepairBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name     string
		choice   turnContext
		wantMode string
		pending  bool
	}{
		{"resume", turnContext{Mode: "ink", Edit: "resume", Color: "blue"}, "ink", true},
		{"feedback", turnContext{Mode: "feedback"}, "feedback", true},
		{"topic detour", turnContext{Mode: "conversation"}, "conversation", true},
		{"cancel", turnContext{Mode: "feedback", Edit: "cancel"}, "feedback", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := new(response)
			s := &session{active: current, canvas: canvasState{mark: "local", Committed: &canvasPlan{Design: "boat"}, Pending: &canvasPlan{Request: "Add sails", Edit: "replace_latest", Color: "multicolor"}}}
			got := s.prepareCanvas(current, tc.choice, "follow-up")
			if got.Mode != tc.wantMode || (s.canvas.Pending != nil) != tc.pending {
				t.Fatal(got)
			}
			if got.Mode == "ink" && (current.priorInk != "local" || got.Color != "multicolor" || current.drawing.Request != "Add sails") {
				t.Fatal("lost previous constraints")
			}
			if got.Mode != "ink" && current.priorInk != "" {
				t.Fatal("unexpected target")
			}
		})
	}
	for _, state := range []canvasState{{}, {mark: "old", Committed: &canvasPlan{}}, {Uncertain: true}, {Pending: &canvasPlan{}, Uncertain: true}} {
		r := new(response)
		s := &session{active: r, canvas: state}
		if s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "resume"}, "go on").Mode != "conversation" {
			t.Fatal("repeated closed or uncertain action")
		}
	}
}
func TestPublicSpeechExcludesPrivateRecords(t *testing.T) {
	for _, raw := range []string{"A preamble. <｜｜DSML｜｜ calls>", "<tool_call>secret</tool_call>", `{"tool_calls":[]}`, "The host confirmed a drawing on the primary display overlay. Current visibility is unknown."} {
		m := &scriptModel{script: [][]llm.Delta{{{Text: raw[:6]}, {Text: raw[6:], Done: true}}}}
		s := &session{provider: &Provider{model: m}}
		reply, err := s.streamResponse(t.Context(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "what happened?"}}}, func(realtime.EventKind, string) { t.Fatal("caption leaked") }, func(string) error { t.Fatal("speech leaked"); return nil }, true, &windowHistory{}, nil, deliveryGate{})
		if err != nil || reply.Content != "" || len(reply.ToolCalls) > 0 {
			t.Fatal("private output reached history")
		}
	}
}

func TestRepairExplanationAcrossSentences(t *testing.T) {
	for _, tc := range []struct {
		text  string
		claim bool
	}{
		{"刚才停在了生成那一步。中途断了，原因还不清楚；后来同样的请求已经画好了。", false},
		{"刚才停了一下。我已经画好了。", true},
		{"刚刚把树画好了。", true},
		{"An earlier attempt stopped. I just clicked the button.", true},
	} {
		if approvedByReadback(t, nil, tc.text, !tc.claim) == tc.claim {
			t.Errorf("unexpected claim decision for %q", tc.text)
		}
	}
}

func TestRepairCatalogResumption(t *testing.T) {
	s := new(session)
	for _, v := range []struct{ id, subject string }{{"privateA", "boat"}, {"privateB", "sun"}} {
		s.recordCanvas(&response{drawing: &canvasPlan{Design: v.subject}, nextInk: v.id, contours: "privateGeometry"}, readyAck(v.id, 0))
	}
	state, _ := json.Marshal(s.canvasSnapshot())
	if strings.Contains(string(state), "private") || !strings.Contains(string(state), "boat") {
		t.Fatal("unsafe catalog", string(state))
	}
	for _, v := range []turnContext{{Mode: "ink", Edit: "replace_latest"}, {Mode: "ink", Edit: "replace_layer", Layer: 3}, {Mode: "ink"}} {
		r := new(response)
		s.active = r
		if s.prepareCanvas(r, v, "change one").Mode == "ink" || r.priorInk != "" || s.canvas.Pending != nil {
			t.Fatal("missing or ambiguous target accepted")
		}
	}
	r := new(response)
	s.active = r
	s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "replace_layer", Layer: 1, Design: "blue boat", Connected: true}, "change boat")
	r = new(response)
	s.active = r
	got := s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "resume"}, "continue")
	if r.priorInk != "privateA" || r.previous.Design != "boat" || !got.Connected || got.Layer != 1 {
		t.Fatal("wrong resume target")
	}
	r.nextInk = "privateC"
	s.recordCanvas(r, readyAck(r.nextInk, 0))
	if len(s.canvas.Layers) != 2 || s.canvas.Layers[0].key != "privateC" || s.canvas.Layers[1].key != "privateB" || s.canvas.Committed.Design != "blue boat" {
		t.Fatal("invalid stacking order")
	}
	s.recordCanvas(&response{}, `{"status":"cleared"}`)
	if s.canvasSnapshot() != nil {
		t.Fatal("catalog survived clear")
	}
}

func TestRepairEvidence(t *testing.T) {
	s := session{canvas: canvasState{Committed: &canvasPlan{Design: "private drawing"}, Interruption: "generation"}}
	for _, tc := range []struct{ mode, want string }{{"interruption_feedback", "before it finished"}, {"speech_feedback", "speech mistake"}, {"design_feedback", "private drawing"}} {
		got, err := decodeContext([]byte(`{"mode":"` + tc.mode + `","caption":"","connected":false}`))
		if err != nil || got.Mode != "feedback" || got.allows(realtime.AnnotateScreen) {
			t.Fatal(tc, err)
		}
		r := s.feedbackMessages([]llm.Message{{Role: "system"}, {Role: "assistant", Content: "unrelated"}, {Role: "user", Content: "current"}}, got)
		if len(r) != 2 || !strings.Contains(r[0].Content, tc.want) || r[1].Content != "current" || got.Focus != "design" && strings.Contains(r[0].Content, "private drawing") {
			t.Fatal(tc, r)
		}
	}
}

func TestRepairNoActionProjection(t *testing.T) {
	for _, mode := range []string{"conversation", "speech_feedback", "design_feedback", "interruption_feedback"} {
		c, err := decodeContext([]byte(`{"mode":"` + mode + `","brush":"pen","connected":true,"edit":"replace_layer","layer":1,"color":"green","caption":"draft"}`))
		if err != nil || c.Layer != 0 || c.Edit != "" || c.allows(realtime.AnnotateScreen) {
			t.Fatal(mode, c, err)
		}
	}
}

func TestRepairDrawingEnvelope(t *testing.T) {
	c, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"recolor","color":"green","layer":2,"caption":"Green","connected":true}}`))
	if err != nil || c.Edit != "recolor" || c.Layer != 2 || !c.Connected || c.Color != "green" {
		t.Fatal(c, err)
	}
	for _, bad := range []string{
		`{"mode":"clear","drawing":{"edit":"add_separate"}}`,
		`{"mode":"ink","color":"blue","drawing":{"color":"red"}}`,
		`{"mode":"ink","drawing":{"edit":"replace_layer","layer":1,"layer":2}}`,
		`{"mode":"ink","drawing":{"edit":"replace_layer","prior_ink":"secret"}}`,
		`{"mode":"ink","drawing":{"edit":"replace_layer"}}`,
		`{"mode":"ink","drawing":{"mode":"clear"}}`,
	} {
		if _, err := decodeContext([]byte(bad)); err == nil {
			t.Fatal("accepted invalid envelope", bad)
		}
	}
}
