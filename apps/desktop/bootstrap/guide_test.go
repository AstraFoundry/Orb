package bootstrap

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestGuideBounds(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 920}
	// Under the pane, beside the sidebar.
	got := guideBounds(mygo.Rectangle{X: 200, Y: 100, Width: 715, Height: 600}, area, 64)
	if got != (mygo.Rectangle{X: 430, Y: 708, Width: 485, Height: 64}) {
		t.Errorf("under the window: %+v", got)
	}
	// A window reaching the bottom: the guide overlaps its foot.
	got = guideBounds(mygo.Rectangle{X: 200, Y: 300, Width: 715, Height: 640}, area, 112)
	if got.Y+got.Height > area.Y+area.Height-guideInset {
		t.Errorf("off the work area: %+v", got)
	}
	// A narrow window: the guide keeps its width and stays on screen.
	got = guideBounds(mygo.Rectangle{X: 1300, Y: 100, Width: 400, Height: 500}, area, 64)
	if got.Width != 360 || got.X+got.Width > area.Width-guideInset {
		t.Errorf("narrow window: %+v", got)
	}
}
