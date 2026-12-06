package keychain

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReadCommand(t *testing.T) {
	var gotName string
	var gotArgs []string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		gotName = name
		gotArgs = append([]string(nil), args...)
		return "top-secret\n", "", nil
	}}
	v, err := s.Read(context.Background(), "codex-deepseek-api-key", "steven")
	if err != nil {
		t.Fatal(err)
	}
	if v != "top-secret" {
		t.Fatalf("value = %q", v)
	}
	if gotName != "/usr/bin/security" {
		t.Fatalf("bin = %s", gotName)
	}
	want := []string{"find-generic-password", "-s", "codex-deepseek-api-key", "-a", "steven", "-w"}
	if strings.Join(gotArgs, " ") != strings.Join(want, " ") {
		t.Fatalf("args = %q", gotArgs)
	}
}

func TestWriteUsesOrbService(t *testing.T) {
	const secret = "super-secret-value"
	var gotArgs []string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		gotArgs = append([]string(nil), args...)
		return "", "item already exists " + secret, errors.New("exit status 45")
	}}
	err := s.Write(context.Background(), "mcp/firecrawl/API_KEY", secret)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret: %s", err)
	}
	joined := strings.Join(gotArgs, "\x00")
	for _, part := range []string{"add-generic-password", "-U", "-s", Service, "-a", "mcp/firecrawl/API_KEY", "-w", secret} {
		if !strings.Contains(joined, part) {
			t.Fatalf("args missing %q: %q", part, gotArgs)
		}
	}
	if strings.Contains(joined, "codex-deepseek-api-key") {
		t.Fatal("write targeted the DeepSeek item")
	}
}

func TestLookupRoutesProfileRefs(t *testing.T) {
	var services []string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-s" {
				services = append(services, args[i+1])
			}
		}
		return "secret\n", "", nil
	}}
	for _, ref := range []string{DeepSeekKeyRef, OpenAIAccount} {
		value, err := s.Lookup(context.Background(), ref)
		if err != nil || value != "secret" {
			t.Fatalf("lookup %s: %q %v", ref, value, err)
		}
	}
	if len(services) != 2 || services[0] != DeepSeekService || services[1] != Service {
		t.Fatalf("services = %q", services)
	}
}

func TestWriteRejectsEmpty(t *testing.T) {
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		t.Fatal("security should not run")
		return "", "", nil
	}}
	if err := s.Write(context.Background(), "acct", ""); err == nil {
		t.Fatal("expected error")
	}
	if _, err := s.Read(context.Background(), "", "acct"); err == nil {
		t.Fatal("expected error")
	}
}
