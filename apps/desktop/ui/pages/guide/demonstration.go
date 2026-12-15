package guide

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// ZoneHeight is the upper band of the privacy list used for the demo.
const ZoneHeight = 220

// Demonstrate draws in a separate mouse-transparent window. Like Grok Bot's
// PermissionDragGestureView, a ghost travels from the real tile to the list
// twice. Leave the actual switches uncovered when the demonstration ends.
func Demonstrate(c *ui.Context, store *runtime.Store) {
	t := theme.Apply(c)
	c.Root().Background(ui.Transparent)
	g := store.Guide
	if !g.Pane.Takes() || (g.Fallback && !g.Dragging) {
		return
	}
	box := ui.Box(c.Key(g.Shown)).Fill().AccessHidden(true)
	start := ui.Local(box, "start", c.Now)
	elapsed := c.Now().Sub(*start)
	const cycle = 2300 * time.Millisecond
	motion := !c.Preferences().ReduceMotion && !g.Dragging
	if !g.Dragging && elapsed >= 2*cycle {
		return
	}
	if !motion && !g.Dragging {
		c.After(2*cycle - elapsed)
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		u := float32(elapsed%cycle) / float32(cycle)
		strength := float32(.65)
		if motion {
			p.AnimationFrameRate(60)
			strength = min(1, u*8, (1-u)*5)
		}
		if g.Dragging {
			strength = 1
		}
		zone := ui.Rect{X: r.X + 3, Y: r.Y + 3, W: r.W - 6, H: ZoneHeight - 6}
		p.Fill(zone, t.Info.Alpha(.06*strength), 14)
		p.Stroke(zone, t.Info.Alpha(.7*strength), 14, 2)
		if g.Dragging {
			return
		}
		cx := r.X + r.W/2
		// Keep the target away from the switch column on the right.
		y0, y1 := r.Y+r.H-4, r.Y+ZoneHeight/2
		at := func(v float32) (float32, float32) {
			return cx - 38*float32(math.Sin(math.Pi*float64(v))), y0 + (y1-y0)*v
		}
		dashes := float32(math.Ceil(float64(y0-y1) / 13))
		for i := float32(0); i < dashes; i++ {
			x, y := at((i + .5) / dashes)
			xx, yy := at((i + 1) / dashes)
			p.StrokePolyline([][2]float32{{x, y}, {xx, yy}}, 2, t.Info.Alpha(.75*strength))
		}
		// Align the arrowhead to the final tangent, even on short windows.
		angle := math.Atan2(38*math.Pi, float64(y0-y1))
		dx, dy := float32(math.Sin(angle)), float32(math.Cos(angle))
		p.StrokePolyline([][2]float32{
			{cx - 10*dx - 7*dy, y1 + 10*dy - 7*dx},
			{cx, y1},
			{cx - 10*dx + 7*dy, y1 + 10*dy + 7*dx},
		}, 2.5, t.Info.Alpha(strength))
		if !motion {
			return
		}
		v := max(0, min(1, (u-.12)/.55))
		x, y := at(v * v * (3 - 2*v))
		if u > .67 && u < .95 {
			landing := (u - .67) / .28
			radius := 18 + 12*landing
			p.Stroke(ui.Rect{X: cx - radius, Y: y1 - radius, W: 2 * radius, H: 2 * radius}, t.Info.Alpha(1-landing), radius, 2)
		}
		if u > .12 && u < .9 {
			size := 36 * min(1, (u-.12)*10, (.9-u)*10)
			p.Image(icon(g), ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, ui.Contain)
		}
	})
}
