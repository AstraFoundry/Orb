package cascade

import (
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"testing"
	"time"
)

func TestResumeBlockedLaunchAcrossSessions(t *testing.T) {
	for _, next := range []string{"打开了。", "继续", "已经授权了，继续吧", "Permission granted, continue."} {
		t.Run(next, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"launch","subject":"系统设置"}`}}}}
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			p.Continuation = &DesktopContinuation{}
			for i, text := range []string{"打开系统设置。", next} {
				s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.SendText(text); err != nil {
					t.Fatal(err)
				}
				ev := waitEvent(t, s, realtime.ToolCall)
				if ev.RequestedApp != "系统设置" || ev.Arguments != `{"op":"open_app"}` {
					t.Fatal(ev)
				}
				receipt := `{"error":"off: start control"}`
				if i == 1 {
					receipt = `{"status":"app_frontmost"}`
				}
				if err := s.RespondTool(ev.CallID, receipt); err != nil {
					t.Fatal(err)
				}
				waitEvent(t, s, realtime.ResponseDone)
				s.Close()
			}
			if len(model.requests()) != 1 || p.Continuation.pending.request != "" {
				t.Fatal("replanned or retained completed request")
			}
		})
	}
}

func TestResumeOnlyUnstartedControl(t *testing.T) {
	var d DesktopContinuation
	for _, next := range []string{"不要继续", "继续？", "打开浏览器", "What were you doing?", "stop", "继续并提交", "这是打开了吗"} {
		d.pending = blockedRequest{request: "task", until: time.Now().Add(time.Minute)}
		if _, r := d.take(next); r.request != "" {
			t.Fatal(next)
		}
		if _, r := d.take("继续"); r.request != "" {
			t.Fatal("revived a superseded request")
		}
	}
	d.pending = blockedRequest{request: "task", until: time.Now().Add(-time.Second)}
	if _, r := d.take("继续"); r.request != "" {
		t.Fatal("expired")
	}
	for _, out := range []string{`{"error":"delivery_unknown"}`, `{"error":"off","status":"input_delivered"}`, `{"error":"declined_or_expired"}`, `{"items":[{"label":"off"}]}`} {
		if controlOff(out) {
			t.Fatal(out)
		}
	}
}

func TestResumeControlObservesBeforePlanning(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"control"}`}}, {{Done: true, Text: "Already selected."}}}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}, {Name: "look_at_page"}, {Name: "use_page"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, text := range []string{"Select Wi-Fi in Settings", "继续"} {
		if err := s.SendText(text); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, s, realtime.ToolCall)
		if ev.Arguments != `{"op":"observe"}` {
			t.Fatal(ev)
		}
		out := `{"error":"off: start control"}`
		if i == 1 {
			out = `{"status":"observed","items":[{"id":1,"role":"AXRow","selected":true,"label":"Wi-Fi"}]}`
		}
		if err := s.RespondTool(ev.CallID, out); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			for _, step := range []struct{ name, args, result string }{
				{"look_at_page", `{"navigation_only":true}`, `{"tools":[{"name":"go_to","risk":"read","parameters":{"properties":{"section":{"enum":["computer_use"]}}}}]}`},
				{"use_page", `{"tool":"go_to","args":{"section":"computer_use"}}`, `{"ok":true}`},
			} {
				call := waitEvent(t, s, realtime.ToolCall)
				if call.Tool != step.name || call.Arguments != step.args || call.ResponseID != ev.ResponseID {
					t.Fatal(call)
				}
				if err := s.RespondTool(call.CallID, step.result); err != nil {
					t.Fatal(err)
				}
			}
		}
		waitEvent(t, s, realtime.ResponseDone)
	}
	reqs := model.requests()
	if len(reqs) != 2 || reqs[1].Messages[1].Content != "Select Wi-Fi in Settings" || len(reqs[1].Messages) != 4 {
		t.Fatalf("missing original request or stale history: %v", reqs)
	}
}
