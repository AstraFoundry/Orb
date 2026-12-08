package asr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocateOrder(t *testing.T) {
	dir := t.TempDir()
	orb := filepath.Join(dir, "Orb.app", "Contents", "Resources", "asr", "speech")
	dev := filepath.Join(dir, "Orb Dev.app", "Contents", "Resources", "asr", "speech")
	arion := filepath.Join(dir, "Arion.app", "Contents", "Resources", "asr", "speech")
	if got := Locate([]string{orb, dev, arion}); got != "" {
		t.Fatal(got)
	}
	writeExec(t, arion)
	if got := Locate([]string{orb, dev, arion}); got != arion {
		t.Fatalf("arion: %s", got)
	}
	writeExec(t, dev)
	if got := Locate([]string{orb, dev, arion}); got != dev {
		t.Fatalf("dev: %s", got)
	}
	writeExec(t, orb)
	if got := Locate([]string{orb, dev, arion}); got != orb {
		t.Fatalf("orb: %s", got)
	}
}

func TestCandidatesPreferOrbBeforeArion(t *testing.T) {
	got := Candidates()
	if len(got) == 0 || got[len(got)-1] != ArionWorker {
		t.Fatalf("%v", got)
	}
	for _, path := range got[:len(got)-1] {
		if path == ArionWorker {
			t.Fatalf("arion is not last: %v", got)
		}
	}
}

func writeExec(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}
