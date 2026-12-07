package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/pages/home"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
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
		for _, p := range []string{"/", "/session/s-codex", "/feed/goal/g-dark-mode", "/session/missing", "/feed", "/feed/p-upload-race", "/feed/p-ci-check", "/feed/goal/g-upload-race", "/feed/missing", "/skills", "/triggers", "/memory", "/settings"} {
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
		{"goal", "/feed/goal/g-upload-race", application.English, false},
		{"goal-zh-dark", "/feed/goal/g-dark-mode", application.SimplifiedChinese, true},
		{"skills", "/skills", application.English, false},
		{"triggers", "/triggers", application.English, false},
		{"memory", "/memory", application.SimplifiedChinese, false},
		{"settings", "/settings", application.English, false},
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

// TestOrbFlight writes the Orb leaving Home for the feed and coming back, a
// frame every 60 ms, to ORB_SNAPSHOT when set.
func TestOrbFlight(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	if dir == "" {
		t.Skip("ORB_SNAPSHOT not set")
	}
	a, _ := newApp(application.English, "/")
	tt := ui.NewTesterWith(a.View, 1280, 800, ui.TesterOptions{})
	for range 6 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	shot := func(name string) {
		f, err := os.Create(filepath.Join(dir, "flight-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, leg := range []struct{ name, path string }{{"out", "/skills"}, {"back", "/"}} {
		a.Navigate(leg.path)
		for i := range 8 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
			if i%2 == 1 {
				shot(leg.name + "-" + string(rune('0'+i/2)))
			}
		}
	}
}

// TestOrbDocksAwayFromHome checks where the Orb rests, large on the stage
// at Home and small at the top right elsewhere, and that a click on it
// there toggles the conversation.
func TestOrbDocksAwayFromHome(t *testing.T) {
	a, _ := newApp(application.English, "/")
	tt := ui.NewTester(a.View, 1280, 800)
	settle := func() {
		for range 10 {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	label := a.Store.Copy().Text(copy.OrbToggleListen)
	settle()
	r, ok := tt.Find(label)
	if !ok || r.W < home.OrbSize || r.X < theme.SidebarWidth || r.X+r.W > 1280-theme.FeedWidth {
		t.Fatalf("Orb on Home at %+v (found %t)", r, ok)
	}
	a.Navigate("/settings")
	settle()
	r, ok = tt.Find(label)
	cx, cy := r.X+r.W/2, r.Y+r.H*0.46
	if !ok || r.W > theme.DockOrb*2 || cx < 1280-theme.DockReserve || cy > theme.TitleBar {
		t.Fatalf("Orb docked at %+v (found %t)", r, ok)
	}
	before := a.Store.Orb.Snapshot().Voice.Phase
	tt.ClickAt(cx, cy)
	settle()
	if a.Store.Orb.Snapshot().Voice.Phase == before {
		t.Fatalf("clicking the docked Orb left the voice %q", before)
	}
}
