package computer

import (
	"context"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/protocol"
)

func TestProjectionOfCoveredLayerAfterCommit(t *testing.T) {
	ctx := t.Context()
	var committed ink.Scene
	b := DisplayBoard{
		Current:  func(context.Context) (Display, error) { return Display{ID: 1, W: 800, H: 600}, nil },
		Revision: func() uint64 { return 1 },
		Paint: func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
			if s.Preview == nil {
				committed = s
			}
			return nil
		},
	}
	draw := func(id, prior, color string, verify bool) string {
		f := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
		r := b.Step(ctx, step{Op: protocol.DisplayInk, Frame: f, PriorInk: prior, VerifyInk: verify, Ink: &ink.Update{ID: id, Tool: "pen", Phase: "ready", Replace: prior != "", Color: color, Path: "300,150 600,600"}})
		if r.Status != "ink_ready" {
			t.Fatal(r.Status)
		}
		return r.Projection
	}
	first := draw("bottom", "", "red", true)
	if first == "" || draw("cover", "", "green", false) != "" {
		t.Fatal("verification mode")
	}
	top := committed.Marks[1].Projection()
	got := draw("edited", "bottom", "blue", true)
	if len(committed.Marks) != 2 || got != committed.Marks[0].Projection() || got == top || got == first || committed.Marks[1].Projection() != top {
		t.Fatal("wrong layer or stale receipt")
	}
}

// A fresh lease drops transport IDs from earlier marks. A readback that
// compares the full wire structs can mistake this for a background edit.
func TestAppendPreservesProjectionAcrossFrameNamespaces(t *testing.T) {
	ctx := t.Context()
	var committed ink.Scene
	b := DisplayBoard{
		Current:  func(context.Context) (Display, error) { return Display{ID: 1, W: 800, H: 600}, nil },
		Revision: func() uint64 { return 1 },
		Paint: func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
			if s.Preview == nil {
				committed = s
			}
			return nil
		},
	}
	appendMark := func(id, base, color string) string {
		t.Helper()
		token := b.Step(ctx, step{Op: protocol.DisplayBegin, PriorInk: base}).Frame
		out := b.Step(ctx, step{Op: protocol.DisplayInk, Frame: token, VerifyInk: true, Ink: &ink.Update{ID: id, Tool: "pen", Phase: "ready", Color: color, Path: "230,220 530,320"}})
		if out.Status != "ink_ready" || out.Projection == "" {
			t.Fatal(out.Status)
		}
		return out.Projection
	}
	lower := appendMark("first", "", "red")
	before := committed.Marks[0]
	upper := appendMark("cover", "first", "teal")
	if len(committed.Marks) != 2 || before.ID == "" || committed.Marks[0].ID != "" || before.Projection() != lower || committed.Marks[0].Projection() != lower || committed.Marks[1].Projection() != upper || lower == upper {
		t.Fatal("incorrect binding or geometry after append")
	}
}
