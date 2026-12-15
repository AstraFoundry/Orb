package bootstrap

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"orb.local/desktop/ui/shared/runtime"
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

func TestComputerGuideSteps(t *testing.T) {
	for _, tc := range []struct {
		screen, control bool
		want            []runtime.GuidePane
	}{
		{false, false, []runtime.GuidePane{runtime.GuideAccessibility, runtime.GuideScreenRecording}},
		{true, false, []runtime.GuidePane{runtime.GuideAccessibility}},
		{false, true, []runtime.GuidePane{runtime.GuideScreenRecording}},
		{true, true, nil},
	} {
		access := runtime.ComputerAccess{ScreenRecording: tc.screen, Accessibility: tc.control}
		if got := access.Missing(); !slices.Equal(got, tc.want) {
			t.Errorf("%+v: got %v, want %v", access, got, tc.want)
		}
	}
}

func TestDragGuideFollowsList(t *testing.T) {
	area := mygo.Rectangle{X: -1512, Y: 25, Width: 1512, Height: 920}
	settings := mygo.Rectangle{X: -1300, Y: 100, Width: 715, Height: 600}
	card := dragCardBounds(settings, area)
	zone := demonstrationBounds(settings, card, area)
	if zone.Y != settings.Y+89 || zone.Y+zone.Height != card.Y || zone.X+zone.Width/2 != card.X+card.Width/2 || card.Y != 716 {
		t.Fatalf("card %+v, demonstration %+v", card, zone)
	}
	settings.X = -430
	settings.Y = 320
	card = dragCardBounds(settings, area)
	if card.X+card.Width > area.X+area.Width-16 || card.Y+card.Height > area.Y+area.Height-16 {
		t.Fatalf("clipped card: %+v", card)
	}
}

func TestGuideWindowTimeout(t *testing.T) {
	start := time.Now()
	if guideExpired(start, time.Time{}, start.Add(time.Second)) || !guideExpired(start, time.Time{}, start.Add(11*time.Second)) {
		t.Fatal("wrong launch timeout")
	}
	if guideExpired(start, start, start.Add(200*time.Millisecond)) || !guideExpired(start, start, start.Add(time.Second)) {
		t.Fatal("wrong timeout for a closed window")
	}
}
