package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"orb.local/orbd/infrastructure/daemonlock"
)

func TestLaunchAgentPlistEscapesPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, label+".plist")
	exe := filepath.Join(dir, "orbd&helper")
	data := filepath.Join(dir, "data<dir>")
	if err := writeLaunchAgent(path, exe, data); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte("orbd&amp;helper")) || bytes.Contains(body, []byte("orbd&helper")) {
		t.Fatalf("executable was not escaped:\n%s", body)
	}
	if !bytes.Contains(body, []byte("data&lt;dir&gt;")) || !bytes.Contains(body, []byte("-data-dir")) {
		t.Fatalf("data directory was not escaped:\n%s", body)
	}
	if !bytes.Contains(body, []byte("<key>KeepAlive</key>")) || !bytes.Contains(body, []byte("<key>RunAtLoad</key>")) {
		t.Fatalf("missing launchd lifetime keys:\n%s", body)
	}
}

func TestDaemonLockIsExclusive(t *testing.T) {
	if os.Getenv("ORB_LOCK_CHILD") == "1" {
		if err := serve(context.Background(), os.Getenv("ORB_LOCK_DIR")); err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			os.Exit(2)
		}
		os.Exit(0)
	}
	dir := t.TempDir()
	lock, err := daemonlock.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDaemonLockIsExclusive$", "-test.count=1")
	cmd.Env = append(os.Environ(), "ORB_LOCK_CHILD=1", "ORB_LOCK_DIR="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("second daemon did not yield: %v\n%s", err, out)
	}
}
