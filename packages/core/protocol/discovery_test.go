package protocol

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoveryFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	e := Endpoint{Port: 12345, Token: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", PID: 7}
	if err := e.Publish(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, DiscoveryFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
	got, err := ReadEndpoint(dir)
	if err != nil || got != e {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got.URL() != "ws://127.0.0.1:12345/orb" {
		t.Fatal(got.URL())
	}
	if err := os.Chmod(filepath.Join(dir, DiscoveryFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadEndpoint(dir); err == nil {
		t.Fatal("accepted a world-readable discovery file")
	}
}

func TestDiscoveryRejectsIncompleteRecords(t *testing.T) {
	dir := t.TempDir()
	e := Endpoint{Port: 1, Token: "short", PID: 1}
	if err := e.Publish(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadEndpoint(dir); err == nil {
		t.Fatal("accepted a short token")
	}
}
