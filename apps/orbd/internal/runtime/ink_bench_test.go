//go:build linux && orbqta && orbbench

package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/ink"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
)

// TestNativeInk runs the actual tool, session and picture checks on the
// foreground application. It needs no model. Inspect pixels independently.
func TestNativeInk(t *testing.T) {
	dir := os.Getenv("ORB_INK_OUTPUT")
	if dir == "" || os.Getenv("DISPLAY") == "" || os.Getenv("ORB_TEST_DISPLAY") != os.Getenv("DISPLAY") {
		t.Skip("requires isolated X11 display and output directory")
	}
	t.Setenv("ORB_BENCH_PIXELS", "1")
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, GuidanceOnly: true, ResponseID: "guide", CallID: "observe"})
	l := &lane{web: helper(ctx, "desktop.py")}
	defer l.web.close()
	overlay := helper(ctx, "ink_linux.py")
	defer overlay.close()
	n := &nativeTrial{exercise: &exercise{lane: l}, discarded: make(chan struct{}, 1)}
	t.Log("interrupt check enabled")
	s := &n.desktop
	s.Driver = n
	bindNativeInk(ctx, s, overlay)
	render := s.Paint
	var paints int
	var owner computer.Window
	s.Paint = func(ctx context.Context, w computer.Window, scene ink.Scene, _ uint64) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		owner = w
		paints++
		return render(ctx, w, scene, 0)
	}
	s.Start(true)
	defer s.Stop()
	tool := computerSteps(n)
	if _, e := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); e != nil {
		t.Fatal(e)
	}
	first := tool.WindowPreview(ctx, "guide", "observe")
	if len(first) == 0 {
		t.Fatal("no picture")
	}
	run := func(cmd string, args ...string) string {
		out, e := exec.CommandContext(ctx, cmd, args...).Output()
		if e != nil {
			t.Fatal(cmd, e)
		}
		return strings.TrimSpace(string(out))
	}
	focus := run("xdotool", "getwindowfocus")
	snapshot := func(label string) {
		time.Sleep(110 * time.Millisecond)
		if run("xdotool", "getwindowfocus") != focus {
			t.Fatal("focus stolen")
		}
		run("import", "-window", "root", filepath.Join(dir, label+".png"))
	}
	snapshot("before")
	if e := os.WriteFile(filepath.Join(dir, "initial.jpg"), first, 0600); e != nil {
		t.Fatal(e)
	}
	send := func(u ink.Update) {
		data, e := json.Marshal(object{"op": "ink", "ink": u})
		if e != nil {
			t.Fatal(e)
		}
		start := time.Now()
		out, e := tool.Run(ctx, data)
		reply, _ := json.Marshal(out)
		if e != nil || !bytes.Contains(reply, []byte(`"status":"ink_`+u.Phase+`"`)) {
			t.Fatal(u.Phase, string(reply), e)
		}
		t.Logf("%s %d ms, %d paints", u.Phase, time.Since(start).Milliseconds(), paints)
	}
	send(ink.Update{ID: "arc", Phase: "begin", Tool: "pen", Color: "red", Width: 6, Path: "250,500 350,400 500,500"})
	snapshot("preview")
	send(ink.Update{ID: "arc", Phase: "delta", Seq: 1, Path: "650,600"})
	send(ink.Update{ID: "arc", Phase: "pause", Seq: 2})
	send(ink.Update{ID: "arc", Phase: "resume", Seq: 3, Path: "750,500"})
	last := ink.Update{ID: "arc", Phase: "ready", Seq: 4, Path: "250,500 350,400 500,500 650,600 750,500"}
	send(last)
	snapshot("committed")
	send(last)
	if paints != 3 {
		t.Fatal("repeated paint")
	}
	snapshot("duplicate")
	send(ink.Update{ID: "label", Phase: "ready", Tool: "text", Color: "blue", Path: "410,360", Text: "Delta"})
	snapshot("label")
	// Sample again while the overlay is visible. Report a missing image as a failure.
	time.Sleep(800 * time.Millisecond)
	frame := s.NextFrame(ctx)
	if len(frame) == 0 {
		t.Fatal("no live picture")
	}
	if e := os.WriteFile(filepath.Join(dir, "live.jpg"), frame, 0600); e != nil {
		t.Fatal(e)
	}
	send(ink.Update{ID: "label", Phase: "erase"})
	send(ink.Update{ID: "cancel", Phase: "begin", Tool: "marker", Path: "100,450 400,450"})
	snapshot("pending")
	send(ink.Update{ID: "cancel", Phase: "cancel", Seq: 1})
	snapshot("cancel")
	// A real pointer at the stroke midpoint must still hit the application.
	run("xdotool", "mousemove", fmt.Sprint(owner.X+owner.W/2), fmt.Sprint(owner.Y+owner.H/2))
	pointer := run("xdotool", "getmouselocation", "--shell")
	t.Logf("pointer %s, client %d", pointer, owner.ID)
	if !strings.HasSuffix(pointer, fmt.Sprintf("WINDOW=%d", owner.ID)) || run("xdotool", "getwindowfocus") != focus {
		t.Fatal("pointer intercepted or focus changed")
	}

	// Pointer movement can change a hovered control. Grant no new ink
	// until a new observation and its corresponding picture are available.
	if _, e := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); e != nil {
		t.Fatal(e)
	}
	picture := tool.WindowPreview(ctx, "guide", "observe")
	if len(picture) == 0 {
		t.Fatal("no post-pointer picture")
	}
	if e := os.WriteFile(filepath.Join(dir, "hover.jpg"), picture, 0600); e != nil {
		t.Fatal(e)
	}
	send(ink.Update{ID: "transient", Phase: "begin", Tool: "pen", Color: "green", Path: "130,220 770,280"})
	snapshot("transient")
	position := func() string { return run("xdotool", "getwindowgeometry", "--shell", fmt.Sprint(owner.ID)) }
	before := position()
	start := time.Now()
	run("xdotool", "windowmove", "--sync", fmt.Sprint(owner.ID), fmt.Sprint(owner.X+36), fmt.Sprint(owner.Y+20))
	after := position()
	t.Logf("move %q to %q", before, after)
	if before == after {
		t.Fatal("window manager did not move target")
	}
	data, _ := json.Marshal(object{"op": "ink", "ink": ink.Update{ID: "transient", Phase: "ready", Seq: 1}})
	out, err := tool.Run(ctx, data)
	reply, _ := json.Marshal(out)
	if err != nil || !bytes.Contains(reply, []byte(`"error"`)) || paints != 8 {
		t.Fatal("late drawing accepted", string(reply))
	}
	t.Logf("moved frame rejected after %d ms", time.Since(start).Milliseconds())
	snapshot("moved")
	start = time.Now()
	if _, e := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); e != nil {
		t.Fatal(e)
	}
	if len(tool.WindowPreview(ctx, "guide", "observe")) == 0 {
		t.Fatal("missing recovery picture")
	}
	send(ink.Update{ID: "correction", Phase: "ready", Tool: "marker", Color: "green", Path: "120,790 770,730"})
	t.Logf("recovery observation through paint %d ms", time.Since(start).Milliseconds())
	snapshot("recovered")

	// Exercise the interruption callback independently of model-selected
	// cancellation. A late, well-formed completion must have no effect.
	send(ink.Update{ID: "unfinished", Phase: "begin", Tool: "pen", Color: "blue", Path: "130,510 770,480"})
	snapshot("unfinished")
	count := paints
	start = time.Now()
	tool.DiscardPreview()
	select {
	case <-n.discarded:
		t.Logf("interrupt through discard %d ms", time.Since(start).Milliseconds())
	case <-time.After(3 * time.Second):
		t.Fatal("missing discard")
	}
	if paints != count+1 {
		t.Fatal("failed to restore committed layer")
	}
	data, _ = json.Marshal(object{"op": "ink", "ink": ink.Update{ID: "unfinished", Phase: "ready", Seq: 1}})
	out, err = tool.Run(ctx, data)
	reply, _ = json.Marshal(out)
	if err != nil || !bytes.Contains(reply, []byte(`"error"`)) || paints != count+1 {
		t.Fatal("interrupted drawing accepted", string(reply))
	}
	snapshot("discarded")
}

