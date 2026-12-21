package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestControlPolicyPersistsLocalChoice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "computer-control")
	if on, auto, err := readControlPolicy(path); err != nil || !on || auto {
		t.Fatal(on, auto, err)
	}
	for _, choice := range [][2]bool{{true, true}, {false, true}, {true, false}} {
		if err := saveControlPolicy(path, choice[0], choice[1]); err != nil {
			t.Fatal(err)
		}
		on, auto, err := readControlPolicy(path)
		if err != nil || on != choice[0] || auto != (choice[0] && choice[1]) {
			t.Fatal(on, auto, err)
		}
	}
	if err := os.WriteFile(path, []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if on, auto, err := readControlPolicy(path); err == nil || on || auto {
		t.Fatal("malformed preference granted access")
	}
}
