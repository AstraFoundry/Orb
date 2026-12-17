package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestContextProposalModes(t *testing.T) {
	for _, mode := range contextModes {
		c := turnContext{Mode: mode}
		switch mode {
		case "object", "window", "text", "screen":
			c.Subject = "the tower"
		}
		raw, _ := json.Marshal(c)
		got, err := decodeContext(raw)
		if err != nil || got != c {
			t.Fatalf("advertised mode %q failed to decode", mode)
		}
		if call, ok := got.firstCall(); ok && !got.allowsCall(call) {
			t.Fatal("inconsistent call", mode)
		}
	}
	for _, raw := range []string{
		`{"mode":"ink","brush":"eraser"}`, `{"mode":"ink","color":"arbitrary"}`, `{"mode":"ink","width":17}`, `{"mode":"control","brush":"marker"}`,
		`{"mode":"unknown"}`, `{"mode":"object"}`, `{"mode":"window","subject":"\n"}`, `{"mode":"text","subject":null}`,
		`{"mode":"ink","subject":"window"}`, `{"mode":"feedback","mode":"clear"}`,
		`{"mode":"conversation","Mode":"work"}`, `{"mode":"ink","extra":true}`, `{"mode":"other"}{}`,
		`{"mode":"screen","subject":"` + strings.Repeat("a", 257) + `"}`,
	} {
		if _, err := decodeContext([]byte(raw)); err == nil {
			t.Error("accepted", raw)
		}
	}
}

func TestContextSelectorUsesDialogueOnly(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{{Name: "select_context", Arguments: `{"mode":"object","subject":"the tower","correction":true}`}}}}}}
	s := session{provider: &Provider{model: model}}
	latest := "你又读不到了？把它圈出来。"
	got, err := s.resolveContext(t.Context(), []llm.Message{
		{Role: "system", Content: "private page"},
		{Role: "user", Content: "the tower", Images: [][]byte{[]byte("private image")}},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "private operation", Arguments: "private argument"}}},
		{Role: "tool", Content: "private result"},
		{Role: "assistant", Content: "I see it."},
		{Role: "user", Content: latest},
	})
	if err != nil || got.Mode != "object" || got.Correction == nil || !*got.Correction {
		t.Fatal(got, err)
	}
	call, ok := got.firstCall()
	if !ok || call.Name != realtime.AnnotateScreen || got.allows("look_at_screen") || got.allows(realtime.ToolSpawnThinking) || !realtime.ContextLimits(latest).Allows(call.Name) {
		t.Fatal(call)
	}
	req := model.requests()[0]
	if len(req.Tools) != 1 || req.Tools[0].Name != "select_context" || len(req.Messages) != 2 || req.WindowPreview != nil {
		t.Fatal("granted action authority")
	}
	in := req.Messages[1]
	if strings.Contains(in.Content, "private") || len(in.Images) != 0 || !strings.Contains(in.Content, "the tower") || !strings.Contains(in.Content, `"current_request":"`+latest+`"`) {
		t.Fatal(in)
	}
}

func TestContextRejectsUnsolicitedAuthority(t *testing.T) {
	pick := llm.ToolCall{Name: "select_context", Arguments: `{"mode":"object","subject":"a tower"}`}
	for _, calls := range [][]llm.ToolCall{{pick, pick}, {{Name: "computer_step", Arguments: `{"op":"click"}`}}} {
		m := &scriptModel{script: [][]llm.Delta{{{ToolCalls: calls, Done: true}}}}
		s := session{provider: &Provider{model: m}}
		if _, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "Which is it?"}}); err == nil {
			t.Fatal("accepted unsolicited calls")
		}
	}
	for _, mode := range []string{"feedback", "conversation"} {
		c := turnContext{Mode: mode}
		for _, name := range []string{"look_at_screen", realtime.AnnotateScreen, "computer_step", realtime.ToolSpawnThinking, realtime.ToolRespondPermission} {
			if c.allows(name) {
				t.Fatal(mode, name)
			}
		}
	}
	for _, mode := range []string{"guide", "inspect", "object", "text", "window", "ink", "clear", "work", "other"} {
		c := turnContext{Mode: mode}
		if c.allowsCall(llm.ToolCall{Name: "computer_step", Arguments: `{"op":"click"}`}) ||
			c.allowsCall(llm.ToolCall{Name: realtime.AnnotateScreen, Arguments: `{"op":"display_snapshot"}`}) {
			t.Fatal("scope escape", mode)
		}
	}
}
