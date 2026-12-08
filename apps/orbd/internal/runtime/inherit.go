package runtime

import (
	"context"
	"strings"

	"orb.local/core/memory"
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
