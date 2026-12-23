package runtime

import (
	"context"
	"time"

	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Both input paths use the same generation counter. A library switch
// starts a separate conversation and cannot pass a drawing capability.
func (e *engine) continuationFor(library string) *cascade.DesktopContinuation {
	e.continuationMu.Lock()
	defer e.continuationMu.Unlock()
	if e.continuation != nil && e.continuationLibrary == library {
		return e.continuation
	}
	e.continuationLibrary = library
	if e.store == nil {
		e.continuation = &cascade.DesktopContinuation{}
		return e.continuation
	}
	ctx, cancel := context.WithTimeout(e.ctx, 250*time.Millisecond)
	saved, err := e.store.Movement(ctx, library)
	cancel()
	if err != nil && e.log != nil {
		e.log.Warn("movement history unavailable")
	}
	// The constructor can retire an invalid record synchronously under
	// continuationMu. Later callbacks must check the same owner under
	// that lock so a drained session cannot overwrite a newer checkpoint.
	var current *cascade.DesktopContinuation
	current = cascade.NewContinuation(saved, func(data []byte) {
		if current != nil {
			e.continuationMu.Lock()
			defer e.continuationMu.Unlock()
			if current != e.continuation {
				return
			}
		}
		ctx, cancel := context.WithTimeout(e.ctx, 250*time.Millisecond)
		defer cancel()
		if err := e.store.SaveMovement(ctx, library, data); err != nil && e.log != nil {
			e.log.Warn("movement history update failed")
		}
	})
	e.continuation = current
	return e.continuation
}
