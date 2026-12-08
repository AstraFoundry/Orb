package guide

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
)

func init() { typography.Register() }

// TestGuide draws both guides; with ORB_SNAPSHOT set it writes them.
func TestGuide(t *testing.T) {
	for _, tc := range []struct {
		name string
		pane runtime.GuidePane
		lang application.Language
		dark bool
	}{
		{"microphone-zh", runtime.GuideMicrophone, application.SimplifiedChinese, false},
		{"microphone-host", runtime.GuideMicrophone, application.English, false},
		{"accessibility", runtime.GuideAccessibility, application.English, true},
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
		}
		tt := ui.NewTesterWith(func(c *ui.Context) { Render(c, store) }, 485, Height(tc.pane), ui.TesterOptions{Dark: tc.dark})
		tt.Frame()
		if err := tt.Click(store.Copy().Text("close")); err != nil || !closed {
			t.Fatalf("%s: close did not close (%v)", tc.name, err)
		}
		if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "guide-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
}
