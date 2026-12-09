package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestQTADaemonLockReleasesOnClose takes the daemon lock directly. It does
// not call serve, so the HTTP server never starts.
func TestQTADaemonLockReleasesOnClose(t *testing.T) {
	dir := t.TempDir()
	first, err := lockDaemon(dir)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	held := first
	t.Cleanup(func() {
		if held != nil {
			_ = held.Close()
			held = nil
		}
	})

	if _, err := lockDaemon(dir); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("second lock while the first holds the file: %v", err)
	}
	if got := openLockFDs(t, dir); len(got) != 1 {
		t.Fatalf("lock fds while held = %v, want the holder only", got)
	}

	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	held = nil
	if got := openLockFDs(t, dir); len(got) != 0 {
		t.Fatalf("lock file left open after the holder closed: %v", got)
	}

	third, err := lockDaemon(dir)
	if err != nil {
		t.Fatalf("third lock after release: %v", err)
	}
	held = third
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	held = nil
	if got := openLockFDs(t, dir); len(got) != 0 {
		t.Fatalf("lock file left open: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "orbd.lock")); err != nil {
		t.Fatal(err)
	}
}

func openLockFDs(t *testing.T, dir string) []string {
	t.Helper()
	want := filepath.Join(dir, "orbd.lock")
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	var hits []string
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join("/proc/self/fd", entry.Name()))
		if err != nil {
			continue
		}
		if target == want {
			hits = append(hits, entry.Name())
		}
	}
	return hits
}
