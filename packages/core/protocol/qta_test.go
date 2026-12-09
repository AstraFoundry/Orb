package protocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQTADiscoveryPublishesPrivateEndpoint(t *testing.T) {
	dir := t.TempDir()
	firstToken := strings.Repeat("ab", 32)
	secondToken := strings.Repeat("cd", 32)
	first := Endpoint{Port: 18443, Token: firstToken, PID: 4242}
	if err := first.Publish(dir); err != nil {
		t.Fatal(err)
	}
	assertDiscoveryFile(t, dir, first)

	second := Endpoint{Port: 18444, Token: secondToken, PID: 4243}
	if err := second.Publish(dir); err != nil {
		t.Fatal(err)
	}
	assertDiscoveryFile(t, dir, second)
	body, err := os.ReadFile(filepath.Join(dir, DiscoveryFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), firstToken) {
		t.Fatal("previous token still reads back from orbd.json")
	}
}

func TestQTADiscoveryRejectsUnsafeRecords(t *testing.T) {
	token := strings.Repeat("ef", 32)
	cases := []struct {
		name string
		file Endpoint
		mode os.FileMode
	}{
		{name: "mode 0644", file: Endpoint{Port: 9, Token: token, PID: 9}, mode: 0o644},
		{name: "short token", file: Endpoint{Port: 9, Token: "qta-short-token-secret", PID: 9}, mode: 0o600},
		{name: "port 0", file: Endpoint{Port: 0, Token: token, PID: 9}, mode: 0o600},
		{name: "pid 0", file: Endpoint{Port: 9, Token: token, PID: 0}, mode: 0o600},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			body, err := json.Marshal(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, DiscoveryFile)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
			got, err := ReadEndpoint(dir)
			if err == nil {
				t.Fatalf("accepted %+v", got)
			}
			if strings.Contains(err.Error(), tc.file.Token) {
				t.Fatalf("error text includes the token: %s", err)
			}
			if got.Token != "" {
				t.Fatalf("rejected read returned token %q", got.Token)
			}
		})
	}
}

func assertDiscoveryFile(t *testing.T, dir string, want Endpoint) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var sawRecord bool
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".orbd-") {
			t.Fatalf("temp discovery file %s still exists after Publish", name)
		}
		if name == DiscoveryFile {
			sawRecord = true
		}
	}
	if !sawRecord {
		t.Fatal("orbd.json is missing after Publish")
	}
	info, err := os.Stat(filepath.Join(dir, DiscoveryFile))
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
	got, err := ReadEndpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("endpoint %+v, want %+v", got, want)
	}
	if len(got.Token) != 64 {
		t.Fatalf("token length %d", len(got.Token))
	}
}
