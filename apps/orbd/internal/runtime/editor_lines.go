package runtime

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Keep the reviewed operation unchanged. Present existing literal spans
// in the same shape used by replace. L keys are line numbers in the
// current view only. They never address a host control.
type editorOptions struct {
	Hint    string       `json:"hint"`
	Choices []editorSpan `json:"choices"`
}
type editorSpan struct {
	Key string `json:"key"`
	Old string `json:"old"`
}

// Count consecutive verified edits on the same line only. The hint can
// never block a repair or authorize another input. No old text is stored.
type editorRun struct {
	line, count int
}

func (run *editorRun) observe(items []json.RawMessage, verified bool) *editorOptions {
	prior := *run
	*run = editorRun{}
	var field observedField
	for _, raw := range items {
		var item observedField
		if json.Unmarshal(raw, &item) != nil {
			return nil
		}
		if item.Focused {
			if field.Focused {
				return nil
			}
			field = item
		}
	}
	if field.Role != "AXTextArea" || !field.RangeEditable || field.Truncated || field.InsertOnly || field.ReadOnly || field.VisualOnly ||
		len(field.Value) > 4096 || !strings.Contains(field.Value, "\n") || strings.Count(field.Value, "\n") >= 64 {
		return nil
	}
	var spans []editorSpan
	for number, line := range strings.Split(field.Value, "\n") {
		if strings.TrimSpace(line) == "" || utf8.RuneCountInString(line) > 120 || strings.Index(field.Value, line) != strings.LastIndex(field.Value, line) {
			continue
		}
		spans = append(spans, editorSpan{Key: fmt.Sprintf("L%d", number+1), Old: line})
	}
	if len(spans) == 0 {
		return nil
	}
	out := &editorOptions{
		Hint:    "Plan all requested changes first. For one line use replace. For several use op=plan_edits when offered. For a rewrite prefer draft with the L keys below. For individual edits, copy old exactly. Keep each new line within 120 characters including spaces. Preserve unrelated details. Only Save after all requested changes and only if asked.",
		Choices: spans,
	}
	if verified && field.LastEditLine > 0 && field.LastEditLine <= 1+strings.Count(field.Value, "\n") {
		run.line, run.count = field.LastEditLine, 1
		if run.line == prior.line {
			run.count += prior.count
			out.Hint = fmt.Sprintf("You revised line %d for %d consecutive edits. Check the whole document for missing requirements or broken references. Avoid more revisions to this line unless necessary. ", run.line, run.count) + out.Hint
		}
	}
	return out
}
