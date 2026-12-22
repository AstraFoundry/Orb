package cascade

import (
	"testing"

	"orb.local/core/llm"
)

func TestUncertainInputNeedsFreshViewAndDifferentAction(t *testing.T) {
	call := func(raw string) llm.ToolCall { return llm.ToolCall{ID: "new", Name: "computer_step", Arguments: raw} }
	old := call(`{"op":"type","target":1,"text":"old"}`)
	task := desktopReference{App: "browser", surface: 19, Progress: "delivery_unknown", replay: desktopFingerprint(old)}
	r := response{following: true, task: task, previousTask: task}
	r.observed.Surface.Store(19)
	seen := []llm.Message{{Role: "user", Content: "Change it."}, {Role: "assistant", ToolCalls: []llm.ToolCall{call(`{"op":"observe"}`)}}, {Role: "tool", ToolCallID: "new", Content: `{"status":"observed","app":"browser","items":[{"id":8,"focused":true,"value":"old"}]}`}}
	corrected := call(`{"op":"replace","old":"old","text":"new","target":8}`)
	if !r.unsafeResume(nil, corrected) || r.unsafeResume(seen, corrected) {
		t.Fatal("expected a fresh, verified correction only")
	}
	for _, raw := range []string{
		`{"op":"replace","old":"old","text":"old","target":8}`,
		`{"op":"replace","old":"other","text":"new","target":8}`,
		`{"op":"key","key":"return"}`,
		`{"op":"type","target":8,"text":"new"}`,
		`{"op":"replace","old":"old","target":1,"text":"new"}`,
	} {
		if !r.unsafeResume(seen, call(raw)) {
			t.Fatal("unsafe proposal accepted", raw)
		}
	}
	r.observed.Surface.Store(20)
	if !r.unsafeResume(seen, corrected) {
		t.Fatal("changed window accepted")
	}
	r.task.Progress = "edit_verified"
	if !r.unsafeResume(seen, call(`{"op":"type","target":8,"text":"old"}`)) {
		t.Fatal("renumbered replay accepted")
	}
}
