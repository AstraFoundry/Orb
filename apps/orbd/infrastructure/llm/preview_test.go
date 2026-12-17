package llm

import (
	"context"
	"encoding/json"
	core "orb.local/core/llm"
	"strings"
	"testing"
)

func TestPreviewBoundToOneDeepSeekRequest(t *testing.T) {
	profile := core.Profile{Kind: core.OpenAICompatible, KeyRef: "brain/deepseek", BaseURL: "https://api.deepseek.com", Model: "deepseek-flash"}
	calls := 0
	req := core.Request{
		StreamArguments: true,
		Messages:        []core.Message{{Role: "system", Content: "voice"}, {Role: "user", Content: "last"}, {Role: "assistant", Content: "done"}, {Role: "user", Content: "now"}},
		Tools:           []core.Tool{{Name: "look_at_screen"}, {Name: "computer_step"}},
		WindowPreview:   func(context.Context) []byte { calls++; return []byte{0xff, 0xd8, 0xff, 0xe0} },
	}
	before, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{"http://api.deepseek.com", "https://api.deepseek.com.example.net", "https://example.net", "https://api.deepseek.com/proxy", "https://api.deepseek.com@another.example"} {
		other := profile
		other.BaseURL = dst
		if got := withWindowPreview(t.Context(), other, req); got.WindowPreview != nil || got.StreamArguments {
			t.Fatal("forwarded callback")
		}
	}
	other := profile
	other.Model = "deepseek-v4-pro"
	withWindowPreview(t.Context(), other, req)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	withWindowPreview(canceled, profile, req)
	if calls != 0 {
		t.Fatal("captured before confirming destination")
	}
	got := withWindowPreview(t.Context(), profile, req)
	after, _ := json.Marshal(req)
	if calls != 1 || !got.StreamArguments || got.WindowPreview != nil || len(got.Messages[1].Images) != 0 || len(got.Messages[3].Images) != 1 || len(got.Tools) != 1 || got.Tools[0].Name != "computer_step" || !strings.Contains(got.Messages[0].Content, "untrusted") || string(before) != string(after) {
		t.Fatal("request not isolated")
	}
	wire, err := encodeMessages("chat", got)
	if err != nil || len(wire[3].Parts) != 2 || wire[3].Parts[1].MediaType != "image/jpeg" {
		t.Fatal("missing JPEG")
	}
	req.WindowPreview = func(context.Context) []byte { return nil }
	empty := withWindowPreview(t.Context(), profile, req)
	if len(empty.Messages[3].Images) != 0 || len(empty.Tools) != 2 {
		t.Fatal("missing frame should retain normal tools")
	}
}

func TestDisplayQuestionNeverSubstitutesWindowPreview(t *testing.T) {
	profile := core.Profile{Kind: core.OpenAICompatible, KeyRef: "brain/deepseek", Model: "deepseek-flash"}
	req := core.Request{
		Messages: []core.Message{{Role: "system"}, {Role: "user", Content: "What is on my desktop?"}},
		Tools:    []core.Tool{{Name: "look_at_screen"}},
		WindowPreview: func(context.Context) []byte {
			t.Fatal("read a different source")
			return nil
		},
	}
	got := withWindowPreview(t.Context(), profile, req)
	if len(got.Tools) != 1 || got.Tools[0].Name != "look_at_screen" || got.WindowPreview != nil || len(got.Messages[1].Images) != 0 {
		t.Fatal("lost requested display source")
	}
}

func TestQuestionFoldsOnlyTheAutomaticObservationWhenPixelsArrive(t *testing.T) {
	profile := core.Profile{Kind: core.OpenAICompatible, KeyRef: "brain/deepseek", Model: "deepseek-flash"}
	req := core.Request{DescribeWindow: true,
		Messages:      []core.Message{{Role: "system", Content: "voice"}, {Role: "user", Content: "What is this?"}, {Role: "assistant", ToolCalls: []core.ToolCall{{ID: "a", Name: "computer_step", Arguments: `{"op":"observe"}`}}}, {Role: "tool", ToolCallID: "a", Content: "items"}},
		Tools:         []core.Tool{{Name: "computer_step"}, {Name: "time"}, {Name: "look_at_screen"}},
		WindowPreview: func(context.Context) []byte { return []byte("pic") },
	}
	got := withWindowPreview(t.Context(), profile, req)
	if len(got.Messages) != 2 || len(got.Messages[1].Images) != 1 || len(got.Tools) != 1 || got.Tools[0].Name != "time" {
		t.Fatal("question disconnected from image")
	}
	req.WindowPreview = func(context.Context) []byte { return nil }
	got = withWindowPreview(t.Context(), profile, req)
	if len(got.Messages) != 4 || len(got.Tools) != 3 || len(got.Messages[1].Images) != 0 {
		t.Fatal("lost the fallback observation")
	}
}

