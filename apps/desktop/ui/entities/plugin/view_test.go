package plugin

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/shared/typography"
)

func init() { typography.Register() }

// everyType is one valid tree that uses each Orb View v1 component.
func everyType() domain.ViewNode {
	tool := func(name string) *domain.ViewAction {
		return &domain.ViewAction{Kind: domain.ActTool, Tool: name}
	}
	chart, _ := json.Marshal(map[string]any{"version": 1, "type": "bar", "x": "day",
		"series": []map[string]string{{"key": "min", "label": "Minutes"}},
		"data":   []map[string]any{{"day": "Mon", "min": 90}, {"day": "Tue", "min": 120}}})
	return domain.ViewNode{Type: "stack", Children: []domain.ViewNode{
		{Type: "text", Text: "Plugin spec", Style: "title"},
		{Type: "row", Children: []domain.ViewNode{
			{Type: "stat", Label: "Today", Value: "2h 10m", Trend: "up", Tone: "success"},
			{Type: "stat", Label: "Streak", Value: "5 days"},
		}},
		{Type: "section", Title: "This week", Children: []domain.ViewNode{
			{Type: "chart", Chart: chart},
			{Type: "progress", Progress: 0.4, Label: "Focus"},
		}},
		{Type: "divider"},
		{Type: "markdown", Text: "Wrote the **contribution points**."},
		{Type: "row", Children: []domain.ViewNode{
			{Type: "icon", Icon: "timer", Tone: "accent"},
			{Type: "badge", Text: "3 of 4 today", Tone: "info"},
			{Type: "time", Until: time.Now().Add(18 * time.Minute)},
		}},
		{Type: "list", Children: []domain.ViewNode{
			{Type: "item", Title: "Review PR #142", Detail: "Done", Trailing: "25:00", Icon: "circle-check"},
		}},
		{Type: "image", Src: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", Text: "Dot"},
		{Type: "spacer"},
		{Type: "button", ID: "pause", Text: "Pause", Action: tool("pause")},
		{Type: "toggle", ID: "speak", Label: "Say when a session ends", On: true, Action: tool("set_speak")},
		{Type: "select", ID: "length", Label: "Length", Value: "25", Action: tool("set_length"),
			Options: []domain.ViewOption{{ID: "25", Label: "25 minutes"}, {ID: "50", Label: "50 minutes"}}},
		{Type: "field", ID: "task", Label: "What you'll work on", Placeholder: "Press Return to start", Action: tool("start")},
	}}
}

// TestViewDrawsEveryType checks the fixture covers Orb View v1, is valid,
// and draws in both appearances; a button runs its own action.
func TestViewDrawsEveryType(t *testing.T) {
	root := everyType()
	seen := map[string]bool{}
	var walk func(domain.ViewNode)
	walk = func(n domain.ViewNode) {
		seen[n.Type] = true
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	for _, typ := range domain.ViewTypes {
		if !seen[typ] {
			t.Errorf("fixture lacks %q", typ)
		}
	}
	if problems := domain.ValidateView(root); len(problems) > 0 {
		t.Fatalf("fixture is not a valid view: %+v", problems)
	}
	for _, dark := range []bool{false, true} {
		var ran []domain.ViewAction
		state := &ViewState{}
		cat := copy.For(string(application.English))
		tt := ui.NewTesterWith(func(c *ui.Context) {
			theme.Apply(c)
			View(c, theme.Resolve(c), cat, root, ViewProps{
				Run:   func(a domain.ViewAction) { ran = append(ran, a) },
				Open:  func(string) {},
				State: state,
			})
		}, 720, 1400, ui.TesterOptions{Dark: dark})
		tt.Advance(time.Second)
		tt.Frame()
		if err := tt.Click("Pause"); err != nil {
			t.Fatalf("dark=%v: click Pause: %v", dark, err)
		}
		tt.Frame()
		if !slices.ContainsFunc(ran, func(a domain.ViewAction) bool { return a.Tool == "pause" }) {
			t.Errorf("dark=%v: Pause ran %+v", dark, ran)
		}
	}
}

// TestTextReadsTheView checks what Orb reads off a plugin's page.
func TestTextReadsTheView(t *testing.T) {
	got := Text(everyType())
	for _, want := range []string{"Plugin spec", "Today · 2h 10m", "Review PR #142 · Done · 25:00", "Length · 25"} {
		if !strings.Contains(got, want) {
			t.Errorf("Text lacks %q:\n%s", want, got)
		}
	}
}
