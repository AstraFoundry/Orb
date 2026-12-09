package catalog

import (
	"os"

	"orb.local/qta/internal/trace"
)

// A Binder is the part of *testing.T that Bind uses.
type Binder interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
	Skipf(format string, args ...any)
	Cleanup(func())
}

// Bind checks that id is a registered, well-formed case, skips it when it
// should not run, and fails the test if it finishes without a step.
func Bind(t Binder, id string) {
	t.Helper()
	var found *Case
	for i := range registered {
		if registered[i].ID == id {
			found = &registered[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("qta case %s is not registered", id)
		return
	}
	if probs := found.problems(); len(probs) > 0 {
		t.Fatalf("qta case %s: %s", id, join(probs))
		return
	}
	if found.Status != Ready {
		t.Skipf("qta case %s status %s", id, found.Status)
		return
	}
	if has(*found, Live) && os.Getenv("ORB_IT") != "1" {
		t.Skipf("qta case %s is live", id)
		return
	}
	t.Cleanup(func() {
		if trace.Count(t) == 0 {
			t.Errorf("qta case %s took no step", id)
		}
	})
}

func has(c Case, tag Tag) bool {
	for _, got := range c.Tags {
		if got == tag {
			return true
		}
	}
	return false
}

func join(parts []string) string {
	out := parts[0]
	for _, p := range parts[1:] {
		out += "; " + p
	}
	return out
}
