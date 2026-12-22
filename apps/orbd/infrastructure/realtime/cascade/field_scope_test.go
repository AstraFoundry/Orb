package cascade

import (
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestFieldOnlyRejectsAlternativeSubmissionAndWrongTargets(t *testing.T) {
	const controls = `{"status":"observed","items":[
		{"id":1,"role":"AXTextField","search_field":true,"focused":true,"value":"Old"},
		{"id":2,"role":"AXButton","label":"Search"},
		{"id":3,"role":"AXTextField","label":"Query"},
		{"id":4,"role":"AXCheckBox"},
		{"id":5,"role":"AXTextField","search_field":true,"read_only":true},
		{"id":6,"role":"AXTextField","search_field":true,"visual_only":true}
	]}`
	turn := readbackRequest("tab", "").Messages
	turn[2].Content = controls
	for _, tc := range []struct {
		args                   string
		literal, field, search bool // true if allowed
	}{
		{`{"op":"observe"}`, true, true, true},
		{`{"op":"stop"}`, true, true, true},
		{`{"op":"click","target":1}`, true, true, true},
		{`{"op":"click","target":2}`, false, false, true},
		{`{"op":"click","target":3}`, false, true, true},
		{`{"op":"click","target":4}`, false, false, true},
		{`{"op":"click","target":5}`, false, false, true},
		{`{"op":"click","target":6}`, false, false, true},
		{`{"op":"click","target":99}`, false, false, true},
		{`{"op":"double_click","target":2}`, false, false, true},
		{`{"op":"right_click","target":2}`, false, false, true},
		{`{"op":"drag","target":1,"to":2}`, false, false, true},
		{`{"op":"key","key":"space"}`, false, false, true},
		{`{"op":"key","key":"save"}`, false, false, true},
		{`{"op":"key","key":"undo"}`, false, false, true},
		{`{"op":"key","key":"next_app"}`, false, false, true},
		{`{"op":"key","key":"new_tab"}`, false, false, true},
		{`{"op":"key","key":"return"}`, false, false, false},
		{`{"op":"key","key":"tab"}`, true, true, true},
		{`{"op":"key","key":"shift_tab"}`, true, true, true},
		{`{"op":"key","key":"address_bar"}`, true, true, true},
		{`{"op":"type","target":3,"text":"Vega"}`, false, false, false},
		{`{"op":"type","target":99,"text":"Vega"}`, false, false, false},
		{`{"op":"type","target":1,"text":"Vega"}`, false, false, false},
		{`{"op":"replace","target":1,"old":"Old","text":"Vega"}`, true, true, true},
		{`{"op":"replace","target":1,"old":"Old","text":"Wrong"}`, false, true, false},
		{`{"op":"replace","target":3,"old":"Old","text":"Vega"}`, false, false, false},
	} {
		for _, scope := range []struct {
			name  string
			c     turnContext
			allow bool
		}{
			{"literal field", turnContext{Mode: "control", Finish: "field", Search: "Vega"}, tc.literal},
			{"ordinary field", turnContext{Mode: "control", Finish: "field"}, tc.field},
			{"query", turnContext{Mode: "control", Search: "Vega"}, tc.search},
			{"unrestricted form", turnContext{Mode: "control"}, true},
		} {
			if scope.c.conflictsWithField(turn, llm.ToolCall{Name: "computer_step", Arguments: tc.args}) == scope.allow {
				t.Errorf("%s: %s, expected allowed=%t", scope.name, tc.args, scope.allow)
			}
		}
	}
}

func TestFieldNeedsFreshFocusAndLiteral(t *testing.T) {
	for _, tc := range []struct {
		items               string
		focus, edit, submit bool
	}{
		{`[{"id":7,"role":"AXTextField","search_field":true}]`, true, false, false},
		{`[{"id":7,"role":"AXComboBox","search_field":true,"focused":true}]`, true, true, false},
		{`[{"id":7,"role":"AXTextField","address_bar":true,"focused":true,"value":"Vega"}]`, true, false, true},
		{`[{"id":7,"role":"AXTextField","focused":true},{"id":8,"role":"AXTextField","search_field":true}]`, false, false, false},
		{`[{"id":7,"role":"AXTextField","search_field":true,"focused":true,"value":"Vega","truncated":true}]`, true, false, false},
		{`[{"id":7,"role":"AXButton","label":"Vega","focused":true}]`, false, false, false},
		{`[{"id":7,"role":"AXTextField","search_field":true,"focused":true},{"id":8,"role":"AXTextField","focused":true}]`, true, false, false},
	} {
		turn := readbackRequest("tab", "").Messages
		turn[2].Content = `{"status":"observed","items":` + tc.items + `}`
		for _, action := range []struct {
			args, finish string
			allow        bool
		}{
			{`{"op":"click","target":7}`, "field", tc.focus},
			{`{"op":"type","target":7,"text":"Vega"}`, "field", tc.edit},
			{`{"op":"type","text":"Vega"}`, "field", tc.edit},
			{`{"op":"key","key":"return"}`, "", tc.submit},
		} {
			scope := turnContext{Mode: "control", Finish: action.finish, Search: "Vega"}
			call := llm.ToolCall{Name: "computer_step", Arguments: action.args}
			if scope.conflictsWithField(turn, call) == action.allow {
				t.Errorf("unexpected decision for %s with %s", action.args, tc.items)
			}
			stale := append([]llm.Message(nil), turn...)
			stale[2].ToolCallID = "unrelated"
			if !scope.conflictsWithField(stale, call) {
				t.Errorf("reused stale controls for %s", action.args)
			}
		}
	}
}

func TestFieldOnlyStopsBeforeUnrelatedInputDispatch(t *testing.T) {
	for _, args := range []string{`{"op":"click","target":2}`, `{"op":"key","key":"space"}`, `{"op":"type","target":3,"text":"Vega"}`} {
		model := &scriptModel{script: [][]llm.Delta{
			{{Done: true, Text: `{"mode":"control","finish":"field","search_text":"Vega"}`}},
			{{Done: true, ToolCalls: []llm.ToolCall{{ID: "out-of-scope", Name: "computer_step", Arguments: args}}}},
			{{Done: true, ToolCalls: []llm.ToolCall{{ID: "corrected", Name: "computer_step", Arguments: `{"op":"type","target":1,"text":"Vega"}`}}}},
		}}
		s := handoffSession(t, model, &fakeEar{}, &DesktopContinuation{}, true)
		if err := s.SendText("Fill the search field with Vega without submitting."); err != nil {
			t.Fatal(err)
		}
		read := waitEvent(t, s, realtime.ToolCall)
		if err := s.RespondTool(read.CallID, `{"status":"observed","items":[{"id":1,"role":"AXTextField","focused":true,"search_field":true},{"id":2,"role":"AXButton"},{"id":3,"role":"AXTextField"}]}`); err != nil {
			t.Fatal(err)
		}
		if next := waitEvent(t, s, realtime.ToolCall); next.CallID != "corrected" {
			t.Errorf("unexpected host proposal %s", next.Arguments)
		}
	}
}

func TestGenericWebInputStillRequiresUnambiguousFocus(t *testing.T) {
	turn := readbackRequest("tab", "").Messages
	call := llm.ToolCall{Name: "computer_step", Arguments: `{"op":"type","text":"Vega","target":1}`}
	c := turnContext{Mode: "control", Finish: "field", Search: "Vega"}
	for _, tc := range []struct {
		view  string
		allow bool
	}{
		{`{"status":"observed","app":"com.apple.Safari","items":[{"id":1,"role":"AXTextField","focused":true,"label":"Catalog"}]}`, true},
		{`{"status":"observed","app":"com.apple.Safari","items":[{"id":1,"role":"AXTextField","focused":true,"label":"Catalog"},{"id":2,"role":"AXTextField"}]}`, false},
		{`{"status":"observed","app":"com.apple.Safari","items":[{"id":1,"role":"AXTextField","focused":true}]}`, false},
		{`{"status":"observed","app":"editor","items":[{"id":1,"role":"AXTextField","focused":true,"label":"Catalog"}]}`, false},
	} {
		turn[2].Content = tc.view
		if c.conflictsWithField(turn, call) == tc.allow {
			t.Fatal(tc.view)
		}
	}
}