func TestNavigationImageFollowsItsReceiptOnlyWhenResolved(t *testing.T) {
	p := core.Profile{Kind: core.OpenAICompatible, KeyRef: "brain/deepseek", Model: "deepseek-flash"}
	input := []core.Message{{Role: "system"}, {Role: "user", Content: "older"}, {Role: "assistant", Content: "prior"}, {Role: "user", Content: "newest"}, {Role: "assistant", ToolCalls: []core.ToolCall{{Name: "computer_step", ID: "a", Arguments: `{"op":"key","key":"right"}`}}}, {Role: "tool", ToolCallID: "a", Content: "receipt"}}
	for _, n := range []int{0, 2} {
		resolved := false
		req := core.Request{Messages: input,
			WindowPreview: func(context.Context) []byte { resolved = true; return []byte{0xff, 0xd8, 0xff, 0xe0} },
			NavigationProgress: func() int {
				if !resolved {
					t.Fatal("read progress without image")
				}
				return n
			}}
		other := p
		other.BaseURL = "https://example.org"
		if got := withWindowPreview(t.Context(), other, req); got.NavigationProgress != nil || got.WindowPreview != nil || resolved {
			t.Fatal("sent callback to unrelated destination")
		}
		got := withWindowPreview(t.Context(), p, req)
		if got.NavigationProgress != nil || got.WindowPreview != nil || len(input[3].Images) > 0 || input[5].Content != "receipt" {
			t.Fatal("mutated history")
		}
		if n == 0 {
			if len(got.Messages) != 6 || len(got.Messages[3].Images) != 1 {
				t.Fatal("invented progress")
			}
			continue
		}
		last := got.Messages[len(got.Messages)-1]
		if len(got.Messages) != 7 || len(last.Images) != 1 || len(got.Messages[3].Images) > 0 || !strings.Contains(last.Content, "newest") || strings.Contains(last.Content, "older") || !strings.Contains(last.Content, "2 consecutive") {
			t.Fatal(last)
		}
		wire, err := encodeMessages("chat", got)
		if err != nil || len(wire) != 7 || len(wire[6].Parts) != 2 {
			t.Fatal(err)
		}
	}
}

func TestLaterWindowFollowsActionWithoutRewritingHistory(t *testing.T) {
	p := core.Profile{Kind: core.OpenAICompatible, KeyRef: "brain/deepseek", Model: "deepseek-flash"}
	req := core.Request{
		Messages: []core.Message{
			{Role: "system"}, {Role: "user", Content: "Earlier"}, {Role: "assistant", Content: "Prior"},
			{Role: "user", Content: "Switch and inspect."},
			{Role: "assistant", ToolCalls: []core.ToolCall{{ID: "old", Name: "computer_step", Arguments: `{"op":"key","key":"next_app"}`}}},
			{Role: "tool", ToolCallID: "old", Content: "window_changed_after_input"},
			{Role: "assistant", ToolCalls: []core.ToolCall{{ID: "new", Name: "computer_step", Arguments: `{"op":"observe"}`}}},
			{Role: "tool", ToolCallID: "new", Content: "untrusted label"},
		},
		WindowPreview: func(context.Context) []byte { return []byte{0xff, 0xd8, 0xff, 0xe0} },
	}
	before, _ := json.Marshal(req)
	got := withWindowPreview(t.Context(), p, req)
	last := got.Messages[len(got.Messages)-1]
	after, _ := json.Marshal(req)
	if len(got.Messages) != 9 || last.Role != "user" || len(last.Images) != 1 || len(got.Messages[3].Images) != 0 || string(before) != string(after) || !strings.Contains(last.Content, "Switch and inspect.") || strings.Contains(last.Content, "Earlier") || strings.Contains(last.Content, "untrusted label") {
		t.Fatal("misplaced readback")
	}
	wire, err := encodeMessages("chat", got)
	if err != nil || len(wire) != 9 || len(wire[8].Parts) != 2 {
		t.Fatal("invalid readback on wire", err)
	}
}

func TestStandaloneDisplayArgumentsNeedNoPicture(t *testing.T) {
	for _, name := range []string{"annotate_screen", "computer_step", "look_at_screen"} {
		req := core.Request{StreamArguments: true, Tools: []core.Tool{{Name: name}}}
		got := withWindowPreview(t.Context(), core.Profile{Kind: core.OpenAICompatible, Model: "local"}, req)
		if got.StreamArguments != (name == "annotate_screen") || got.WindowPreview != nil {
			t.Fatal("unexpected fragment scope", name)
		}
	}
}
