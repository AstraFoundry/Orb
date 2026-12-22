package cascade

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Isolate scripted planner cases from the selector. Keep their exact
// planner call counts and simulate only the declared selection.
type plannerFixture struct {
	llm.Model
	mode string
}

func (m plannerFixture) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) != 1 || req.Tools[0].Name != "select_context" {
		return m.Model.Stream(ctx, req)
	}
	ch := make(chan llm.Delta, 1)
	ch <- llm.Delta{Done: true, Text: `{"mode":"` + m.mode + `"}`}
	close(ch)
	return ch, nil
}

func TestLiteralTextPreservesBoundTask(t *testing.T) {
	for _, target := range []string{"Save the Children", "Help the Children", "不要画圈", "怎么画圈", "保存", "保管", "只用键盘", "不要点击", "什么是 OAuth"} {
		t.Run(target, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{
				{{Done: true, Text: `{"mode":"revise_desktop","revision":"` + target + `"}`}},
				{{Done: true, Text: "Ready."}},
			}}
			p := NewCustom(m, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			p.Continuation = &DesktopContinuation{task: desktopReference{Request: "Search this site.", App: "browser", until: time.Now().Add(time.Minute)}}
			s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("不对，改搜「" + target + "」"); err != nil {
				t.Fatal(err)
			}
			ev := waitEvent(t, s, realtime.ToolCall)
			if ev.ExpectedApp != "browser" || ev.SelectedMode != "control" || !ev.Constraints.Empty() || ev.Arguments != `{"op":"observe"}` {
				t.Fatal("changed scope for literal data")
			}
			if err := s.RespondTool(ev.CallID, `{"status":"observed","app":"browser","items":[{"id":1}]}`); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, s, realtime.ResponseDone)
			if !p.Continuation.task.valid() {
				t.Fatal("lost task")
			}
		})
	}
}

func TestUnplacedMarkAsksBoundGuidanceQuestion(t *testing.T) {
	const question = "Which heading should I mark?"
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"guide"}`}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "mark", Name: "computer_step", Arguments: `{"op":"circle","target":1}`}}}},
		{{Done: true, Text: question}},
		{{Done: true, Text: `{"mode":"continue_desktop"}`}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Circle the heading."); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{`{"status":"observed","app":"browser","items":[{"id":1}]}`, `{"error":"caption_unverified"}`} {
		ev := waitEvent(t, s, realtime.ToolCall)
		if err := s.RespondTool(ev.CallID, out); err != nil {
			t.Fatal(err)
		}
	}
	if text := waitEvent(t, s, realtime.ResponseText); !text.AwaitingClarification || text.Text != question {
		t.Fatal(text)
	}
	if !waitEvent(t, s, realtime.ResponseDone).AwaitingClarification || len(m.requests()[2].Tools) != 0 {
		t.Fatal("expected a bound tool-free question")
	}
	turn := m.requests()[2].Messages
	if last := turn[len(turn)-1]; last.Role != "tool" || last.ToolCallID != "mark" {
		t.Fatal("question omitted the failed mark receipt")
	}
	if err := s.SendText("The second one."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, s, realtime.ToolCall)
	if !ev.Constraints.GuidanceOnly || ev.ExpectedApp != "browser" || ev.SelectedMode != "guide" || ev.Arguments != `{"op":"observe"}` {
		t.Fatal("lost guidance scope")
	}
}

func TestDesktopConstraintsNeedFreshEvidence(t *testing.T) {
	for _, raw := range []string{`{"mode":"control","activate_app":"yes","constraints":{"guidance_only":true}}`, `{"mode":"control","constraints":{"recording":"record it"}}`, `{"mode":"control","constraints":{"snapshot":"x","snapshot":"yes"}}`, `{"mode":"guide","constraints":{"save":"yes"}}`, `{"mode":"control","constraints":{"save":"yes","inspection_only":true}}`, `{"mode":"control","constraints":{"save":null}}`, `{"mode":"control","constraints":{"bogus":true}}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Text: raw, Done: true}}}}
		s := session{provider: &Provider{model: m}}
		if _, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "record it"}, {Role: "user", Content: "yes"}}); err == nil {
			t.Error("accepted", raw)
		}
	}
}

func TestClarificationRequiresReviewedCurrentValue(t *testing.T) {
	for _, deny := range []bool{false, true} {
		const question = "Search for ‘只用键盘’?"
		m := &scriptModel{script: [][]llm.Delta{
			{{Done: true, Text: `{"mode":"clarify_desktop","search_text":"只用键盘"}`}},
			{{Done: true, Text: "Search for the old term?"}},
			{{Done: true, Text: question}},
		}}
		if deny {
			m.verdict = `{"decision":"withhold"}`
		}
		p := NewCustom(m, &fakeEar{}, fakeSpeech{})
		p.Continuation = &DesktopContinuation{task: desktopReference{Request: "Search for the old term.", App: "browser", until: time.Now().Add(time.Minute)}}
		t.Cleanup(p.Close)
		s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err := s.SendText("Confirm the new term ‘只用键盘’ before searching."); err != nil {
			t.Fatal(err)
		}
		var output string
		done := false
		for !done {
			select {
			case ev := <-s.Events():
				switch ev.Kind {
				case realtime.ToolCall:
					t.Fatal("clarification attempted to act")
				case realtime.ResponseText:
					output += ev.Text
				case realtime.ResponseDone:
					done = true
				}
			case <-time.After(2 * time.Second):
				t.Fatal("missing completion")
			}
		}
		if deny && (output != "" || p.Continuation.task.valid()) || !deny && (output != question || p.Continuation.task.Search != "只用键盘" || p.Continuation.task.Question != question) {
			t.Fatalf("deny=%t, output=%q, candidate=%+v", deny, output, p.Continuation.task)
		}
	}
}

func TestRuntimeTypedReplacementTakesActiveReference(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"control","activate_app":"Browser"}`}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "observation", Name: "computer_step", Arguments: `{"op":"observe"}`}}}},
		{{Done: true, Text: `{"mode":"clarify_desktop"}`}},
		{{Done: true, Text: "Use the revised destination?"}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	held := make(chan struct{})
	canceled := make(chan struct{})
	handler := realtime.ToolHandler{Tool: realtime.Tool{Name: "computer_step"}, Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
		turn, _ := realtime.ToolTurnFrom(ctx)
		if turn.RequestedApp == "Browser" {
			return map[string]string{"status": "app_frontmost", "app": "test.browser"}, nil
		}
		close(held)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}}
	rt, err := realtime.OpenRuntime(t.Context(), p, realtime.Config{TextOnly: true}, nil, realtime.RuntimeOptions{OptionalTools: map[string]realtime.ToolHandler{"computer_step": handler}})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.SendText("Find the destination in Browser."); err != nil {
		t.Fatal(err)
	}
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		t.Fatal("missing observation")
	}
	if err := rt.SendText("Confirm the revised destination first."); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("previous tool still running")
	}
	timeout := time.After(2 * time.Second)
	for {
		select {
		case e, ok := <-rt.Events():
			if !ok || e.Kind == realtime.Error {
				t.Fatal("response failed")
			}
			if e.Kind == realtime.ResponseText {
				if !e.AwaitingClarification || !strings.Contains(m.requests()[2].Messages[1].Content, "test.browser") {
					t.Fatal("typed interruption lost verified application")
				}
				return
			}
		case <-timeout:
			t.Fatal("no clarification")
		}
	}
}
