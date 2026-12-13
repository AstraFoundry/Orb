package plugin

import (
	"strings"
	"testing"

	"orb.local/core/domain"
)

func TestParseViewStatic(t *testing.T) {
	view, problems := ParseView("ui/today.json", []byte(`{
		"title": "Today",
		"icon": "timer",
		"source": {"kind": "static"},
		"tree": {"type": "stack", "children": [{"type": "stat", "label": "Today", "value": "25"}]}
	}`))
	if len(problems) != 0 || view.Tree == nil || view.Source.Kind != "static" {
		t.Fatal(problemText(problems))
	}
}

func TestParseViewRules(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{"tool fast", `{"title":"T","source":{"kind":"tool","tool":"today","every":"1s"}}`, "10s"},
		{"model fast", `{"title":"T","source":{"kind":"model","prompt":"Draw it.","every":"1m"}}`, "10m"},
		{"static empty", `{"title":"T","source":{"kind":"static"}}`, "needs a tree"},
		{"bad event", `{"title":"T","source":{"kind":"static","on":["nope"]},"tree":{"type":"text","text":"Hi"}}`, "Unknown view event"},
		{"chart", `{"title":"T","source":{"kind":"static"},"tree":{"type":"chart","chart":{"version":1,"type":"bar","x":"suite","series":[{"key":"ms"}],"data":[{"suite":"a","ms":1}]}}}`, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, problems := ParseView("ui/v.json", []byte(test.json))
			if test.want == "" {
				if len(problems) != 0 {
					t.Fatal(problemText(problems))
				}
				return
			}
			if !hasProblem(problems, test.want) {
				t.Fatalf("want %q in %s", test.want, problemText(problems))
			}
		})
	}
}

func TestLocalize(t *testing.T) {
	tree := domain.ViewNode{
		Type: "stack",
		Children: []domain.ViewNode{
			{Type: "stat", Label: "Today", Value: "25"},
			{Type: "button", Text: "Start", Action: &domain.ViewAction{Kind: domain.ActTool, Text: "Start", Confirm: "Today"}},
		},
	}
	got := Localize(tree, map[string]string{"Today": "今天", "Start": "开始"})
	if got.Children[0].Label != "今天" || got.Children[1].Text != "开始" || got.Children[1].Action.Confirm != "今天" {
		t.Fatalf("%+v", got)
	}
	if tree.Children[0].Label != "Today" {
		t.Fatal("localize changed the source tree")
	}
	if !strings.Contains(got.Children[0].Value, "25") {
		t.Fatal(got.Children[0].Value)
	}
}
