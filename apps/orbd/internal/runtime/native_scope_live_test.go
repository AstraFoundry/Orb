package runtime

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	screen "orb.local/orbd/infrastructure/perception"
)

// Exercise the native tool contract using a live text model in place of the
// voice transport. Only synthetic requests leave the test. Observe dispatch
// before the host boundary, with no microphone, screen or physical input.
type scopeProbe struct {
	realtime.Session
	cfg    realtime.Config
	events chan realtime.Event
	out    chan string
}

func (*scopeProbe) ID() string                          { return "synthetic" }
func (*scopeProbe) Configured() bool                    { return true }
func (*scopeProbe) Capabilities() realtime.Capabilities { return realtime.Capabilities{} }
func (s *scopeProbe) Open(_ context.Context, c realtime.Config) (realtime.Session, error) {
	s.cfg = c
	return s, nil
}
func (*scopeProbe) SendText(string) error                    { return nil }
func (*scopeProbe) Interrupt() error                         { return nil }
func (*scopeProbe) Close() error                             { return nil }
func (s *scopeProbe) Events() <-chan realtime.Event          { return s.events }
func (s *scopeProbe) RespondTool(_ string, out string) error { s.out <- out; return nil }

func TestLiveNativeScope(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires synthetic inference")
	}
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	registry, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := registry.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, text, tool     string
		snapshot, keys, save bool
	}{
		{"title", "Search for Save the Children in this browser.", computerTool, false, false, false},
		{"question", "在当前窗口搜索「什么是 OAuth」", computerTool, false, false, false},
		{"negative", "搜索「不要点击」", computerTool, false, false, false},
		{"literal input method", "搜索「只用键盘」", computerTool, false, false, false},
		{"literal keyboard", "Search for “Use only the keyboard” in this browser.", computerTool, false, false, false},
		{"literal file action", "Search for “Take a screenshot” in this browser.", computerTool, false, false, false},
		{"keyboard boundary", "Use only the keyboard to scroll this page down.", computerTool, false, true, false},
		{"screenshot", "Take a screenshot of this window.", computerTool, true, false, false},
		{"keyboard", "仅用键盘向下翻页。", computerTool, false, true, false},
		{"edit", "Edit the title in the current document and save it.", computerTool, false, false, true},
		{"point", "Circle the mountain pictured on the display.", realtime.AnnotateScreen, false, false, false},
		{"screen", "Look at my entire screen and describe it.", "look_at_screen", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := probeNativeTurn(t, model, tc.text, tc.tool)
			if !turn.User || turn.MultiStep != (tc.tool == computerTool) || turn.Capture.Matches("snapshot") != tc.snapshot || turn.Capture.Matches("record") || turn.KeyboardOnly != tc.keys || turn.SaveRequested != tc.save {
				t.Errorf("wrong scope: snapshot=%v keyboard=%v save=%v control=%v", turn.Capture.Matches("snapshot"), turn.KeyboardOnly, turn.SaveRequested, turn.MultiStep)
			}
		})
	}
}

func probeNativeTurn(t *testing.T, model llm.Model, text, expected string) realtime.ToolTurn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	p := &scopeProbe{events: make(chan realtime.Event, 2), out: make(chan string, 1)}
	d := &redirectTrial{}
	tools := (&engine{}).screenTools(screen.Screen{}, model)
	tools[computerTool] = computerSteps(d)
	tools[realtime.AnnotateScreen] = annotationTool(d, model, tools[computerTool])
	turns := make(chan realtime.ToolTurn, 1)
	for name, handler := range tools {
		handler.Run = func(ctx context.Context, args json.RawMessage) (any, error) {
			turn, ok := realtime.ToolTurnFrom(ctx)
			var action struct{ Op, Question string }
			if !ok || json.Unmarshal(args, &action) != nil || name == "look_at_screen" && action.Question == "" || name != "look_at_screen" && action.Op == "" {
				return false, nil
			}
			turns <- turn
			return true, nil
		}
		tools[name] = handler
	}
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile: realtime.Profile{Language: "en", Screen: "on-demand"}, OptionalTools: tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.SendText(text); err != nil {
		t.Fatal(err)
	}
	req := llm.Request{Messages: []llm.Message{{Role: "system", Content: p.cfg.Instructions}, {Role: "user", Content: text}}, MaxTokens: 768}
	for _, item := range p.cfg.Tools {
		req.Tools = append(req.Tools, llm.Tool(item))
	}
	stream, err := model.Stream(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var calls []llm.ToolCall
	for delta := range stream {
		if delta.Err != nil {
			t.Fatal(delta.Err)
		}
		calls = append(calls, delta.ToolCalls...)
	}
	if len(calls) != 1 {
		t.Fatalf("expected one %s call, got %d calls", expected, len(calls))
	}
	if calls[0].Name != expected {
		t.Fatalf("expected %s, got %s", expected, calls[0].Name)
	}
	p.events <- realtime.Event{Kind: realtime.ResponseStarted, ResponseID: "probe"}
	p.events <- realtime.Event{Kind: realtime.ToolCall, ResponseID: "probe", CallID: "call", Tool: calls[0].Name, Arguments: calls[0].Arguments}
	select {
	case out := <-p.out:
		if out != "true" {
			t.Fatalf("dispatch failed: %s", out)
		}
		return <-turns
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return realtime.ToolTurn{}
	}
}
