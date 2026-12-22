package server

import (
	"context"
	"encoding/json"
	"time"

	"orb.local/core/protocol"
)

type observerKey struct{}
type timingObserver func(time.Time, time.Time, protocol.ComputerTiming, bool)
type pendingTiming struct {
	start   time.Time
	observe timingObserver
}

// WithComputerTiming observes only host durations and whether the reply
// arrived after its action retired. A canceled waiter cannot consume the
// late receipt as an action result. Observers must be nonblocking.
func WithComputerTiming(ctx context.Context, observe func(time.Time, time.Time, protocol.ComputerTiming, bool)) context.Context {
	return context.WithValue(ctx, observerKey{}, timingObserver(observe))
}

// Caller holds p.mu. Keep a bounded tail of retired calls for late paints.
// The observer holds opaque identifiers only, never an action or context.
func (p *peer) watchTiming(ctx context.Context, id string) {
	observe, _ := ctx.Value(observerKey{}).(timingObserver)
	if observe == nil {
		return
	}
	if p.timings == nil {
		p.timings = make(map[string]pendingTiming)
	}
	now := time.Now()
	for k, entry := range p.timings {
		if now.Sub(entry.start) > protocol.HostActionTimeout(protocol.ActionComputer) {
			delete(p.timings, k)
		}
	}
	if len(p.timings) < 128 {
		p.timings[id] = pendingTiming{now, observe}
	}
}
func (entry pendingTiming) report(data json.RawMessage, late bool) {
	if entry.observe == nil {
		return
	}
	end := time.Now()
	var view struct{ Timing *protocol.ComputerTiming }
	if json.Unmarshal(data, &view) == nil && view.Timing != nil {
		entry.observe(entry.start, end, *view.Timing, late)
	}
}
