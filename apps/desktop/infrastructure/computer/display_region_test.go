package computer

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

type regionFixture struct {
	board    DisplayBoard
	display  Display
	epoch    uint64
	frame    string
	jpeg     []byte
	captures int
	painted  []ink.Scene
}

func regionImage(t *testing.T, size image.Point, change image.Rectangle) []byte {
	t.Helper()
	// A graphic without a text label, independent of window identity.
	im := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(im, image.Rect(size.X/4, size.Y/5, size.X/2, size.Y*4/5), image.White, image.Point{}, draw.Src)
	draw.Draw(im, change, image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, im, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newRegionFixture(t *testing.T, w, h int) *regionFixture {
	t.Helper()
	f := &regionFixture{display: Display{ID: 1, X: -750, Y: 75, W: w, H: h}}
	f.jpeg = regionImage(t, image.Pt(2*w, 2*h), image.Rectangle{})
	f.board.Current = func(context.Context) (Display, error) { return f.display, nil }
	f.board.Revision = func() uint64 { return f.epoch }
	f.board.Paint = func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
		f.painted = append(f.painted, s)
		return nil
	}
	f.board.Locator.Capture = func(context.Context) ([]byte, error) {
		f.captures++
		return f.jpeg, nil
	}
	f.frame = f.board.Step(t.Context(), step{Op: protocol.DisplayBegin}).Frame
	if f.frame == "" {
		t.Fatal("no display token")
	}
	return f
}

func (f *regionFixture) read(t *testing.T) {
	t.Helper()
	data, err := f.board.Snapshot(t.Context(), step{Op: protocol.DisplaySnapshot, Frame: f.frame})
	if err != nil || !bytes.Equal(f.jpeg, data.Image) || f.captures != 1 {
		t.Fatal("snapshot", err, f.captures)
	}
}

func (f *regionFixture) proposal() step {
	return step{Op: protocol.DisplayRegion, Frame: f.frame, Region: &protocol.DisplayRegionBox{Left: 250, Top: 200, Right: 500, Bottom: 800}}
}

func TestDisplayRegionChecksOnlyCurrentCrop(t *testing.T) {
	f := newRegionFixture(t, 703, 419)
	ctx := t.Context()
	f.read(t)
	p := f.proposal()
	// A remote clock or voice animation may change during inference.
	f.jpeg = regionImage(t, image.Pt(1406, 838), image.Rect(1170, 25, 1260, 60))
	if got := f.board.Step(ctx, p); got.Status != "highlighted" || len(got.Items) != 0 || got.Frame != "" || f.captures != 2 || len(f.painted) != 1 {
		t.Fatal("missing passive mark", got, f.captures, len(f.painted))
	}
	if got := regionRect(*p.Region, f.display.bounds()); got != image.Rect(-575, 158, -398, 411) {
		t.Fatal("wrong global bounds", got)
	}
	var bounds image.Rectangle
	for _, pt := range f.painted[0].Marks[0].Points {
		bounds = bounds.Union(image.Rect(pt.X, pt.Y, pt.X+1, pt.Y+1))
	}
	if !image.Rect(250, 200, 500, 800).In(bounds) || !bounds.In(image.Rect(225, 175, 525, 825)) {
		t.Fatal("misplaced outline", bounds)
	}
	if got := f.board.Step(ctx, p); got.Status == "highlighted" || f.captures != 2 || len(f.painted) != 1 {
		t.Fatal("token reused", got)
	}
	f.board.Step(ctx, step{Op: protocol.DisplayBegin})
	if len(f.painted) != 2 || len(f.painted[1].Marks) != 0 {
		t.Fatal("ring persisted")
	}
}

func TestDisplayRegionRejectsStaleOrMixedRequest(t *testing.T) {
	for _, scenario := range []string{"region changed", "scale changed", "revoked", "different display", "new frame", "discard", "cancelled", "held", "held after capture", "mixed", "input", "inverted", "missing", "out of range", "capture error", "cancelled during paint"} {
		t.Run(scenario, func(t *testing.T) {
			f := newRegionFixture(t, 160, 90)
			f.read(t)
			p := f.proposal()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch scenario {
			case "region changed":
				f.jpeg = regionImage(t, image.Pt(320, 180), image.Rect(100, 50, 125, 70))
			case "scale changed":
				f.jpeg = regionImage(t, image.Pt(160, 90), image.Rectangle{})
			case "revoked":
				f.epoch++
			case "different display":
				f.display.ID++
			case "new frame":
				f.board.Step(ctx, step{Op: protocol.DisplayBegin})
			case "discard":
				f.board.Discard(p.Frame)
			case "cancelled":
				cancel()
			case "held", "held after capture":
				ctx = inputgate.With(ctx, func(context.Context) (bool, error) { return scenario == "held" || f.captures == 2, nil })
			case "mixed":
				p.Target = 1
			case "input":
				p.Op = "click"
			case "inverted":
				p.Region.Bottom = 100
			case "missing":
				p.Region = nil
			case "out of range":
				p.Region.Right = 1001
			case "capture error":
				f.board.Locator.Capture = func(context.Context) ([]byte, error) { return nil, errors.New("unavailable") }
			case "cancelled during paint":
				paint := f.board.Paint
				f.board.Paint = func(ctx context.Context, d Display, s ink.Scene, epoch uint64) error {
					cancel()
					return paint(ctx, d, s, epoch)
				}
			}
			got := f.board.Step(ctx, p)
			if !strings.HasPrefix(got.Status, "display_changed") && !strings.HasPrefix(got.Status, "invalid_ink") && got.Status != "display_unavailable" {
				t.Fatal("unexpected result", got)
			}
			if renewed := got.Diagnostic == "region_moved" && got.Frame != "" && got.Frame != p.Frame; renewed != (scenario == "region changed") {
				t.Fatal("incorrect relocation scope", scenario, got)
			}
			if scenario == "cancelled during paint" {
				if len(f.painted) != 2 || len(f.painted[1].Marks) != 0 {
					t.Fatal("interrupted ring not rolled back")
				}
			} else if len(f.painted) > 0 {
				t.Fatal("painted stale proposal")
			}
			if len(f.board.picture.hashes) != 0 || f.board.frame == p.Frame {
				t.Fatal("old snapshot retained")
			}
		})
	}
}

func TestDisplaySnapshotBoundToOneFrame(t *testing.T) {
	ctx := t.Context()
	f := newRegionFixture(t, 160, 90)
	if got := f.board.Step(ctx, f.proposal()); got.Status == "highlighted" {
		t.Fatal("marked without a snapshot")
	}
	if _, err := f.board.Snapshot(ctx, step{Op: protocol.DisplaySnapshot, Frame: f.frame}); err == nil || f.captures != 0 {
		t.Fatal("used frame was promoted to a screen read")
	}
	f.frame = f.board.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
	f.board.Discard(f.frame)
	if _, err := f.board.Snapshot(ctx, step{Op: protocol.DisplaySnapshot, Frame: f.frame}); err == nil || f.captures != 0 {
		t.Fatal("discarded request could read")
	}
	for _, p := range []step{{Op: protocol.DisplaySnapshot}, {Op: protocol.DisplaySnapshot, Frame: "foreign"}, {Op: protocol.DisplaySnapshot, Target: 1}, {Op: protocol.DisplayRegion}} {
		f.frame = f.board.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
		if p.Target != 0 || p.Op == protocol.DisplayRegion {
			p.Frame = f.frame
		}
		if _, err := f.board.Snapshot(ctx, p); err == nil || f.captures != 0 {
			t.Fatal("invalid read reached the display")
		}
	}
	f.frame = f.board.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
	f.read(t)
	if _, err := f.board.Snapshot(ctx, step{Op: protocol.DisplaySnapshot, Frame: f.frame}); err == nil || f.captures != 1 {
		t.Fatal("duplicate snapshot")
	}
	for _, scenario := range []string{"cancelled", "held", "invalid jpeg", "wrong display", "revoked during capture"} {
		t.Run(scenario, func(t *testing.T) {
			f := newRegionFixture(t, 160, 90)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch scenario {
			case "cancelled":
				cancel()
			case "held":
				ctx = inputgate.With(ctx, func(context.Context) (bool, error) { return true, nil })
			case "invalid jpeg":
				f.jpeg = []byte("invalid")
			case "wrong display":
				f.jpeg = regionImage(t, image.Pt(100, 100), image.Rectangle{})
			case "revoked during capture":
				f.board.Locator.Capture = func(context.Context) ([]byte, error) { f.epoch++; return f.jpeg, nil }
			}
			data, err := f.board.Snapshot(ctx, step{Op: protocol.DisplaySnapshot, Frame: f.frame})
			if err == nil || len(data.Image) != 0 || len(f.board.picture.hashes) != 0 || f.board.frame != "" {
				t.Fatal("capture escaped", err)
			}
		})
	}
}
