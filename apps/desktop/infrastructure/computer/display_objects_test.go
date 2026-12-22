package computer

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

func TestSymbolPlaybackNeverScalesBoxes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := Display{ID: 1, W: 1600, H: 1000}
		b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return 1 }}
		u := ink.Update{Phase: "ready", ID: "row", Tool: "pen", Path: "red@2605:20,20 120,120 | blue@2665:300,20 400,120"}
		want, _, err := (ink.Scene{}).Apply(u)
		if err != nil {
			t.Fatal(err)
		}
		var first, second bool
		b.Paint = func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
			if p := s.Preview; p != nil {
				n := len(p.Points)
				if (n != 2 && n != 4) || !slices.Equal(p.Points, want.Marks[0].Points[:n]) {
					t.Fatalf("partial symbol in preview: %v", p.Points)
				}
				first, second = first || n == 2, second || n == 4
			}
			return nil
		}
		frame := b.Step(t.Context(), step{Op: protocol.DisplayBegin}).Frame
		got := b.Step(t.Context(), step{Op: protocol.DisplayInk, Frame: frame, Ink: &u})
		if got.Status != "ink_ready" || !first || !second {
			t.Fatalf("missing progressive symbol frames: %v, %v, %s", first, second, got.Status)
		}
	})
}

func TestCompoundRevisionKeepsSiblingsVisible(t *testing.T) {
	const (
		left    = "green:100,100 100,500"
		right   = "blue:800,100 800,500"
		changed = "red:100,100 100,500"
	)
	for _, mode := range []string{"whole", "stream", "discard", "supersede", "bad_prefix", "cancel_paint", "dismiss_paint"} {
		t.Run(mode, func(t *testing.T) {
			d := Display{ID: 1, W: 1600, H: 1000}
			epoch := uint64(1)
			b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return epoch }}
			// Place the editable group below a confirmed foreground label.
			b.screen, b.epoch = d, epoch
			for _, u := range []ink.Update{
				{ID: "group", Phase: "ready", Tool: "pen", Path: left + " | " + right},
				{ID: "caption", Phase: "ready", Tool: "text", Text: "North", Path: "100,200"},
			} {
				var err error
				b.scene, _, err = b.scene.Apply(u)
				if err != nil {
					t.Fatal(err)
				}
				b.keys = append(b.keys, u.ID)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var paints []ink.Scene
			b.Paint = func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
				paints = append(paints, s)
				if len(paints) == 1 {
					switch mode {
					case "cancel_paint":
						cancel()
					case "dismiss_paint":
						epoch++
					}
				}
				return nil
			}
			begin := func() string { return b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame }
			frame := begin()
			before := b.scene.Marks
			send := func(c context.Context, u ink.Update) Result {
				u.ID = "updated"
				return b.Step(c, step{Op: protocol.DisplayInk, Frame: frame, PriorInk: "group", Ink: &u})
			}
			ready := ink.Update{Phase: "ready", Replace: true, Path: changed + " | " + right}
			if mode == "whole" {
				ready.Tool = "pen"
			} else {
				for _, u := range []ink.Update{
					{Tool: "pen", Phase: "begin", Path: "red:100,100"},
					{Seq: 1, Phase: "pause"},
					{Seq: 2, Phase: "resume", Path: "100,500"},
					{Seq: 3, Phase: "delta", Path: "| " + right},
				} {
					r := send(ctx, u)
					if r.Status != "ink_"+u.Phase || r.Timing.FirstPaintUS != 0 || len(paints) != 0 {
						t.Fatalf("staged edit disturbed an existing object: %v", r)
					}
				}
				ready.Seq = 4
			}
			switch mode {
			case "discard", "supersede", "bad_prefix":
				if mode == "bad_prefix" {
					bad := ready
					bad.Path = left + " | " + right
					if send(ctx, bad).Status == "ink_ready" {
						t.Fatal("accepted conflicting final prefix")
					}
				}
				var fresh string
				if mode == "supersede" {
					fresh = begin()
				}
				b.Discard(frame)
				if send(ctx, ready).Status == "ink_ready" || len(paints) != 0 || b.scene.Preview != nil || !reflect.DeepEqual(before, b.scene.Marks) {
					t.Fatal("staged cancellation repainted or accepted a stale final")
				}
				// A distinct correction still addresses the original group.
				// The discarded attempt cannot erase the correction's lease.
				if mode != "supersede" {
					fresh = begin()
				}
				b.Discard(frame)
				frame = fresh
				ready = ink.Update{Phase: "ready", Tool: "pen", Replace: true, Path: "orange:100,100 100,500 | " + right}
			}
			checks := 0
			r := send(inputgate.With(ctx, func(context.Context) (bool, error) {
				checks++
				return checks <= 2, nil
			}), ready)
			if checks < 3 || len(paints) == 0 {
				t.Fatalf("missing release check or paint: %v", r)
			}
			want, _, err := (ink.Scene{}).Apply(ink.Update{ID: "updated", Tool: "pen", Phase: "ready", Path: ready.Path})
			if err != nil {
				t.Fatal(err)
			}
			if paints[0].Preview != nil || !reflect.DeepEqual(paints[0].Marks, []ink.Stroke{want.Marks[0], before[1]}) {
				t.Fatal("lost sibling, changed stacking order or showed partial revision")
			}
			if mode == "cancel_paint" || mode == "dismiss_paint" {
				if r.Status == "ink_ready" || b.frame != "" || b.keys[0] != "group" || !reflect.DeepEqual(b.scene.Marks, before) {
					t.Fatal("cancelled revision was committed")
				}
				if mode == "cancel_paint" && (len(paints) != 2 || !reflect.DeepEqual(paints[1].Marks, before)) ||
					mode == "dismiss_paint" && len(paints) != 1 {
					t.Fatal("incorrect rollback after interrupted paint")
				}
				return
			}
			b.Discard(frame)
			if r.Status != "ink_ready" || len(paints) != 1 || b.keys[0] != "updated" || !reflect.DeepEqual(b.scene.Marks, paints[0].Marks) {
				t.Fatal("late discard undid the committed edit")
			}
			if b.Step(ctx, step{Op: protocol.DisplayClear, Frame: frame}).Status == "cleared" {
				t.Fatal("discarded frame still accepted commands")
			}
		})
	}
}