// Use one host path for direct probes and live speech. The helper only
// renders the host's validated scene and has no control over the application.
func bindNativeInk(ctx context.Context, s *computer.Session, overlay *rpc) {
	// Sample the real X11 pointer. A move observed between packets must
	// invalidate the same caches as the Mac input monitor. Polling cannot
	// detect an excursion that returns to its origin between reads.
	var input sync.Mutex
	var lastPosition string
	var generation uint64
	s.InputGeneration = func() uint64 {
		input.Lock()
		defer input.Unlock()
		data, err := exec.CommandContext(ctx, "xdotool", "getmouselocation", "--shell").Output()
		current, _, _ := strings.Cut(string(data), "WINDOW=")
		if err != nil || lastPosition != current {
			generation++
			lastPosition = current
		}
		return generation
	}
	s.LiveCapture = computer.WindowJPEG
	s.Front = func(ctx context.Context, w computer.Window) bool {
		out, e := exec.CommandContext(ctx, "xdotool", "getactivewindow").Output()
		return e == nil && strings.TrimSpace(string(out)) == fmt.Sprint(w.ID)
	}
	s.Sharing = func() uint64 { return 1 }
	s.Paint = func(ctx context.Context, w computer.Window, scene ink.Scene, _ uint64) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, e := overlay.call(object{"id": w.ID, "rect": []int{w.X, w.Y, w.W, w.H}, "scene": scene})
		if e == nil {
			fmt.Println("PAINT", len(scene.Marks), "preview", scene.Preview != nil)
		}
		return e
	}
}
