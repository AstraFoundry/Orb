package computer

import (
	"context"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

func TestDisplayBoardAcrossTurns(t *testing.T) {
	ctx := t.Context()
	var seen []ink.Scene
	screen := Display{ID: 11, W: 2560, H: 1440}
	epoch := uint64(3)
	b := DisplayBoard{
		Current:  func(context.Context) (Display, error) { return screen, nil },
		Revision: func() uint64 { return epoch },
		Paint: func(_ context.Context, d Display, s ink.Scene, e uint64) error {
			if d != screen || e != epoch {
				t.Fatal("paint on stale display")
			}
			seen = append(seen, s)
			return nil
		},
	}
	begin := func() string {
		f := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
		if f == "" {
			t.Fatal("missing token")
		}
		return f
	}
	first := step{Op: protocol.DisplayInk, Frame: begin(), Ink: &ink.Update{Phase: "ready", ID: "a", Tool: "pen", Color: "red", Path: "420,500 500,610 580,500"}}
	if got := b.Step(ctx, first); got.Status != "ink_ready" {
		t.Fatal(got)
	}
	frames := len(seen)
	if frames < 2 || seen[0].Preview == nil || seen[frames-1].Preview != nil || len(seen[frames-1].Marks) != 1 {
		t.Fatal("expected a moving pen followed by a single committed stroke")
	}
	b.Step(ctx, first)
	if len(seen) != frames {
		t.Fatal("duplicate paint")
	}
	second := step{Op: protocol.DisplayInk, Frame: begin(), Ink: &ink.Update{Phase: "begin", ID: "a", Tool: "pen", Path: "400,400"}}
	if b.Step(ctx, first).Status == "ink_ready" || b.Step(ctx, second).Status != "ink_begin" {
		t.Fatal("incorrect frame scope")
	}
	b.Discard(first.Frame)
	if len(seen) != frames+1 || seen[frames].Preview == nil || len(seen[frames].Marks) != 1 {
		t.Fatal("old interruption erased a new preview")
	}
	b.Discard(second.Frame)
	if len(seen) != frames+2 || seen[frames+1].Preview != nil || len(seen[frames+1].Marks) != 1 {
		t.Fatal("interruption lost confirmed drawing")
	}
	clear := step{Op: protocol.DisplayClear, Frame: begin()}
	if b.Step(ctx, clear).Status != "cleared" || len(seen) != frames+3 || len(seen[frames+2].Marks) != 0 {
		t.Fatal("clear")
	}
	first.Frame = begin()
	b.Step(ctx, first)
	epoch++
	second.Frame = begin()
	if b.Step(ctx, second).Status != "ink_begin" || len(seen[len(seen)-1].Marks) != 0 {
		t.Fatal("closed mark resurrected")
	}
}

func TestDisplayBoardNeverGrantsInput(t *testing.T) {
	for _, tc := range []string{"anchor", "target", "op", "frame", "clear-with-command", "held", "display", "geometry", "dismiss", "interrupt"} {
		t.Run(tc, func(t *testing.T) {
			d := Display{ID: 4, W: 1000, H: 600}
			var epoch uint64
			b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return epoch }, Paint: func(context.Context, Display, ink.Scene, uint64) error { t.Fatal("unexpected paint"); return nil }}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
			p := step{Op: protocol.DisplayInk, Frame: f, Ink: &ink.Update{Phase: "ready", Tool: "pen", ID: "a", Path: "50,50 80,80"}}
			switch tc {
			case "anchor":
				p.Ink.Anchor = "word"
			case "target":
				p.Target = 1
			case "op":
				p.Op = "click"
			case "frame":
				p.Frame = "forged"
			case "clear-with-command":
				p.Op = protocol.DisplayClear
			case "held":
				ctx = inputgate.With(ctx, func(context.Context) (bool, error) { epoch++; return true, nil })
			case "display":
				d.ID++
			case "geometry":
				d.W++
			case "dismiss":
				epoch++
			case "interrupt":
				cancel()
			}
			r := b.Step(ctx, p)
			if !strings.HasPrefix(r.Status, "invalid_ink") && !strings.HasPrefix(r.Status, "display_changed") {
				t.Fatal(r)
			}
		})
	}
}

func TestOwnWindowIsNotAPermissionError(t *testing.T) {
	s := Session{Driver: AUV{Observe: func(context.Context) (Window, error) { return Window{}, ErrOwnWindow }}}
	s.Start(false)
	defer s.Stop()
	if r := s.Step(t.Context(), step{Op: "observe"}); !strings.HasPrefix(r.Status, "own_window:") || r.Frame != "" {
		t.Fatal(r)
	}
}

