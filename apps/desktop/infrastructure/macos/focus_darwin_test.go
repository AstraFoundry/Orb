package macos

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/macos/testdata/runloop"
)

func TestMain(m *testing.M) {
	if os.Getenv("ORB_IT") == "1" && (os.Getenv("ORB_FOCUS_IT") == "1" || os.Getenv("ORB_DISPLAY_IT") == "1") {
		os.Exit(runloop.Run(m.Run))
	}
	os.Exit(m.Run())
}

// Opt in separately because this test moves focus and clicks a disposable
// window. Only the test application's own PID, window and button may pass.
func TestMinimizedFrontButton(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_FOCUS_IT") != "1" {
		t.Skip("set ORB_IT=1 and ORB_FOCUS_IT=1 on a test desktop")
	}
	if !ScreenRecordingGranted() || !AccessibilityGranted() {
		t.Fatal("the test host needs screen and accessibility access")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	start := focusFixtures(t, ctx)
	wait := func(stage string, ok func() bool) {
		stop := time.Now().Add(10 * time.Second)
		for time.Now().Before(stop) {
			if ok() {
				return
			}
			time.Sleep(60 * time.Millisecond)
		}
		t.Fatalf("timeout at %s", stage)
	}
	pid, events := start("Target")
	var id uint32
	if <-events != "ready" {
		t.Fatal("target not ready")
	}
	wait("target first focus", func() bool {
		w, err := FrontControls(ctx)
		if err != nil || w.App != "si.astrafoundry.fixture.Target" || w.Title != "Review fixture" {
			return false
		}
		id = w.ID
		return id != 0
	})
	front, cover := start("Cover", "minimize")
	if <-cover != "ready" {
		t.Fatal("cover not ready")
	}
	wait("minimized foreground owner", func() bool {
		v := VisibleTarget(ctx)
		if v.Front != front || v.PID != pid || v.ID != id {
			return false
		}
		_, err := FrontControls(ctx)
		return err != nil
	})
	s := computer.Session{Driver: computer.AUV{Path: filepath.Join(t.TempDir(), "no-coordinate-input"), Observe: FrontControls, PressButton: PressButton}, Visible: VisibleTarget,
		Activate: func(c context.Context, v computer.FocusTarget) bool {
			return v.Front == front && v.PID == pid && v.ID == id && ActivateTarget(c, v)
		}}
	s.Review = func(_ context.Context, r computer.Review) bool {
		t.Log("review", r.Op)
		return r.Op == "focus" && r.Detail == "Review fixture" || r.Op == "click" && r.Detail == "Show changes"
	}
	s.Start(false)
	defer s.Stop()
	_, err := s.TrackScreen(ctx, func() ([]byte, error) { return []byte{1}, nil })
	if err != nil {
		t.Fatal(err)
	}
	r := s.Step(ctx, protocol.ComputerStep{Op: "observe"})
	if r.Status != "observed" || r.Surface != id {
		t.Fatalf("observation %s surface=%d want=%d", r.Status, r.Surface, id)
	}
	for _, item := range r.Items {
		if item.Role == "AXButton" && item.Label == "Show changes" {
			result := s.Step(ctx, protocol.ComputerStep{Op: "click", Frame: r.Frame, Target: item.ID})
			select {
			case event := <-events:
				if event != "clicked" {
					t.Fatal(event)
				}
				t.Log("confirmed by fixture", event)
				return
			case <-time.After(2 * time.Second):
				t.Fatal(result.Status)
			}
		}
	}
	t.Fatal("fixture button not found")
}

func focusFixtures(t *testing.T, ctx context.Context) func(string, ...string) (int, <-chan string) {
	return runloop.Fixtures(t, ctx, "testdata/focus.m")
}

// The fixture is active before it has a focused window. Reveal it only
// after the native adapter reports a transient lack of controls.
func TestDelayedForegroundWindow(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_FOCUS_IT") != "1" {
		t.Skip("requires a disposable macOS focus fixture")
	}
	if !ScreenRecordingGranted() || !AccessibilityGranted() {
		t.Fatal("the test host needs screen and accessibility access")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	const app = "si.astrafoundry.fixture.Delayed"
	reveal := filepath.Join(t.TempDir(), "reveal")
	_, events := focusFixtures(t, ctx)("Delayed", "delayed", reveal)
	front, err := strconv.Atoi(<-events)
	path := <-events
	if err != nil || front <= 0 || filepath.Base(path) != "Delayed.app" {
		t.Fatal("fixture unavailable")
	}
	target := computer.AppTarget{Front: front, Name: "Delayed", Path: path, Bundle: app}
	pending := 0
	driver := computer.AUV{Path: filepath.Join(t.TempDir(), "no-coordinate-input"), PressButton: PressButton,
		Observe: func(ctx context.Context) (computer.Window, error) {
			if ForegroundApp() != app {
				t.Fatal("lost fixture focus")
			}
			started := time.Now()
			w, err := FrontControls(ctx)
			t.Logf("AX read elapsed=%s items=%d window=%d err=%v", time.Since(started), len(w.Items), w.ID, err)
			if err == computer.ErrWindowPending {
				pending++
				if pending == 1 {
					if err := os.WriteFile(reveal, []byte("show"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			return w, err
		}}
	s := computer.Session{Driver: driver, ForegroundApp: ForegroundApp, InputGeneration: InputGeneration,
		ResolveApp: func(context.Context, string) computer.AppTarget { return target }, OpenApp: OpenApp,
		Review: func(_ context.Context, r computer.Review) bool {
			if r.Op == "open_app" {
				return r.App == target.Name && r.Detail == path
			}
			return r.Op == "click" && r.Detail == "Show changes"
		}}
	s.Start(false)
	defer s.Stop()
	opened := s.Step(ctx, protocol.ComputerStep{Op: "open_app", Query: target.Name})
	if opened.Status != "app_frontmost" || opened.App != app {
		t.Fatal(opened.Status)
	}
	view := s.Step(ctx, protocol.ComputerStep{Op: "observe", ExpectedApp: opened.App})
	if pending == 0 || view.Status != "observed" || view.App != app || view.Frame == "" {
		t.Fatalf("pending=%d status=%s", pending, view.Status)
	}
	for _, it := range view.Items {
		if it.Role != "AXButton" || it.Label != "Show changes" {
			continue
		}
		result := s.Step(ctx, protocol.ComputerStep{Op: "click", Frame: view.Frame, Target: it.ID})
		if !strings.HasPrefix(result.Status, protocol.InputDelivered) {
			t.Fatal(result.Status, result.Diagnostic)
		}
		select {
		case e := <-events:
			if e != "clicked" {
				t.Fatal("fixture did not confirm click")
			}
			t.Logf("pending reads=%d, effect=%s", pending, e)
			return
		case <-ctx.Done():
			t.Fatal(result.Status)
		}
	}
	t.Fatal("fixture button not found")
}
