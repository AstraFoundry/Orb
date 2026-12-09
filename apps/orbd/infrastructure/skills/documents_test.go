package skills

import (
	"os"
	"path/filepath"
	"testing"

	"orb.local/core/domain"
	"orb.local/core/skill"
)

func TestDocumentSkillLoadsBesideCommands(t *testing.T) {
	dir := t.TempDir()
	if err := skill.Ensure(filepath.Join(dir, "skills")); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(dir, "skills", "echo")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeDef(filepath.Join(skillDir, "skill.json"), definition{
		ID: "echo", Name: "Echo", Kind: "cli", Target: "echo",
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err := (&Service{DataDir: dir}).Load()
	if err != nil {
		t.Fatal(err)
	}
	var doc, cmd bool
	for _, sk := range loaded {
		switch sk.ID {
		case skill.Name:
			doc = sk.Kind == domain.SkillDocument && sk.Name == skill.Name && sk.Description != ""
		case "echo":
			cmd = sk.Kind == domain.SkillCLI
		}
	}
	if !doc || !cmd {
		t.Fatalf("loaded = %#v", loaded)
	}
}

func TestMissingSkillJSONStillFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "skills", "broken"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Service{DataDir: dir}).Load(); err == nil {
		t.Fatal("expected a missing skill.json to fail the load")
	}
}
