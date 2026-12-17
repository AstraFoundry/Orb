package computer

import (
	"context"
	"image"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/protocol"
)

func TestDisplayCaptionUsesOnlyUniqueLiteralGeometry(t *testing.T) {
	d := Display{ID: 1, W: 1000, H: 600}
	size := image.Pt(2000, 1200)
	left := cellWord{Text: "香港", Left: 100, Top: 300, Width: 60, Height: 30, Confidence: .99}
	right := cellWord{Text: "15欧", Left: 166, Top: 300, Width: 61, Height: 30, Confidence: .99}
	same := right
	same.Text = "15O"
	weak := right
	weak.Confidence = .4
	gap := right
	gap.Left += 200
	wrapped := right
	wrapped.Top += 100
	for _, tc := range []struct {
		words []cellWord
		own   bool
		want  string
	}{
		{[]cellWord{left, right}, false, ""},
		{[]cellWord{left, right}, true, "display_missing"},
		{[]cellWord{left, same}, false, "display_missing"},
		{[]cellWord{left, gap}, false, "display_missing"},
		{[]cellWord{left, wrapped}, false, "display_missing"},
		{[]cellWord{left, weak}, false, "display_missing"},
		{[]cellWord{left, right, left, right}, false, "display_ambiguous"},
	} {
		box, status := displayCaption(d, size, tc.words, "香港15欧", []DisplaySurface{{Own: tc.own, X: 40, Y: 140, W: 140, H: 60}})
		if status != tc.want || status == "" && box != image.Rect(50, 150, 114, 165) {
			t.Fatal(box, status, tc.want)
		}
	}
}

func TestDisplayWindowNeedsStableAndVisibleGeometry(t *testing.T) {
	for _, scenario := range []string{"hidden", "moving", "replaced", "duplicate", "foreign", "mixed", "success"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			d := Display{ID: 8, W: 1600, H: 900}
			reads, paints := 0, 0
			b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return 2 },
				Paint: func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
					paints++
					if paints == 1 && (len(s.Marks) != 1 || len(s.Marks[0].Points) < 20) {
						t.Fatal("missing ring")
					}
					return nil
				}}
			b.Locator.Surfaces = func(context.Context, bool) ([]DisplaySurface, error) {
				reads++
				w := DisplaySurface{ID: 3, Title: "Sample", X: 200, Y: 200, W: 300, H: 300}
				switch scenario {
				case "hidden":
					return []DisplaySurface{{ID: 1, W: 1600, H: 900}, w}, nil
				case "moving":
					w.X += reads * 10
				case "replaced":
					w.ID += uint32(reads)
				case "duplicate":
					return []DisplaySurface{{ID: 2, Title: "Sample", X: 900, Y: 200, W: 300, H: 300}, w}, nil
				}
				return []DisplaySurface{w}, nil
			}
			f := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
			p := step{Op: protocol.DisplayWindow, Frame: f, VisibleText: "Sample"}
			if scenario == "foreign" {
				p.Frame = "bad"
			}
			if scenario == "mixed" {
				p.Target = 2
			}
			r := b.Step(ctx, p)
			if scenario == "success" {
				if r.Status != "highlighted" || reads != 2 || paints != 1 || len(r.Items) > 0 || r.Frame != "" {
					t.Fatal(reads, paints, r)
				}
				b.Step(ctx, step{Op: protocol.DisplayBegin})
				if len(b.scene.Marks) != 0 || paints != 2 {
					t.Fatal("temporary ring entered persistent scene")
				}
			} else if paints != 0 || r.Status == "highlighted" {
				t.Fatal(scenario, r)
			}
		})
	}
}

func TestFailedVisualMarkIsNotInputDelivery(t *testing.T) {
	d := fixture()
	s := Session{Driver: d}
	s.Start(false)
	defer s.Stop()
	r := s.Step(t.Context(), step{Op: "observe"})
	d.fail = true
	r = s.Step(t.Context(), step{Op: "circle", Frame: r.Frame, Target: 2})
	if !strings.HasPrefix(r.Status, "mark_unconfirmed:") {
		t.Fatal(r.Status)
	}
}
