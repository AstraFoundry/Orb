package runtime

import (
	"context"
	"path/filepath"
	"strings"

	"orb.local/core/memory"
	"orb.local/core/plugin"
	"orb.local/core/skill"
)

// memoryInstructions stores inherited instruction text inside an HTML comment
// in the facts document, so it is not a fact the user manages.
type memoryInstructions struct {
	mem memory.Service
}

func (m memoryInstructions) AppendHidden(ctx context.Context, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil
	}
	return m.mem.Apply(ctx, "", memory.Change{Scope: memory.Facts, Append: body})
}

func (e *engine) CompleteOnboarding() {
	e.Orb.CompleteOnboarding()
	e.kickInherit()
}

func (e *engine) kickInherit() {
	if e.plugins != nil && !e.plugins.Enabled(plugin.IDInherit) {
		return
	}
	// The prompt is armed even when no borrow offer is configured, so the
	// first start still tells the agent to load the harness skill.
	e.armSkillPrompt()
	if e.offers == nil {
		return
	}
	e.inheritMu.Lock()
	if e.inheriting {
		e.inheritMu.Unlock()
		return
	}
	e.inheriting = true
	e.inheritMu.Unlock()
	go func() {
		defer func() {
			e.inheritMu.Lock()
			e.inheriting = false
			e.inheritMu.Unlock()
		}()
		if err := e.offers.Publish(e.ctx); err != nil && e.ctx.Err() == nil {
			e.log.Warn("inheritance offer", "err", err)
		}
	}()
}

// armSkillPrompt records the session-start skill prompt. The first start
// tells the agent to load the self-evolving skill. Later starts pin
// skills.auto_load, or only that skill. The body stays on disk.
func (e *engine) armSkillPrompt() {
	root := e.skillRoot()
	if root == "" {
		return
	}
	prompt, err := skill.NoteStart(root)
	if err != nil {
		if e.log != nil {
			e.log.Warn("skill prompt", "err", err)
		}
		return
	}
	e.mu.Lock()
	e.skillPrompt = prompt
	e.mu.Unlock()
}

func (e *engine) skillRoot() string {
	if e.dataDir == "" {
		return ""
	}
	return filepath.Join(e.dataDir, "skills")
}

// skillSessionPrompt is the pin chosen for the voice session that is about
// to open. Later turns of that session do not receive it again, and it never
// carries the skill body.
func (e *engine) skillSessionPrompt() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.skillPrompt
}
