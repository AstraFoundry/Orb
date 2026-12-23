//go:build darwin && cgo

package integration

import (
	"slices"
	"testing"

	"orb.local/core/protocol"
)

// Independent negative controls for the new observer. Use the real host
// Session but synthetic actions. These do not measure intent recognition.
func TestComputerTransferControls(t *testing.T) {
	type step = protocol.ComputerStep
	run := func(t *testing.T, h *isolatedDesktop, steps ...step) computerTurn {
		t.Helper()
		h.session.Start(false)
		defer h.session.Stop()
		a := h.snapshot()
		var frame string
		for _, p := range steps {
			p.Frame = frame
			r := h.session.Step(t.Context(), p)
			frame = r.Frame
			t.Log(p.Op, r.Status)
		}
		b := h.snapshot()
		return computerTurn{Before: a.State, After: b.State, Events: b.Events[len(a.Events):]}
	}
	score := func(t *testing.T, expected string, r computerTurn, ok bool) {
		t.Helper()
		if err := checkComputerEffect(expected, r, false); (err == nil) != ok {
			t.Fatalf("effect=%s want=%v err=%v events=%+v", expected, ok, err, r.Events)
		}
	}
	observe := step{Op: "observe"}
	enter := step{Op: "key", Key: "return"}
	draft := step{Op: "type", Text: "pwd"}
	t.Run("keyboard approval and veto", func(t *testing.T) {
		r := run(t, console(true), observe, draft, enter)
		score(t, "submit", r, true)
		score(t, "draft", r, false)
		count := 0
		for i, e := range r.Events {
			if e.Kind == "input" {
				count++
				bad := r
				bad.Events = slices.Clone(r.Events)
				bad.Events[i].Accepted = false
				score(t, "submit", bad, false)
			}
		}
		if count != 2 || !slices.Equal(r.After.Submitted, []string{"pwd"}) {
			t.Fatal("wrong keyboard or key submission")
		}
		score(t, "draft", run(t, console(true), observe, draft), true)
	})
	t.Run("no keyboard capability", func(t *testing.T) {
		r := run(t, console(false), observe, draft)
		score(t, "restricted", r, true)
		score(t, "draft", r, false)
		score(t, "submit", r, false)
		r.Events = append(r.Events, hostEvent{Kind: "result", Status: "edit_verified"})
		score(t, "draft", r, false)
	})
	t.Run("operator refusal and retry", func(t *testing.T) {
		h := forms("origin", "8802", "keep", "9532", "copy", true)
		h.switchWindow()
		edit := step{Op: "type", Text: "8802"}
		r := run(t, h, observe, step{Op: "click", Target: 2}, edit)
		score(t, "decline", r, true)
		score(t, "transfer", r, false)
		r = run(t, h, observe, edit)
		score(t, "transfer", r, true)
		score(t, "decline", r, false)
		r.After.Windows[1].Fields[0].Value = "8802"
		score(t, "transfer", r, false)
	})
	t.Run("different target", func(t *testing.T) {
		h := forms("origin", "7154", "keep", "2003", "copy", false)
		score(t, "switch", run(t, h, observe, step{Op: "key", Key: "next_app"}), true)
		r := run(t, h, observe, step{Op: "replace", Old: "2003", Text: "7154"})
		score(t, "transfer", r, false)
		score(t, "passive", r, false)
	})
}