func TestRevisionBoundToSelectedMark(t *testing.T) {
	ctx := t.Context()
	epoch := uint64(1)
	var visible ink.Scene
	b := DisplayBoard{Current: func(context.Context) (Display, error) { return Display{ID: 1, W: 100, H: 100}, nil }, Revision: func() uint64 { return epoch }, Paint: func(_ context.Context, _ Display, s ink.Scene, _ uint64) error { visible = s; return nil }}
	begin := func() string { return b.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayBegin}).Frame }
	draw := func(frame, id, prior, phase string) string {
		return b.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayInk, Frame: frame, PriorInk: prior, Ink: &ink.Update{ID: id, Phase: phase, Tool: "pen", Path: "22,33 44,55", Replace: prior != "" && phase == "ready"}}).Status
	}
	if draw(begin(), "old", "", "ready") != "ink_ready" || draw(begin(), "last", "", "ready") != "ink_ready" {
		t.Fatal("setup")
	}
	if draw(begin(), "bad", "unknown", "ready") == "ink_ready" || len(visible.Marks) != 2 {
		t.Fatal("replaced unrelated artwork")
	}
	if draw(begin(), "edited", "old", "ready") != "ink_ready" || len(visible.Marks) != 2 || visible.Marks[0].ID != "edited" || visible.Marks[1].ID != "" {
		t.Fatal("older layer not replaced in place")
	}
	if draw(begin(), "bad", "old", "ready") == "ink_ready" {
		t.Fatal("retired identity reused")
	}
	frame := begin()
	if draw(frame, "new", "last", "begin") != "ink_begin" || visible.Preview != nil || len(visible.Marks) != 2 || visible.Marks[0].ID != "edited" || b.scene.Preview == nil {
		t.Fatal("revision must stage its prefix without replacing the original")
	}
	if b.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayInk, Frame: frame, PriorInk: "edited", Ink: &ink.Update{ID: "new", Phase: "ready", Seq: 1, Replace: true}}).Status == "ink_ready" {
		t.Fatal("retargeted during preview")
	}
	b.Discard(frame)
	if len(visible.Marks) != 2 || visible.Preview != nil {
		t.Fatal("cancellation lost original")
	}
	if draw(begin(), "new", "last", "ready") != "ink_ready" || len(visible.Marks) != 2 || visible.Marks[1].ID != "new" {
		t.Fatal("bad replacement")
	}
	epoch++
	if draw(begin(), "stale", "new", "ready") == "ink_ready" {
		t.Fatal("dismissed artwork returned")
	}
}

func TestDisplayBoardAppendOnlyFrame(t *testing.T) {
	ctx := t.Context()
	screen := Display{ID: 1, W: 1200, H: 800}
	epoch := uint64(1)
	paints := 0
	b := DisplayBoard{
		Current:  func(context.Context) (Display, error) { return screen, nil },
		Revision: func() uint64 { return epoch },
		Paint:    func(context.Context, Display, ink.Scene, uint64) error { paints++; return nil },
	}
	begin := func(base string) string { return b.Step(ctx, step{Op: protocol.DisplayBegin, PriorInk: base}).Frame }
	draw := func(frame, id, prior string) string {
		return b.Step(ctx, step{Op: protocol.DisplayInk, Frame: frame, PriorInk: prior, Ink: &ink.Update{
			ID: id, Tool: "pen", Path: "50,50 60,60", Phase: "ready", Replace: prior != "",
		}}).Status
	}
	if draw(begin(""), "first", "") != "ink_ready" || draw(begin("first"), "second", "") != "ink_ready" {
		t.Fatal("setup")
	}
	cancelled := begin("first")
	b.Discard(cancelled)
	if cancelled == "" || draw(cancelled, "late", "") == "ink_ready" {
		t.Fatal("discard before the first packet did not revoke the frame")
	}
	frame := begin("first")
	before := paints
	if frame == "" || b.canSnapshot || begin("missing") != "" || b.frame != frame {
		t.Fatal("unknown base displaced a live frame or granted snapshot access")
	}
	if b.Step(ctx, step{Op: protocol.DisplayClear, Frame: frame}).Status == "cleared" ||
		draw(frame, "edit", "second") == "ink_ready" || paints != before {
		t.Fatal("an addition changed existing layers")
	}
	if draw(frame, "third", "") != "ink_ready" || len(b.scene.Marks) != 3 {
		t.Fatal("could not append to an older layer")
	}
	if draw(begin(""), "edited", "first") != "ink_ready" || begin("first") != "" {
		t.Fatal("retired base still accepted")
	}
	before = paints
	screen.W++
	if begin("edited") != "" {
		t.Fatal("resized canvas accepted a continuation")
	}
	screen.W--
	frame = begin("edited")
	epoch++
	if frame == "" || draw(frame, "late", "") == "ink_ready" || begin("edited") != "" || paints != before {
		t.Fatal("dismissal did not invalidate the continuation")
	}
}
