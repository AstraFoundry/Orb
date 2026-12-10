package search

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	q := Parse(`project:Orb is:blocked "upload race" retry tag:area:voice 12:30`)
	if !slices.Equal(q.Projects, []string{"orb"}) || !slices.Equal(q.Is, []string{"blocked"}) ||
		!slices.Equal(q.Words, []string{"upload race", "retry", "12:30"}) || !slices.Equal(q.Tags, []string{"area:voice"}) {
		t.Fatalf("query = %+v", q)
	}
}

func TestFilter(t *testing.T) {
	items := []Item{
		{Key: "goal:a", Text: "Fix the flaky upload race", Project: "Orb", Tags: []string{"area:reliability"}, States: []string{"needs-you", "blocked"}, Kind: "goal"},
		{Key: "goal:b", Text: "Add dark mode", Project: "Arion", Tags: []string{"area:ui"}, States: []string{"running"}, Kind: "goal"},
		{Key: "post:c", Text: "订东京机票", Project: "东京行程", Tags: []string{"travel"}, Kind: "deliverable"},
	}
	cases := map[string][]string{
		"":                       {"goal:a", "goal:b", "post:c"},
		"upload":                 {"goal:a"},
		"project:arion":          {"goal:b"},
		"tag:ui":                 {"goal:b"},
		"tag:area":               {"goal:a", "goal:b"},
		"is:blocked":             {"goal:a"},
		"kind:deliverable 东京":    {"post:c"},
		`"dark mode" is:running`: {"goal:b"},
		"reliability":            {"goal:a"},
		"project:orb is:running": {},
	}
	for q, want := range cases {
		if got := Filter(q, items); !slices.Equal(got, want) {
			t.Errorf("Filter(%q) = %v, want %v", q, got, want)
		}
	}
}
