package runtime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEditorOptionsUseOnlyVisibleUniqueLines(t *testing.T) {
	field := observedField{ID: 1, Label: "Body", Role: "AXTextArea", Focused: true, RangeEditable: true, Value: "  Monday\nMonday\n\nsame\nsame\n周末\nx\nxxx"}
	raw := func(it observedField) json.RawMessage {
		b, err := json.Marshal(it)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var run editorRun
	options := run.observe([]json.RawMessage{raw(field)}, false)
	if options == nil || len(options.Choices) != 3 || options.Choices[0].Old != "  Monday" || options.Choices[1].Old != "周末" || options.Choices[2].Old != "xxx" {
		t.Fatal(options)
	}
	if run.observe([]json.RawMessage{raw(field), raw(field)}, false) != nil {
		t.Fatal("multiple focused editors")
	}
	for _, change := range []func(*observedField){
		func(it *observedField) { it.RangeEditable = false },
		func(it *observedField) { it.Truncated = true },
		func(it *observedField) { it.ReadOnly = true },
		func(it *observedField) { it.InsertOnly = true },
		func(it *observedField) { it.VisualOnly = true },
		func(it *observedField) { it.Focused = false },
		func(it *observedField) { it.Role = "AXTextField" },
		func(it *observedField) { it.Value = "once" },
		func(it *observedField) { it.Value = strings.Repeat("part\n", 64) + "other" },
	} {
		other := field
		change(&other)
		if run.observe([]json.RawMessage{raw(other)}, false) != nil {
			t.Fatal("ineligible field")
		}
	}
}

func TestRevisionFeedbackNeedsConsecutiveVerifiedEdits(t *testing.T) {
	var run editorRun
	for _, tc := range []struct {
		line               int
		verified, repeated bool
	}{
		{2, true, false}, {2, true, true}, {2, true, true}, {1, true, false}, {1, false, false},
		{1, true, false}, {7, true, false}, {1, true, false},
	} {
		raw, _ := json.Marshal(observedField{Focused: true, Role: "AXTextArea", RangeEditable: true, Value: "First\nSecond", LastEditLine: tc.line})
		opt := run.observe([]json.RawMessage{raw}, tc.verified)
		if opt == nil || len(opt.Choices) != 2 || strings.Contains(opt.Hint, "consecutive") != tc.repeated {
			t.Fatal(tc, opt)
		}
	}
}
