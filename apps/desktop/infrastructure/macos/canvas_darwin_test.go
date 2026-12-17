package macos

import (
	"context"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/macos/testdata/runloop"
)

// AppKit can report screen parameters changing when Orb's own full-screen
// window leaves the active Space. The display grid stays the same.
func TestDisplayInkSurvivesSpaceNotification(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_DISPLAY_IT") != "1" {
		t.Skip("requires a disposable macOS desktop")
	}
	RegisterDisplayPill(runloop.MakePill())
	defer runloop.ReleasePill()
	defer RegisterDisplayPill(0)
	defer ClearDisplayInk()
	board := computer.DisplayBoard{Current: CanvasDisplay, Revision: DisplayInkRevision, Paint: PaintDisplay}
	ctx := t.Context()
	start := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayBegin})
	if start.Frame == "" {
		t.Fatal(start.Status)
	}
	epoch := DisplayInkRevision()
	send := func(u ink.Update) {
		t.Helper()
		r := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayInk, Frame: start.Frame, Ink: &u})
		if r.Status != "ink_"+u.Phase {
			t.Fatal(r.Status)
		}
		runloop.NotifyScreenParameters()
		if DisplayInkRevision() != epoch || runloop.CanvasGone() {
			t.Fatalf("unchanged display lost the %s stroke", u.Phase)
		}
		if !runloop.PillMatches(true) {
			t.Fatal("drawing covered or opened the voice pill")
		}
	}
	send(ink.Update{ID: "a", Phase: "begin", Tool: "pen", Path: "300,400 500,400"})
	send(ink.Update{ID: "a", Seq: 1, Phase: "delta", Path: "700,400"})
	send(ink.Update{ID: "a", Seq: 2, Phase: "ready", Path: "300,400 500,400 700,400"})
	ClearDisplayInk()
	runloop.NotifyScreenParameters()
	if DisplayInkRevision() == epoch || !runloop.CanvasGone() {
		t.Fatal("explicit dismissal must still retire the canvas")
	}
	if !runloop.PillMatches(false) {
		t.Fatal("dismissal did not restore the voice pill")
	}
}

// Only the test needs screen recording permission. The drawing itself
// gets no app, window, picture or input session, even in this test.
func TestDisplayInkAcrossApplications(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_DISPLAY_IT") != "1" {
		t.Skip("set ORB_IT=1 and ORB_DISPLAY_IT=1 on a test desktop")
	}
	if !ScreenRecordingGranted() {
		t.Fatal("the test host needs screen recording access for compositing checks")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	start := focusFixtures(t, ctx)
	defer ClearDisplayInk()
	root := t.TempDir()
	focus := func(name, side string) int {
		t.Helper()
		pid, events := start(name, side)
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case event := <-events:
			if event != "ready" {
				t.Fatal(name, "not ready")
			}
		}
		for !runloop.Foreground(pid) && ctx.Err() == nil {
			time.Sleep(60 * time.Millisecond)
		}
		if ctx.Err() != nil {
			t.Fatal(name, "failed to activate")
		}
		return pid
	}
	board := computer.DisplayBoard{Current: CanvasDisplay, Revision: DisplayInkRevision, Paint: PaintDisplay}
	left := focus("Left", "left")
	display, err := CanvasDisplay(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A synthetic path is a renderer fixture. Production paths come from the model.
	var points []string
	for i := 0; i <= 96; i++ {
		a := float64(i) * math.Pi / 48
		x := 500 + 205*float64(display.H)/float64(display.W)*math.Pow(math.Sin(a), 3)
		y := 473 - 13*(13*math.Cos(a)-5*math.Cos(2*a)-2*math.Cos(3*a)-math.Cos(4*a))
		points = append(points, fmt.Sprintf("%.0f,%.0f", x, y))
	}
	r := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayBegin})
	u := &ink.Update{ID: "sample", Phase: "ready", Tool: "pen", Color: "red", Width: 10, Path: strings.Join(points, " ")}
	if got := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayInk, Frame: r.Frame, Ink: u}); got.Status != "ink_ready" {
		t.Fatal(got.Status)
	}
	check := func(pid int) int {
		t.Helper()
		name := filepath.Join(root, fmt.Sprintf("%d.png", pid))
		// Let the window server composite after activation and after several
		// hover timer ticks, long enough for window-bound ink to have expired.
		time.Sleep(400 * time.Millisecond)
		if !runloop.Foreground(pid) || !runloop.CaptureCanvas(pid, name) || !runloop.Foreground(pid) {
			t.Fatal("expected a non-key, click-through display panel over the focused fixture")
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := img.Bounds().Dx() / 3; x < img.Bounds().Dx()*2/3; x++ {
				red, green, blue, _ := img.At(x, y).RGBA()
				if red > 39000 && red > 2*green && red > 2*blue {
					n++
				}
			}
		}
		t.Logf("display %dx%d, center red pixels %d", display.W, display.H, n)
		if n < 250 {
			t.Fatal("missing drawing outside the fixture")
		}
		return n
	}
	before := check(left)
	right := focus("Right", "right")
	if after := check(right); math.Abs(float64(after-before)) > 0.05*float64(before) {
		t.Fatal("drawing changed across apps")
	}
	if got := board.Step(ctx, protocol.ComputerStep{Op: protocol.DisplayClear, Frame: r.Frame}); got.Status != "cleared" || !runloop.CanvasGone() || !runloop.Foreground(right) {
		t.Fatal("clear failed or focus changed", got.Status)
	}
}
