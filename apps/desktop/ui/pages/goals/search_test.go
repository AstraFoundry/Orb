package goals

import (
	"slices"
	"testing"
)

func TestSearchFindsByProjectTagAndState(t *testing.T) {
	store := previewStore(t)
	cases := map[string][]string{
		"project:orb kind:goal":     {"goal:g-upload-race"},
		"tag:travel kind:goal":      {"goal:g-trip-flights"},
		"is:decision project:tokyo": {"decision:goal:g-trip-flights:pick-flight"},
		"sync.Once kind:goal":       {"goal:g-upload-race"},
	}
	for q, want := range cases {
		if got := Search(store, q); !slices.Equal(got, want) {
			t.Errorf("Search(%q) = %v, want %v", q, got, want)
		}
	}
}
