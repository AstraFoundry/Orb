package settings

import (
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
		store.ToggleComputer = func() { store.ComputerActive = !store.ComputerActive }
		var request runtime.GuidePane
		store.OpenGuide = func(p runtime.GuidePane) bool { request = p; return p != runtime.GuideAccessibility }
		tt := ui.NewTester(func(c *ui.Context) { computerAccess(c, theme.Apply(c), store) }, 640, 300)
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
		if !tt.HasText(cat.Text(copy.ComputerGranted)) || !tt.HasText(cat.Text(copy.ControlHint)) {
			t.Fatalf("missing grant rows or missing disclosure: %v", tt.Texts())
		}
		if err := tt.Click(cat.Text(copy.ControlStart)); err != nil || !store.ComputerActive {
			t.Fatalf("start: %v", err)
		}
		tt.Frame()
		if err := tt.Click(cat.Text(copy.ControlStop)); err != nil || store.ComputerActive {
			t.Fatalf("stop: %v", err)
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
	tt := ui.NewTester(func(c *ui.Context) { computerAccess(c, theme.Apply(c), store) }, 640, 300)
	tt.Frame()
	if !tt.HasText(store.Copy().Text(copy.ComputerBundle)) || tt.HasText(store.Copy().Text(copy.ComputerOpen)) {
		t.Fatalf("unbundled host offered computer access: %v", tt.Texts())
	}
}
