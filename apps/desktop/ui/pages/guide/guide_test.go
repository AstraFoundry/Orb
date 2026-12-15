package guide

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
)

func init() { typography.Register() }

// TestGuideSnapshot draws both guides; with ORB_SNAPSHOT set it writes them.
func TestGuideSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name string
		pane runtime.GuidePane
		lang application.Language
		dark bool
	}{
		{"microphone-zh", runtime.GuideMicrophone, application.SimplifiedChinese, false},
		{"microphone-host", runtime.GuideMicrophone, application.English, false},
		{"accessibility", runtime.GuideAccessibility, application.English, true},
		{"accessibility-zh", runtime.GuideAccessibility, application.SimplifiedChinese, false},
		{"screen-zh", runtime.GuideScreenRecording, application.SimplifiedChinese, true},
		{"screen-dragging", runtime.GuideScreenRecording, application.English, false},
		{"screen-fallback", runtime.GuideScreenRecording, application.English, false},
	} {
		orb := preview.New(tc.lang, false)
		orb.Static = true
		store := runtime.New(orb)
		store.Dispatch = func(func()) {}
		closed := false
		store.CloseGuide = func() { closed = true }
		store.Guide = runtime.Guide{Pane: tc.pane, Shown: 1, Name: "Orb.app"}
		if tc.name == "microphone-host" {
			store.Guide.Name, store.Guide.Host = "claude.app", true
		}
		if tc.pane.Takes() {
			store.Guide.App = transfer.TextData("/Applications/Orb.app")
			store.Guide.Name = "Orb"
			store.Guide.Step, store.Guide.Total = 1, 2
			if tc.pane == runtime.GuideScreenRecording {
				store.Guide.Step = 2
			}
			store.Guide.Fallback = tc.name == "screen-fallback"
			store.Guide.Dragging = tc.name == "screen-dragging"
		}
		tt := ui.NewTesterWith(func(c *ui.Context) { Render(c, store) }, Width, Height(tc.pane), ui.TesterOptions{Dark: tc.dark})
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		if tc.pane.Takes() {
			title, detail := instructions(store.Copy(), store.Guide)
			if !tt.HasText(title) || detail != "" && !tt.HasText(detail) {
				t.Fatalf("%s: %v", tc.name, tt.Texts())
			}
			r, ok := tt.Find("Orb")
			if !ok || r.Y < 0 || r.Y+r.H > 48 {
				t.Fatalf("tile outside the drag area: %+v", r)
			}
		}
		if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "guide-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
		if err := tt.Click(store.Copy().Text(copy.Close)); err != nil || !closed {
			t.Fatalf("%s: close did not close (%v)", tc.name, err)
		}
	}
}

func TestDragDemonstrationSnapshot(t *testing.T) {
	store := runtime.New(preview.New(application.English, false))
	store.Guide = runtime.Guide{Pane: runtime.GuideAccessibility, Shown: 1}
	tt := ui.NewTester(func(c *ui.Context) { Demonstrate(c, store) }, 460, 480)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "guide-demonstration.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	painted := func() bool {
		img := tt.Image()
		for y := 0; y < 480; y += 5 {
			for x := 0; x < 460; x += 5 {
				if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
					return true
				}
			}
		}
		return false
	}
	if !painted() {
		t.Fatal("missing demonstration")
	}
	tt.Advance(5 * time.Second)
	tt.Frame()
	if painted() {
		t.Fatal("demonstration did not clear")
	}
	store.Guide.Dragging = true
	tt.Frame()
	if !painted() {
		t.Fatal("real drag did not highlight the list")
	}
}

func TestGuideDragCancel(t *testing.T) {
	store := runtime.New(preview.New(application.English, false))
	store.Guide = runtime.Guide{
		Pane: runtime.GuideScreenRecording, Name: "Orb", Shown: 1,
		App: transfer.TextData("/Applications/Orb.app"),
		Drag: func(active, dropped bool) {
			store.Guide.Dragging = active
			if dropped {
				t.Fatal("cancel counted as a drop")
			}
		},
	}
	tt := ui.NewTester(func(c *ui.Context) { Render(c, store) }, Width, Height(store.Guide.Pane))
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Press(Width/2, 24)
	tt.Move(Width/2, 10)
	tt.Frame()
	if !store.Guide.Dragging || !tt.HasText(store.Copy().Text(copy.GuideDrop)) {
		t.Fatalf("tile did not start a drag: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if store.Guide.Dragging || !tt.HasText(store.Copy().Text(copy.GuideDrag)) {
		t.Fatalf("cancel did not restore the instructions: %v", tt.Texts())
	}
}

func TestReducedMotionKeepsDirectionStill(t *testing.T) {
	store := runtime.New(preview.New(application.English, false))
	store.Guide = runtime.Guide{Pane: runtime.GuideAccessibility, Shown: 1}
	tt := ui.NewTester(func(c *ui.Context) { Demonstrate(c, store) }, 460, 480)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	first := bytes.Clone(tt.Image().Pix)
	tt.Advance(time.Second)
	tt.Frame()
	if !bytes.Equal(first, tt.Image().Pix) {
		t.Fatal("direction moved with Reduce Motion")
	}
	tt.Advance(4 * time.Second)
	tt.Frame()
	if bytes.Equal(first, tt.Image().Pix) {
		t.Fatal("static cue missing or left on screen")
	}
}
