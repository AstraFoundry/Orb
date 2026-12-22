package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestSetupRouting(t *testing.T) {
	const nav = `{"tools":[{"name":"go_to","risk":"read","parameters":{"properties":{"section":{"enum":["computer_use","agents"]}}}}]}`
	const question = "What is on my screen?"
	const screen = `{"mode":"screen","subject":"the current screen"}`
	for _, tc := range []struct {
		name, request, selection, screenMode, page, section, want string
	}{
		{"off at start", question, screen, "off", nav, "computer_use", "enable it here"},
		{"control off", "Open Safari", `{"mode":"launch","activate_app":"Safari"}`, "off", nav, "computer_use", "resume"},
		{"missing grant", question, screen, "live", nav, "computer_use", "Screen Recording"},
		{"revoked", question, screen, "live", nav, "computer_use", "enable it here"},
		{"old client", question, screen, "off", `{"tools":[]}`, "", "Settings"},
		{"untrusted declaration", question, screen, "off", strings.Replace(nav, "read", "write", 1), "", "Settings"},
		{"quoted", "Translate 'Screen viewing is off.'", `{"mode":"conversation"}`, "off", "", "", "Translation"},
		{"unknown failure", question, screen, "on-demand", "", "", "Unavailable"},
		{"agent", "Ask Codex to review this", `{"mode":"work"}`, "live", nav, "agents", "Connect it here"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			model := &scriptModel{script: [][]llm.Delta{{{Text: tc.selection, Done: true}}}}
			switch tc.name {
			case "agent":
				model.script = append(model.script, []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: realtime.ToolSpawnThinking, ID: "work", Arguments: `{"worker":"Codex","objective":"review"}`}}}})
			case "quoted", "unknown failure":
				model.script = append(model.script, []llm.Delta{{Text: tc.want, Done: true}})
			}
			provider := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer provider.Close()
			calls := make(chan string, 8)
			tools := map[string]realtime.ToolHandler{}
			for _, name := range []string{"look_at_page", "use_page", "look_at_screen", realtime.AnnotateScreen} {
				if tc.screenMode == "off" && !pageTool(name) {
					continue
				}
				tools[name] = realtime.ToolHandler{Tool: realtime.Tool{Name: name}, Run: func(_ context.Context, raw json.RawMessage) (any, error) {
					calls <- name + " " + string(raw)
					switch name {
					case "look_at_page":
						return json.RawMessage(tc.page), nil
					case "use_page":
						return map[string]bool{"ok": true}, nil
					case "look_at_screen":
						if tc.name == "missing grant" {
							return json.RawMessage(`{"error":"Recording blocked","reason":"screen_recording_required","setup":"computer_use"}`), nil
						}
						if tc.name == "unknown failure" {
							return nil, errors.New("screen viewing is off")
						}
						return nil, realtime.ErrScreenOff
					}
					return nil, errors.New("unexpected tool")
				}}
			}
			rt, err := realtime.OpenRuntime(ctx, provider, realtime.Config{TextOnly: tc.name != "agent", Language: "en"}, &oneResult{heard: true}, realtime.RuntimeOptions{
				Owner: "owner", Profile: realtime.Profile{Screen: tc.screenMode, Page: true, Language: "en", SigningIn: []string{"Codex"}}, OptionalTools: tools,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			if err := rt.SendText(tc.request); err != nil {
				t.Fatal(err)
			}
			var shown string
			for {
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case ev, ok := <-rt.Events():
					if !ok || ev.Kind == realtime.Error {
						t.Fatal(ev)
					}
					if ev.Kind == realtime.ResponseText {
						shown += ev.Text
					}
					if ev.Kind != realtime.ResponseDone {
						continue
					}
					if ev.Interrupted || !strings.Contains(shown, tc.want) {
						t.Fatal(ev, shown)
					}
					var got []string
					for len(calls) > 0 {
						got = append(got, <-calls)
					}
					if tc.selection == screen && tc.screenMode != "off" {
						if len(got) == 0 || !strings.HasPrefix(got[0], "look_at_screen ") {
							t.Fatal(got)
						}
						got = got[1:]
					}
					var want []string
					if tc.page != "" {
						want = append(want, `look_at_page {"navigation_only":true}`)
					}
					if tc.section != "" {
						want = append(want, `use_page {"tool":"go_to","args":{"section":"`+tc.section+`"}}`)
					}
					if strings.Join(got, "|") != strings.Join(want, "|") {
						t.Fatalf("got %v want %v", got, want)
					}
					for _, r := range model.requests() {
						for _, m := range r.Messages {
							if strings.Contains(m.Content, "navigation_only") || strings.Contains(m.Content, "Screen viewing is off.") && m.Role == "tool" {
								t.Fatal("setup forwarded to model")
							}
						}
					}
					return
				}
			}
		})
	}
}

func TestDisabledScreenResumeRechecksLaunch(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"launch","activate_app":"Safari"}`}}, {{Done: true, Text: `{"mode":"resume_setup"}`}}}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	p.Continuation = &DesktopContinuation{}
	for i, request := range []string{"Open Safari", "Continue"} {
		cfg := realtime.Config{TextOnly: true, Language: "en", ScreenOff: i == 0}
		if i == 1 {
			cfg.Tools = []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}
		}
		s, err := p.Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SendText(request); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			ev := waitEvent(t, s, realtime.ToolCall)
			if ev.Tool != "computer_step" || ev.RequestedApp != "Safari" || ev.Arguments != `{"op":"open_app"}` {
				t.Fatal(ev)
			}
			if err := s.RespondTool(ev.CallID, `{"error":"declined_or_expired"}`); err != nil {
				t.Fatal(err)
			}
		}
		if ev := waitEvent(t, s, realtime.ResponseDone); ev.Interrupted {
			t.Fatal(ev)
		}
		s.Close()
		if (p.Continuation.pending.request != "") != (i == 0) {
			t.Fatal(i, p.Continuation.pending)
		}
	}
	if len(model.requests()) != 2 {
		t.Fatal("lost the original launch request")
	}
}
