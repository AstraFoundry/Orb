package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
)

func newApp(lang application.Language, path string) (*App, *preview.Orb) {
	orb := preview.New(lang, false)
	orb.Static = true
	store := runtime.New(orb)
	store.Dispatch = func(fn func()) {}
	store.Surfaces = orb.Surfaces()
	if err := store.SyncSurfaces(); err != nil {
		panic(err)
	}
	return New(store, path), orb
}

// TestPagesBuild walks every page in both languages and both appearances.
func init() { typography.Register() }

func TestPagesBuild(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		a, _ := newApp(lang, "/")
		tt := ui.NewTester(a.View, 1280, 800)
		for _, p := range []string{"/", "/session/s-codex", "/session/s-cursor", "/session/missing", "/feed", "/feed/p-upload-race", "/feed/p-ci-check", "/feed/goal/g-upload-race", "/feed/missing", "/skills", "/triggers", "/memory", "/settings"} {
			a.Navigate(p)
			tt.Advance(time.Second)
			tt.Frame()
		}
	}
}

// TestSnapshots writes the main window's pages to ORB_SNAPSHOT when set.
func TestSnapshots(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	if dir == "" {
		t.Skip("ORB_SNAPSHOT not set")
	}
	pages := []struct {
		name, path string
		lang       application.Language
		dark       bool
	}{
		{"home", "/", application.English, false},
		{"home-dark", "/", application.English, true},
		{"home-zh", "/", application.SimplifiedChinese, false},
		{"feed", "/feed/p-upload-race", application.English, false},
		{"feed-dark", "/feed/p-upload-race", application.English, true},
		{"feed-zh", "/feed/p-upload-race", application.SimplifiedChinese, false},
		{"session", "/session/s-codex", application.English, false},
		{"session-review", "/session/s-cursor", application.English, false},
		{"skills", "/skills", application.English, false},
		{"triggers", "/triggers", application.English, false},
		{"memory", "/memory", application.SimplifiedChinese, false},
		{"settings", "/settings", application.English, false},
		{"newtask", "/", application.English, true},
		{"home-empty", "/", application.English, false},
	}
	only := os.Getenv("ORB_SNAPSHOT_ONLY")
	for _, p := range pages {
		if only != "" && only != p.name {
			continue
		}
		a, _ := newApp(p.lang, p.path)
		if p.name == "home-empty" {
			_ = a.Store.Orb.UpdateSettings(func(*application.Settings) {})
		}
		if p.name == "newtask" {
			a.newTask.Show(a.Store, "cursor")
		}
		tt := ui.NewTesterWith(a.View, 1280, 800, ui.TesterOptions{Dark: p.dark})
		if os.Getenv("ORB_SNAPSHOT_2X") == "1" {
			tt.SetScale(2)
		}
		for i := 0; i < 8; i++ {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
		f, err := os.Create(filepath.Join(dir, "app-"+p.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
