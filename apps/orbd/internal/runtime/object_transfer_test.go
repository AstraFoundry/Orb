package runtime

import (
	"context"
	"image"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// These independent trials use the provider as-is. Only the desktop,
// microphone and speaker are fixtures. The oracle measures the painted
// contours on the synthetic display, without consulting selection, object
// identities, proposed edits, tool receipts or assistant claims.
type transferContour struct {
	points []image.Point
	color  string
	width  int
	marker bool
}

func (p transferContour) bounds() image.Rectangle {
	var b image.Rectangle
	for _, v := range p.points {
		b = b.Union(image.Rectangle{Min: v, Max: v.Add(image.Pt(1, 1))})
	}
	return b
}

func transferTurns(t *testing.T, validAside func(string) bool) func(string, int) []transferContour {
	t.Helper()
	m := liveLayerModel(t)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	t.Cleanup(cancel)
	h := newLayerHost()
	provider := cascade.NewCustom(m, &fakes.Hearing{}, &fakes.Speech{})
	t.Cleanup(func() { provider.Close() })
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, provider, realtime.Config{TextOnly: true, Language: "en"}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, m, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	n := 0
	return func(request string, count int) []transferContour {
		t.Helper()
		n++
		before, opens := h.snapshot()
		if err := rt.SendText(request); err != nil {
			t.Fatal(err)
		}
		var reply strings.Builder
	wait:
		for {
			select {
			case <-ctx.Done():
				t.Fatalf("turn %d: %v", n, ctx.Err())
			case ev, ok := <-rt.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatalf("turn %d failed at %s", n, ev.FailureStage)
				}
				switch ev.Kind {
				case realtime.ResponseText:
					reply.WriteString(ev.Text)
				case realtime.ResponseDone:
					break wait
				}
			}
		}
		frames, sessions := h.snapshot()
		t.Logf("turn %d: %d new frames, %d canvas requests", n, len(frames)-len(before), len(sessions)-len(opens))
		if count == 0 {
			if len(frames) != len(before) || len(sessions) != len(opens) {
				t.Fatalf("turn %d: conversation touched the drawing", n)
			}
			if !validAside(strings.TrimSpace(reply.String())) {
				t.Fatalf("turn %d: unexpected reply to the side turn", n)
			}
			return nil
		}
		if len(frames) == len(before) || frames[len(frames)-1].Preview != nil {
			t.Fatalf("turn %d: no new committed scene", n)
		}
		var got []transferContour
		for _, mark := range frames[len(frames)-1].Marks {
			for _, path := range openingPaths(mark) {
				if path.fill || mark.Tool == "text" || path.points[0].Glyph != "" {
					t.Fatalf("turn %d: unexpected fill, label or symbol", n)
				}
				item := transferContour{color: path.color, width: path.width, marker: path.marker}
				for _, point := range path.points {
					item.points = append(item.points, image.Pt(point.X, point.Y))
				}
				got = append(got, item)
			}
		}
		if len(got) != count {
			t.Fatalf("turn %d: painted %d contours, want %d", n, len(got), count)
		}
		slices.SortFunc(got, func(a, b transferContour) int {
			x, y := a.bounds().Min, b.bounds().Min
			if x.X != y.X {
				return x.X - y.X
			}
			return x.Y - y.Y
		})
		for _, item := range got {
			t.Logf("turn %d: %s bounds=%v width=%d", n, item.color, item.bounds(), item.width)
		}
		return got
	}
}

func TestLiveObjectTransfer(t *testing.T) {
	t.Run("strokes", func(t *testing.T) {
		turn := transferTurns(t, func(s string) bool { return strings.EqualFold(strings.TrimSuffix(s, "."), "May") })
		row := turn("On the upper half of my desktop, draw exactly three short vertical blue strokes side by side, with wide spaces between them. Nothing else.", 3)
		for i, line := range row {
			b := line.bounds()
			if line.color != "blue" || b.Dx() > 3 || b.Dy() < 25 || b.Max.Y > 501 || i > 0 && b.Min.X-row[i-1].bounds().Max.X < 40 {
				t.Fatal("missing the requested three distinct vertical strokes")
			}
		}
		marked := turn("Turn the one between the other two orange. Leave everything else unchanged.", 3)
		row[1].color = "orange"
		if !reflect.DeepEqual(row, marked) {
			t.Fatal("recolor changed geometry, style or the wrong stroke")
		}
		turn("Quick aside, which month comes after April? Just give its English name.", 0)
		pair := turn("Back to the sketch. Remove just the blue stroke to the right of the orange one.", 2)
		if !reflect.DeepEqual(pair, marked[:2]) {
			t.Fatal("deletion affected a survivor or removed the wrong stroke")
		}
		stack := turn("Now move the orange stroke directly below the remaining blue stroke with a small gap. Keep both lengths and leave the blue one in place.", 2)
		fixed, moved := stack[0], stack[1]
		if fixed.color == "orange" {
			fixed, moved = moved, fixed
		}
		a, b := fixed.bounds(), moved.bounds()
		if !reflect.DeepEqual(fixed, pair[0]) || b.Min.Y <= a.Max.Y || b.Min.Y-a.Max.Y > 150 || max(a.Min.X-b.Min.X, b.Min.X-a.Min.X) > 2 {
			t.Fatal("incorrect relative placement or shifted reference")
		}
		delta := b.Min.Sub(pair[1].bounds().Min)
		for i := range moved.points {
			moved.points[i] = moved.points[i].Sub(delta)
		}
		if !reflect.DeepEqual(moved, pair[1]) {
			t.Fatal("translation changed shape or style")
		}
	})
	t.Run("clarification", func(t *testing.T) {
		turn := transferTurns(t, func(s string) bool { return len(s) > 1 && strings.HasSuffix(s, "?") })
		pair := turn("Draw two separate green diamond outlines side by side on my desktop. No fill, labels or other marks.", 2)
		for i, p := range pair {
			b := p.bounds()
			if p.color != "green" || min(b.Dx(), b.Dy()) < 40 || len(p.points) < 5 || p.points[0] != p.points[len(p.points)-1] || i > 0 && b.Min.X <= pair[0].bounds().Max.X {
				t.Fatal("missing the two disjoint closed outlines")
			}
			for _, pt := range p.points {
				dx, dy := 2*pt.X-b.Min.X-b.Max.X+1, 2*pt.Y-b.Min.Y-b.Max.Y+1
				radius := float64(max(dx, -dx))/float64(b.Dx()-1) + float64(max(dy, -dy))/float64(b.Dy()-1)
				if radius < .9 || radius > 1.1 {
					t.Fatal("outline diverges from a diamond")
				}
			}
		}
		turn("I'd like one of those to be purple. Ask me which one before changing anything.", 0)
		edited := turn("The one closer to the left edge.", 2)
		pair[0].color = "purple"
		if !reflect.DeepEqual(edited, pair) {
			t.Fatal("the clarification changed more than the chosen outline color")
		}
	})
}
