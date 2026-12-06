package datapath

import (
	"path/filepath"
	"testing"
)

func TestDirOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ORB_DATA_DIR", dir)
	got, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("Dir() = %q, want %q", got, dir)
	}
}

func TestDirDefault(t *testing.T) {
	t.Setenv("ORB_DATA_DIR", "")
	got, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "Orb" {
		t.Fatalf("Dir() = %q, want it to end in Orb", got)
	}
}
