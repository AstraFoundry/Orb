package settings

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
)

func TestComputerAccessFlow(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		store := runtime.New(preview.New(lang, false))
		cat := store.Copy()
		var grants runtime.ComputerAccess
		store.ReadAccess = func() runtime.ComputerAccess { return grants }
		store.SetComputerPolicy = func(enabled, automatic bool) { store.ComputerEnabled, store.AutoNavigation = enabled, automatic }
		var request runtime.GuidePane
		store.OpenGuide = func(p runtime.GuidePane) bool { request = p; return p != runtime.GuideAccessibility }
		var st State
		st.Reveal("computer")
		tt := ui.NewTester(func(c *ui.Context) { Render(c, theme.Apply(c), store, &st) }, 760, 620)
		tt.Frame()
		if request != "" || !tt.HasText(cat.Text(copy.ComputerOpen)) {
			t.Fatalf("initial access: %v", tt.Texts())
		}
		if err := tt.Click(cat.Format(copy.ComputerOnly, cat.Text(copy.ComputerScreen))); err != nil || request != runtime.GuideScreenRecording {
			t.Fatalf("screen-only action: %v, %s", err, request)
		}
		tt.Frame()
		if err := tt.Click(cat.Format(copy.ComputerOnly, cat.Text(copy.ComputerControl))); err != nil || request != runtime.GuideAccessibility {
			t.Fatalf("accessibility action: %v, %s", err, request)
		}
		tt.Frame()
		if !tt.HasText(cat.Text(copy.ComputerFailed)) {
			t.Fatalf("no failure: %v", tt.Texts())
		}
		store.GuideFailed = false
		store.Guide = runtime.Guide{Pane: runtime.GuideAccessibility}
		tt.Frame()
		if !tt.HasText(cat.Text(copy.ComputerOpening)) {
			t.Fatal("no pending message")
		}
		grants.Accessibility = true
		store.Guide = runtime.Guide{Pane: runtime.GuideScreenRecording, Shown: 1}
		tt.Frame()
		if !tt.HasText(cat.Text(copy.ComputerOpen)) || !tt.HasText(cat.Text(copy.ComputerGranted)) {
			t.Fatalf("second step: %v", tt.Texts())
		}
		store.Guide = runtime.Guide{}
		grants.ScreenRecording = true
		tt.Frame()
		if tt.HasText(cat.Text(copy.ComputerOpen)) {
			t.Fatalf("completed: %v", tt.Texts())
		}
		if !tt.HasText(cat.Text(copy.ComputerGranted)) || !tt.HasText(cat.Text(copy.ControlMode)) {
			t.Fatalf("missing grant rows or missing disclosure: %v", tt.Texts())
		}
		if !store.ComputerEnabled || store.ComputerActive || store.AutoNavigation {
			t.Fatal("expected on-demand manual control")
		}
		clickSwitch(t, tt, cat.Text(copy.ControlMode))
		if store.ComputerEnabled {
			t.Fatal("disable")
		}
		clickSwitch(t, tt, cat.Text(copy.ControlMode))
		if !store.ComputerEnabled {
			t.Fatal("enable")
		}
		tt.SetWindowActive(false)
		tt.Frame()
		grants.Accessibility = false
		tt.SetWindowActive(true)
		tt.Frame()
		if !tt.HasText(cat.Text(copy.ComputerOpen)) {
			t.Fatalf("revocation: %v", tt.Texts())
		}
	}
}

func TestComputerAccessRequiresOrbBundle(t *testing.T) {
	store := runtime.New(preview.New(application.English, false))
	store.ReadAccess = func() runtime.ComputerAccess { return runtime.ComputerAccess{Unbundled: true} }
	tt := ui.NewTester(func(c *ui.Context) { computerAccess(c, theme.Apply(c), store) }, 640, 460)
	tt.Frame()
	if !tt.HasText(store.Copy().Text(copy.ComputerBundle)) || tt.HasText(store.Copy().Text(copy.ComputerOpen)) {
		t.Fatalf("unbundled host offered computer access: %v", tt.Texts())
	}
}

func TestComputerControlModesFlow(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		store := runtime.New(preview.New(lang, false))
		cat := store.Copy()
		store.ReadAccess = func() runtime.ComputerAccess {
			return runtime.ComputerAccess{ScreenRecording: true, Accessibility: true}
		}
		store.SetComputerPolicy = func(enabled, auto bool) {
			store.ComputerEnabled, store.AutoNavigation = enabled, auto
			if !enabled {
				store.ComputerActive, store.ShareFrames = false, false
			}
		}
		store.SetShareFrames = func(on bool) {
			if !store.ComputerEnabled || store.State.Settings.Visual != "live" {
				t.Fatal("unauthorized sharing")
			}
			store.ComputerActive = true
			store.ShareFrames = on
		}
		store.SetControlOptions = func(speed int, scroll bool) { store.ComputerSpeed = speed; store.AutoScroll = scroll }
		var st State
		st.Reveal("computer")
		tt := ui.NewTesterWith(func(c *ui.Context) { Render(c, theme.Apply(c), store, &st) }, 760, 680, ui.TesterOptions{Dark: lang == application.SimplifiedChinese})
		tt.Frame()
		click := func(k copy.Key) {
			t.Helper()
			switch k {
			case copy.ControlMode, copy.ControlAutomatic, copy.ControlStream:
				clickSwitch(t, tt, cat.Text(k))
			default:
				if err := tt.Click(cat.Text(k)); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Frame()
			}
		}
		snapshot := func(name string) {
			if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "computer-"+name+"-"+string(lang)+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
		}
		if store.State.Settings.Visual != "live" || tt.HasText(cat.Text(copy.ControlScroll)) || tt.HasText(cat.Text(copy.SettingsVisual)) || tt.HasText(cat.Text(copy.ControlPace)) {
			t.Fatal(tt.Texts())
		}
		snapshot("collapsed")
		click(copy.ControlMore)
		if !tt.HasText(cat.Text(copy.SettingsVisual)) || !tt.HasText(cat.Text(copy.ControlPace)) || !tt.HasText(cat.Text(copy.ControlScroll)) {
			t.Fatal(tt.Texts())
		}
		snapshot("more")
		click(copy.ControlAutomatic)
		if !store.AutoNavigation || store.ShareFrames || store.ComputerActive || tt.HasText(cat.Text(copy.ControlScroll)) {
			t.Fatal("wrong automatic mode")
		}
		click(copy.ControlStream)
		if !store.ShareFrames || !store.ComputerActive {
			t.Fatal("no image session")
		}
		click(copy.ControlStream)
		if store.ShareFrames || !store.ComputerActive {
			t.Fatal("did not downgrade in place")
		}
		click(copy.ControlMode)
		if store.ComputerEnabled || store.ComputerActive || store.ShareFrames || store.AutoNavigation || tt.HasText(cat.Text(copy.ControlStream)) {
			t.Fatal("control disabled")
		}
		click(copy.ControlMode)
		if store.AutoNavigation || !store.ComputerEnabled {
			t.Fatal("restored auto approval")
		}
		store.State.Settings.Visual = "on-demand"
		tt.Frame()
		if tt.HasText(cat.Text(copy.ControlStream)) {
			t.Fatal("image mode on demand")
		}
		click(copy.ControlLess)
		if tt.HasText(cat.Text(copy.ControlAutomatic)) {
			t.Fatal("still expanded")
		}
	}
}
