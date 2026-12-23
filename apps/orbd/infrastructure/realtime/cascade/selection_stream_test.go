package cascade

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/llm"
)

// A model may wait for response headers in Stream, then deliver the
// selection later. Neither phase grants authority to dispatch a tool.
type delayedSelection struct {
	blockSetup bool
	delay      time.Duration
	calls      int
}

func (m *delayedSelection) Stream(ctx context.Context, _ llm.Request) (<-chan llm.Delta, error) {
	m.calls++
	if m.blockSetup && m.calls == 1 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := make(chan llm.Delta, 1)
	go func() {
		defer close(out)
		select {
		case <-time.After(m.delay):
			out <- llm.Delta{Done: true, Text: `{"mode":"conversation"}`}
		case <-ctx.Done():
		}
	}()
	return out, nil
}

func TestSelectionUsesOneDeadlineAcrossSetupAndDelivery(t *testing.T) {
	for _, tc := range []struct {
		name           string
		block          bool
		delay, elapsed time.Duration
		calls          int
		timeout        bool
	}{
		{"late decision on open stream", false, 8 * time.Second, 8 * time.Second, 1, false},
		{"header stall followed by slow decision", true, 4 * time.Second, decisionTimeout/2 + 4*time.Second, 2, false},
		{"response stalled", false, decisionTimeout * 2, decisionTimeout, 1, true},
		{"both phases stalled", true, decisionTimeout * 2, decisionTimeout, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &delayedSelection{blockSetup: tc.block, delay: tc.delay}
				s := session{provider: &Provider{model: m}}
				start := time.Now()
				raw, err := s.selectionProposal(t.Context(), llm.Request{Tools: []llm.Tool{{Name: "select_context"}}, RequireTool: true}, true)
				if time.Since(start) != tc.elapsed || m.calls != tc.calls {
					t.Fatalf("elapsed %s, calls %d", time.Since(start), m.calls)
				}
				if tc.timeout {
					if !errors.Is(err, context.DeadlineExceeded) || len(raw) > 0 {
						t.Fatalf("late decision accepted: %s %v", raw, err)
					}
				} else if err != nil || string(raw) != `{"mode":"conversation"}` {
					t.Fatalf("lost decision: %s %v", raw, err)
				}
			})
		})
	}
}

func TestExpiredSelectorNeverStartsAnInference(t *testing.T) {
	for _, retry := range []bool{true, false} {
		m := new(delayedSelection)
		s := session{provider: &Provider{model: m}}
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Millisecond))
		raw, err := s.selectionProposal(ctx, llm.Request{}, retry)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || m.calls != 0 || len(raw) != 0 {
			t.Fatalf("expired call admitted: %d, %v", m.calls, err)
		}
	}
}
