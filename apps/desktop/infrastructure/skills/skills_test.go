package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestRunCLI(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "echo")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pwn := filepath.Join(skillDir, "pwned")
	def := definition{
		ID: "echo", Name: "Echo", Kind: "cli", Target: "echo",
		Commands: []command{{
			Name: "say", Args: []string{"name"}, Template: "/bin/echo {name}", Script: "check.sh",
		}, {
			Name: "big", Template: "sh big.sh", Script: "check.sh",
		}, {
			Name: "nap", Template: "sleep 5", Script: "check.sh", TimeoutSec: 1,
		}},
	}
	if err := writeDef(filepath.Join(skillDir, "skill.json"), def); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "big.sh"), []byte("#!/bin/sh\ni=0\nwhile [ \"$i\" -lt 2000 ]; do printf 'xxxxxxxxxx'; i=$((i+1)); done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DataDir: dir, Timeout: 5 * time.Second}
	sk := domain.Skill{ID: "echo", Kind: domain.SkillCLI, Path: skillDir}
	out, err := svc.Run(context.Background(), sk, "say", map[string]string{"name": "hello; touch " + pwn})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "hello; touch "+pwn {
		t.Fatalf("out = %q", out)
	}
	if _, err := os.Stat(pwn); !os.IsNotExist(err) {
		t.Fatal("template was executed by a shell")
	}
	if _, err := svc.Run(context.Background(), sk, "say", nil); err == nil {
		t.Fatal("expected a missing placeholder error")
	}
	big, err := svc.Run(context.Background(), sk, "big", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(big) > maxOutput {
		t.Fatalf("output = %d bytes", len(big))
	}
	if len(big) < maxOutput-4 {
		t.Fatalf("output = %d, want the cap", len(big))
	}
	start := time.Now()
	if _, err := svc.Run(context.Background(), sk, "nap", nil); err == nil {
		t.Fatal("expected a timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took %s", time.Since(start))
	}
}

func TestRunWebEnvelope(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "web")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = \"--check\" ]; then printf '%s\\n' '{\"ok\":true}'; exit 0; fi\nprintf '%s\\n' '{\"ok\":true,\"data\":\"hello\"}'\n"
	if err := os.WriteFile(filepath.Join(skillDir, "run.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := "#!/bin/sh\nprintf '%s\\n' '{\"ok\":false,\"error\":{\"message\":\"nope\"}}'\n"
	if err := os.WriteFile(filepath.Join(skillDir, "bad.sh"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	def := definition{
		ID: "web", Name: "Web", Kind: "web", Target: "https://example.com",
		Commands: []command{
			{Name: "hi", Script: "run.sh"},
			{Name: "bad", Script: "bad.sh"},
		},
	}
	if err := writeDef(filepath.Join(skillDir, "skill.json"), def); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DataDir: dir}
	sk := domain.Skill{Kind: domain.SkillWeb, Path: skillDir}
	out, err := svc.Run(context.Background(), sk, "hi", map[string]string{"q": "x"})
	if err != nil || out != "hello" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := svc.Run(context.Background(), sk, "bad", nil); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Run(context.Background(), sk, "missing", nil); err == nil {
		t.Fatal("expected unknown command")
	}
}

func TestBorrowedSkill(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "mounted", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: demo\ndescription: Do the demo\n---\n\n# Demo\n\nFollow these steps.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"skills":[{"id":"skill:claude:demo","name":"demo","path":"` + skillDir + `","origin":"claude"}]}`)
	if err := os.WriteFile(filepath.Join(dir, "borrowed.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DataDir: dir}
	loaded, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Kind != domain.SkillBorrowed || loaded[0].Name != "demo" || loaded[0].Description != "Do the demo" {
		t.Fatalf("loaded = %#v", loaded)
	}
	out, err := svc.Run(context.Background(), loaded[0], "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "name: demo") || !strings.Contains(out, "Follow these steps.") {
		t.Fatalf("body = %q", out)
	}
}

func TestLearn(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{DataDir: dir, Author: func(ctx context.Context, instructions, skillDir string) error {
		if !strings.Contains(instructions, "9222") || !strings.Contains(instructions, "remote-debugging-port") || !strings.Contains(instructions, "--check") {
			t.Fatalf("instructions missing the contract")
		}
		if _, err := os.Stat(filepath.Join(skillDir, "AUTHORING.md")); err != nil {
			return err
		}
		script := "#!/bin/sh\nif [ \"$1\" = \"--check\" ]; then printf '%s\\n' '{\"ok\":true}'; exit 0; fi\nprintf '%s\\n' \"top $1\"\n"
		if err := os.WriteFile(filepath.Join(skillDir, "top.sh"), []byte(script), 0o644); err != nil {
			return err
		}
		return writeDef(filepath.Join(skillDir, "skill.json"), definition{
			ID: "news-ycombinator-com", Name: "Hacker News", Kind: "cli",
			Description: "Top stories", Target: "https://news.ycombinator.com",
			Commands: []command{{
				Name: "top", Description: "Top stories", Args: []string{"limit"},
				Template: "sh top.sh {limit}", Script: "top.sh",
			}},
		})
	}}
	sk, err := svc.Learn(context.Background(), "https://news.ycombinator.com")
	if err != nil {
		t.Fatal(err)
	}
	if sk.Status != domain.SkillReady || sk.Kind != domain.SkillCLI || sk.ID != "news-ycombinator-com" {
		t.Fatalf("skill = %#v", sk)
	}
	out, err := svc.Run(context.Background(), sk, "top", map[string]string{"limit": "3"})
	if err != nil || strings.TrimSpace(out) != "top 3" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	loaded, err := svc.Load()
	if err != nil || len(loaded) != 1 || loaded[0].ID != sk.ID {
		t.Fatalf("loaded = %#v err=%v", loaded, err)
	}

	app := &Service{DataDir: dir, Author: func(ctx context.Context, instructions, skillDir string) error {
		if !strings.Contains(instructions, "remote-debugging-port") {
			t.Fatal("app contract missing")
		}
		return writeDef(filepath.Join(skillDir, "skill.json"), definition{
			Name: "Example", Kind: "app", Target: "/Applications/Example.app",
			Commands: []command{{Name: "open", Script: "../outside.sh"}},
		})
	}}
	if _, err := app.Learn(context.Background(), "/Applications/Example.app"); err == nil || !strings.Contains(err.Error(), "inside") {
		t.Fatalf("err = %v", err)
	}

	bad := &Service{DataDir: dir, Author: func(ctx context.Context, instructions, skillDir string) error {
		script := "#!/bin/sh\nexit 1\n"
		if err := os.WriteFile(filepath.Join(skillDir, "no.sh"), []byte(script), 0o644); err != nil {
			return err
		}
		return writeDef(filepath.Join(skillDir, "skill.json"), definition{
			Name: "Nope", Kind: "cli", Target: "nope",
			Commands: []command{{Name: "no", Template: "sh no.sh", Script: "no.sh"}},
		})
	}}
	sk, err = bad.Learn(context.Background(), "nope-tool")
	if err == nil || sk.Status != domain.SkillFailed {
		t.Fatalf("skill=%#v err=%v", sk, err)
	}
	if _, err := (&Service{DataDir: dir}).Learn(context.Background(), "https://example.com"); err == nil {
		t.Fatal("expected missing author")
	}
}
