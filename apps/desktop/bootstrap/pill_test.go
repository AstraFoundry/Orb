package bootstrap

import (
	"testing"

	"github.com/egoist/mygo"
	"orb.local/desktop/ui/pages/control"
	"orb.local/desktop/ui/pages/hud"
)

func TestSinglePillBottomAnchor(t *testing.T) {
	area := mygo.Rectangle{X: 20, Y: 30, Width: 1500, Height: 900}
	bottom := area.Y + area.Height - 18
	center := area.X + area.Width/2
	initial := mygo.Rectangle{X: center - hud.Width/2, Y: bottom - hud.Height, Width: hud.Width, Height: hud.Height}
	r := initial
	for _, size := range [][2]int{{control.Width, control.Height}, {144, control.Height}, {control.Width, control.Height + 122}, {hud.Width, hud.Height}} {
		r = pillBounds(r, area, size[0], size[1])
		if r.X+r.Width/2 != center || r.Y+r.Height != bottom {
			t.Fatal(r)
		}
	}
	if r != initial {
		t.Fatal(r)
	}
	r.X, r.Y = area.X+area.Width-300, area.Y
	r = pillBounds(r, area, control.Width, 200)
	if r.Y != area.Y || r.X+r.Width > area.X+area.Width {
		t.Fatal(r)
	}
}
