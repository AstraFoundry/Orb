package macos

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os"
	"testing"
	"time"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/macos/testdata/runloop"
)

// Run only on an idle Mac with a single active display. This creates two
// temporary full-screen Spaces. Control+Arrow is only sent between them.
func TestDisplayInkAcrossSpaces(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_DISPLAY_IT") != "1" || os.Getenv("ORB_SPACES_IT") != "1" {
		t.Skip("requires opt-in Spaces test on an idle desktop")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 52*time.Second)
	t.Cleanup(cancel)
	wait := func(done func() bool) bool {
		for end := time.Now().Add(5 * time.Second); ctx.Err() == nil && time.Now().Before(end); {
			if done() {
				return true
			}
			time.Sleep(80 * time.Millisecond)
		}
		return false
	}
	start := runloop.Fixtures(t, ctx, "testdata/runloop/fixtures/spaces.m")
	original := runloop.CurrentSpace()
	if original.PID <= 0 || original.ID == 0 || !ScreenRecordingGranted() || !AccessibilityGranted() || !runloop.SpaceIdle() {
		t.Skipf("require one display, idle keyboard and existing permissions. Space=%t, front=%t, screen=%t, accessibility=%t, idle=%t", original.ID != 0, original.PID > 0, ScreenRecordingGranted(), AccessibilityGranted(), runloop.SpaceIdle())
	}
	defer ClearDisplayInk()
	// Fixtures close before this cleanup. Let WindowServer finish removing
	// their temporary Spaces before checking the original foreground.
	t.Cleanup(func() {
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end); {
			if runloop.CurrentSpace() == original {
				t.Log("verified original Space and foreground application restored")
				return
			}
			time.Sleep(90 * time.Millisecond)
		}
		s := runloop.CurrentSpace()
		t.Errorf("original Space restored=%t, focus restored=%t", s.ID == original.ID, s.PID == original.PID)
	})
	launch := func(name, color string) runloop.Space {
		t.Helper()
		pid, events := start(name, color)
		select {
		case msg := <-events:
			if msg != "ready" {
				t.Fatal("fixture startup", name)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("fixture timed out", name)
		}
		s := runloop.CurrentSpace()
		if s.PID != pid || s.ID == 0 || s.ID == original.ID || !s.Full {
			t.Fatal("fixture not in its own full-screen Space", name)
		}
		return s
	}
	blue := launch("SpacesBlue", "blue")
	// Let WindowServer settle on the surviving full-screen fixture
	// before terminating that process as well.
	t.Cleanup(func() {
		if runloop.CurrentSpace() != original {
			wait(func() bool { now := runloop.CurrentSpace(); return now == blue || now == original })
		}
	})
	green := launch("SpacesGreen", "green")
	if blue.ID == green.ID {
		t.Fatal("two distinct Spaces required")
	}
	time.Sleep(time.Second)
	board := computer.DisplayBoard{Current: CanvasDisplay, Revision: DisplayInkRevision, Paint: PaintDisplay}
	// Choose the current screen source through Orb's real on-screen target.
	// Never forward a nonfixture PID to the compositor.
	board.Locator.Capture = func(ctx context.Context) ([]byte, error) {
		visible := VisibleTarget(ctx)
		if visible.PID == visible.Front && (visible.PID == blue.PID || visible.PID == green.PID) {
			if b := runloop.CaptureSpaceFixture(visible.PID, false); len(b) > 0 {
				return b, nil
			}
		}
		return nil, errors.New("missing foreground fixture")
	}
	begin := func() string {
		t.Helper()
		r := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayBegin})
		if r.Frame == "" {
			t.Fatal("begin", r.Status)
		}
		return r.Frame
	}
	draw := func(id, path string) {
		t.Helper()
		step := protocol.ComputerStep{Op: protocol.DisplayInk, Frame: begin(), Ink: &ink.Update{ID: id, Phase: "ready", Tool: "pen", Color: "red", Width: 14, Path: path}}
		if r := board.Step(ctx, step); r.Status != "ink_ready" {
			t.Fatal("paint", r.Status)
		}
	}
	check := func(space runloop.Space, second bool) {
		t.Helper()
		if runloop.CurrentSpace() != space {
			t.Fatal("lost focus")
		}
		f := begin()
		shot, err := board.Snapshot(ctx, protocol.ComputerStep{Op: protocol.DisplaySnapshot, Frame: f})
		board.Discard(f)
		if err != nil {
			t.Fatal(err)
		}
		read, err := jpeg.Decode(bytes.NewReader(shot.Image))
		if err != nil {
			t.Fatal(err)
		}
		_, g, b, _ := read.At(read.Bounds().Dx()/2, read.Bounds().Dy()/2).RGBA()
		if space == blue && b < 2*g || space == green && g < 2*b || g+b == 0 {
			t.Fatal("incorrect image source", g, b)
		}
		image, err := jpeg.Decode(bytes.NewReader(runloop.CaptureSpaceFixture(space.PID, true)))
		if err != nil {
			t.Fatal("active-space overlay", err)
		}
		red := func(y int) bool {
			r, g, b, _ := image.At(image.Bounds().Dx()/2, image.Bounds().Dy()*y/1000).RGBA()
			return r > 35000 && r > 2*g && r > 2*b
		}
		if !red(400) || red(600) != second || runloop.CurrentSpace() != space {
			t.Fatalf("ink or foreground mismatch, first=%t second=%t", red(400), red(600))
		}
		t.Logf("source blue=%t, nonactivating overlay, first stroke visible, second=%t", space == blue, second)
	}
	change := func(from, to runloop.Space) {
		t.Helper()
		if !wait(runloop.SpaceIdle) {
			t.Skip("input in progress")
		}
		dir := runloop.SwitchSpace(from, to)
		if dir == 0 {
			t.Skip("test Spaces are not safe adjacent keyboard targets")
		}
		if !wait(func() bool { return runloop.CurrentSpace() == to }) {
			current := runloop.CurrentSpace()
			t.Fatalf("Control+Arrow (%d) did not reach adjacent fixture. At source=%t, destination Space=%t, destination focused=%t", dir, current == from, current.ID == to.ID, current.PID == to.PID)
		}
		// Space IDs can change before the compositor finishes its slide.
		time.Sleep(850 * time.Millisecond)
		t.Logf("verified Control+%s changed the active Space and foreground", map[int]string{-1: "Left", 1: "Right"}[dir])
	}
	draw("before", "300,400 700,400")
	check(green, false)
	change(green, blue)
	check(blue, false)
	draw("after", "300,600 700,600")
	check(blue, true)
	change(blue, green)
	check(green, true)
	if r := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayClear, Frame: begin()}); r.Status != "cleared" || !runloop.CanvasGone() {
		t.Fatal("clear", r.Status)
	}
}
