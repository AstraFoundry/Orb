package realtime

import (
	"context"
	"encoding/json"
	"testing"

	"orb.local/core/task"
)

func TestMemoryScopeIsReadOnlyUntilExplicitChange(t *testing.T) {
	const read = `{"action":"read","document":"all"}`
	const appendFact = `{"action":"append","document":"memory","content":"Use metric units."}`
	for _, tc := range []struct {
		mode, tool, raw string
		allow           bool
	}{
		{"recall", "recall_evidence", `{"query":"forecast"}`, true},
		{"recall", "recall_evidence", `{"query":"forecast","command":"write"}`, false},
		{"recall", "recall_evidence", `{"query":"forecast","kind":"turn","speaker":"user","order":"latest"}`, true},
		{"recall", "recall_evidence", `{"query":"forecast","kind":"goal","speaker":"orb"}`, false},
		{"recall", "recall_evidence", `{"query":"forecast","order":"latest"}`, false},
		{"recall", "recall_evidence", `{"query":"forecast","kind":"turn","speaker":"other"}`, false},
		{"recall", "recall_evidence", `{"query":"forecast","kind":"turn","order":"unknown"}`, false},
		{"saved_memory", "memory", `{"action":"read","subject":"Townhall","query":"meeting"}`, true},
		{"remember", "memory", `{"action":"append","subject":"Townhall","content":"meet there","document":"memory"}`, false},
		{"recall", "memory", read, false},
		{"other", "memory", appendFact, false},
		{"other", "recall_evidence", `{"query":"forecast"}`, false},
		{"conversation", "memory", read, false},
		{"saved_memory", "memory", `{"action":"read","query":"  "}`, false},
		{"saved_memory", "memory", `{"action":"read","subject":null}`, false},
		{"saved_memory", "memory", `{"action":"read","subject":" "}`, false},
		{"saved_memory", "memory", read, true},
		{"saved_memory", "memory", appendFact, false},
		{"saved_memory", "memory", `{"action":"append","action":"read"}`, false},
		{"saved_memory", "memory", `{"action":"read","content":"extra"}`, false},
		{"remember", "memory", appendFact, true},
		{"remember", "memory", `{"action":"replace","document":"user","old_text":"Old","new_text":""}`, true},
		{"remember", "computer_step", `{"op":"observe"}`, false},
	} {
		called := false
		rt := Runtime{contextSelector: true, options: RuntimeOptions{OptionalTools: map[string]ToolHandler{tc.tool: {Run: func(context.Context, json.RawMessage) (any, error) { called = true; return nil, nil }}}}}
		req := toolRequest{Event: Event{Tool: tc.tool, SelectedMode: tc.mode, Arguments: tc.raw}, scopeBound: true, haveUserInput: true, origin: task.FromTyped}
		_, err := rt.executeTool(t.Context(), req)
		if called != tc.allow || (err == nil) != tc.allow {
			t.Fatalf("mode %s tool %s dispatched=%t err=%v", tc.mode, tc.tool, called, err)
		}
		req.scopeBound = false
		if _, err = rt.executeTool(t.Context(), req); err == nil {
			t.Fatal("accepted unbound tool", tc.mode)
		}
	}
}
