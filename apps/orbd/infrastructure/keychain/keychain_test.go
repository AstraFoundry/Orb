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

func TestDeleteUsesOrbService(t *testing.T) {
	var got []string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		got = append([]string(nil), args...)
		return "", "The specified item could not be found in the keychain.", errors.New("exit status 44")
	}}
	if err := s.Delete(context.Background(), "mcp/context7/API_KEY"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(got, "\x00")
	for _, part := range []string{"delete-generic-password", "-s", Service, "-a", "mcp/context7/API_KEY"} {
		if !strings.Contains(joined, part) {
			t.Fatalf("args missing %q: %q", part, got)
		}
	}
}

func TestLookupUsesOrbService(t *testing.T) {
	var services []string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-s" {
				services = append(services, args[i+1])
			}
		}
		return "secret\n", "", nil
	}}
	for _, ref := range []string{"brain/deepseek", OpenAIAccount} {
		value, err := s.Lookup(context.Background(), ref)
		if err != nil || value != "secret" {
			t.Fatalf("lookup %s: %q %v", ref, value, err)
		}
	}
	if len(services) != 2 || services[0] != Service || services[1] != Service {
		t.Fatalf("services = %q", services)
	}
}

func TestReadServiceOmitsAccount(t *testing.T) {
	var got []string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		got = append([]string(nil), args...)
		return "migrated-key\n", "", nil
	}}
	value, err := s.ReadService(context.Background(), DeepSeekService)
	if err != nil || value != "migrated-key" {
		t.Fatalf("read service: %q %v", value, err)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "find-generic-password -s "+DeepSeekService+" -w") {
		t.Fatalf("args = %q", got)
	}
	if strings.Contains(joined, " -a ") {
		t.Fatalf("service read pinned an account: %q", got)
	}
}

func TestExistsAndAttributesOmitPassword(t *testing.T) {
	var calls [][]string
	s := &Store{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		calls = append(calls, append([]string(nil), args...))
		return "attributes:\n    \"acct\"<blob>=\"cloud-polish\"\n", "", nil
	}}
	ok, err := s.Exists(context.Background(), "Arion", "cloud-polish/deepseek")
	if err != nil || !ok {
		t.Fatalf("exists: %v %v", ok, err)
	}
	dump, err := s.Attributes(context.Background(), "Arion", "cloud-polish")
	if err != nil || !strings.Contains(dump, "cloud-polish") {
		t.Fatalf("attributes: %q %v", dump, err)
	}
	for _, args := range calls {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " -w") || strings.Contains(joined, " -g") {
			t.Fatalf("password flag in %q", args)
		}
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
