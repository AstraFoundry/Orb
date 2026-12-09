package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/skill"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: Orb has finished onboarding and has not yet told the agent how to learn other harnesses.
// Goal: The first start names the self-evolving skill, and that skill documents learning other harnesses.
// Flow:
// 1. Read the first-start prompt. Expected: it names the self-evolving skill and does not include the skill body.
// 2. Read the skill document. Expected: it contains the learn-harnesses submodule.
// Value: The agent loads one procedure for inherit and borrow, and later turns do not carry the skill body.
func TestFirstStartHarnessSkill(t *testing.T) {
	catalog.Bind(t, "daemon.first-start-harness-skill")
	dir := t.TempDir()

	qt.Step(t, "Read the first-start prompt.")
	prompt, err := skill.NoteStart(dir)
	qt.NoError(t, "first-start prompt", err)
	qt.True(t, "the prompt names the self-evolving skill", strings.Contains(prompt, skill.Name))
	qt.True(t, "the prompt tells the agent to load the skill", strings.Contains(strings.ToLower(prompt), "load"))
	qt.True(t, "the prompt does not include the skill body", !strings.Contains(prompt, "Submodule: "+skill.Submodule))

	qt.Step(t, "Read the skill document.")
	doc := skill.Document()
	qt.True(t, "the skill document contains the learn-harnesses submodule", strings.Contains(doc, skill.Submodule) && strings.Contains(doc, skill.SubmoduleTitle))
	onDisk, err := os.ReadFile(filepath.Join(dir, skill.Category, skill.Name, "SKILL.md"))
	qt.NoError(t, "seed skill on disk", err)
	qt.Equal(t, "the seed skill is the skill document", string(onDisk), doc)
}
