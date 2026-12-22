package runtime

import (
	"context"
	"time"

	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/internal/server"
)

func (t *computerTrace) tick(at time.Time) int64 { return at.Sub(t.origin).Microseconds() }

func (t *computerTrace) steer(previous string, typed bool) {
	if t != nil {
		t.log.Info("steering", "at_us", t.tick(time.Now()), "typed", typed, "previous_response", traceID(previous))
	}
}

// Cross-process monotonic clocks have independent origins. Bracket host
// entry by request start and receipt minus elapsed. The interval covers
// both IPC legs. Never substitute receipt time for an actual paint.
func (t *computerTrace) watch(ctx context.Context, turn realtime.ToolTurn) context.Context {
	if t == nil {
		return ctx
	}
	response, call, preview := traceID(turn.ResponseID), traceID(turn.CallID), turn.InkPreview
	return server.WithComputerTiming(ctx, func(start, end time.Time, m protocol.ComputerTiming, late bool) {
		t.hostTiming(start, end, m, response, call, preview, late)
	})
}
func (t *computerTrace) hostTiming(start, end time.Time, m protocol.ComputerTiming, response, call string, preview, late bool) {
	slack := end.Sub(start).Microseconds() - m.ElapsedUS
	if m.ElapsedUS <= 0 || slack < -1 || m.ReviewUS < 0 || m.ReviewUS > m.ElapsedUS || m.DispatchUS < 0 || m.DispatchUS > m.ElapsedUS || m.FirstPaintUS < 0 || m.FirstPaintUS > m.LastPaintUS || m.LastPaintUS > m.ElapsedUS || (m.FirstPaintUS == 0) != (m.LastPaintUS == 0) {
		return
	}
	at := t.tick(start)
	event := func(offset int64) int64 {
		if offset == 0 {
			return 0
		}
		return at + offset
	}
	t.log.Info("host_timing", "response", response, "call", call, "preview", preview, "late", late, "at_us", at, "uncertainty_us", max(0, slack)+1, "review_us", m.ReviewUS, "dispatch_us", event(m.DispatchUS), "first_paint_us", event(m.FirstPaintUS), "last_paint_us", event(m.LastPaintUS))
}
