package editorial

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ProposedChange contains the model's explicit proposal. Feed text, comments
// and user turns never enter the rule parser as implicit preferences.
type ProposedChange struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Days  int    `json:"days,omitempty"`
}

// Draft validates only the proposed changes. Applying them requires a
// separate reader gesture and a current profile revision.
func Draft(changes []ProposedChange, now time.Time) (string, []Rule, error) {
	if len(changes) < 1 || len(changes) > 4 {
		return "", nil, ErrInvalid
	}
	lines := make([]string, 0, len(changes))
	for _, c := range changes {
		switch c.Kind {
		case "focus", "less", "only", "exclude", "style", "depth", "language", "layout", "visual", "cover":
		default:
			return "", nil, ErrInvalid
		}
		value := strings.TrimSpace(c.Value)
		if value == "" || utf8.RuneCountInString(value) > 100 || strings.ContainsAny(value, "|\n\r") || c.Days < 0 || c.Days > 365 {
			return "", nil, ErrInvalid
		}
		line := fmt.Sprintf("- %s: %s", c.Kind, value)
		if c.Days > 0 {
			line += " | until=" + now.AddDate(0, 0, c.Days).UTC().Format(time.RFC3339)
		}
		lines = append(lines, line)
	}
	draft := strings.Join(lines, "\n")
	plan, err := Compile(draft, now)
	if err != nil || len(plan.Rules) != len(lines) {
		return "", nil, ErrInvalid
	}
	return draft, plan.Rules, nil
}
