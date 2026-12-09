package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/core/skill"
)

// TestFirstStartInstructsHarnessSkill records the first-start gap: kickInherit
// used to scan other agents and publish the borrow offer without telling the
// agent to load the self-evolving skill that explains that offer.
func TestFirstStartInstructsHarnessSkill(t *testing.T) {
	dir := t.TempDir()
	e := &engine{dataDir: dir}
	e.kickInherit()

	e.mu.Lock()
	prompt := e.skillPrompt
	e.mu.Unlock()
	if !strings.Contains(prompt, "self-evolving") || !strings.Contains(strings.ToLower(prompt), "load") {
		t.Fatalf("first start does not instruct the agent to load a harness-learning skill: %q", prompt)
	}
	if strings.Contains(prompt, "Submodule: learn-harnesses") {
		t.Fatal("first start included the skill body")
	}
	body, err := os.ReadFile(filepath.Join(dir, "skills", "evolve", "self-evolving", "SKILL.md"))
	if err != nil {
		t.Fatalf("seed skill: %v", err)
	}
	if !strings.Contains(string(body), "learn-harnesses") {
		t.Fatal("skill document does not contain the harness-learning submodule")
	}

	e.kickInherit()
	e.mu.Lock()
	later := e.skillPrompt
	e.mu.Unlock()
	if !strings.Contains(later, "self-evolving") {
		t.Fatalf("later start did not pin the skill: %q", later)
	}
	if strings.Contains(later, "Submodule: learn-harnesses") {
		t.Fatal("later start dumped the skill body")
	}
	if strings.Contains(strings.ToLower(later), "load the self-evolving") {
		t.Fatal("later start repeated the first-start load instruction")
	}
}

func TestSkillToolsListNamesAndViewOneFile(t *testing.T) {
	dir := t.TempDir()
	e := &engine{dataDir: dir}
	e.kickInherit()
	tools := e.optionalVoiceTools(nil, nil, application.Settings{})
	listed, err := tools[toolListSkills].Run(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	names, _ := listed.(map[string]any)["names"].([]string)
	if len(names) != 1 || names[0] != skill.Name {
		t.Fatalf("names = %#v", listed)
	}
	viewed, err := tools[toolViewSkill].Run(context.Background(), json.RawMessage(`{"name":"self-evolving","file":"references/learn-harnesses.md"}`))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := viewed.(map[string]any)["text"].(string)
	if !strings.Contains(text, skill.SubmoduleTitle) {
		t.Fatalf("file = %q", text)
	}
}
