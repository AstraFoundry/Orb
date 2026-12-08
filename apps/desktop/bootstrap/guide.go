package bootstrap

import (
	"context"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/infrastructure/macos"
	"orb.local/desktop/ui/pages/guide"
	"orb.local/desktop/ui/shared/runtime"
)

// The settings guide follows System Settings with a nonactivating card under
// its window, as Arion's does. Lists that take a drop offer Orb's .app to
// drag; the microphone list only says to switch Orb on. It closes when the
// consent is given, when the user closes it, or when System Settings goes.
const (
	// guideTick paces the window-server reads: smooth enough to follow a
	// dragged window, and only while a guide is open.
	guideTick = time.Second / 30
	// guideLaunch bounds the wait for System Settings to open.
	guideLaunch = 10 * time.Second
	// guideGone is how long System Settings may be missing once seen, as
	// it swaps panes, before the guide closes.
	guideGone = 400 * time.Millisecond
	// guideSidebar is System Settings' sidebar width; the guide lines up
	// with the pane beside it.
	guideSidebar = 230
	guideGap     = 8
	guideInset   = 8
)

// guidePanes are the System Settings privacy lists by pane.
var guidePanes = map[runtime.GuidePane]string{
	runtime.GuideMicrophone:      "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone",
	runtime.GuideScreenRecording: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
	runtime.GuideAccessibility:   "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
}

type guideSession struct {
	pane     runtime.GuidePane
	window   *mygo.Window
	returnTo *mygo.Window
	stop     chan struct{}
}

// guideFrame is one observation of the settings window by the follower.
type guideFrame struct {
	settings macos.SettingsWindow
	ready    bool
	ended    bool
}

func guideReady(pane runtime.GuidePane) bool {
	switch pane {
	case runtime.GuideMicrophone:
		return macos.MicrophoneGranted()
	case runtime.GuideScreenRecording:
		return macos.ScreenRecordingGranted()
	case runtime.GuideAccessibility:
		return macos.AccessibilityGranted()
	}
	return false
}

// mountGuide lets the UI open and close the guide. Call it before Run.
func (a *App) mountGuide() {
	a.store.OpenGuide = a.openGuide
	a.store.CloseGuide = func() { a.closeGuide(true) }
	a.store.Watch(func() {
		if a.guide != nil {
			a.guide.window.Invalidate()
		}
	})
}

// openGuide opens System Settings on pane with the guide under it. It
// reports false where no guide can exist: without the menu bar icon the
// card has nothing to hang from, and outside an .app there is nothing to
// drag (System Settings still opens).
func (a *App) openGuide(pane runtime.GuidePane) bool {
	url, ok := guidePanes[pane]
	if !ok {
		return false
	}
	// Never asked yet: the list has no entry for Orb. Ask instead; the
	// system prompt both answers and adds Orb to the list.
	if pane == runtime.GuideMicrophone && macos.MicrophoneStatus() == macos.MicNotDetermined {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_ = a.orb.RequestMicrophone(ctx)
		}()
		return true
	}
	if err := exec.Command("open", url).Start(); err != nil {
		a.opts.Log.Warn("open system settings", "pane", pane, "err", err)
		return false
	}
	app := macos.AppBundle()
	if a.tray == nil || pane.Takes() && app == "" {
		return false
	}
	// The entry to look for: Orb's own .app, or, run outside one, the app
	// it runs from, which macOS asks the consent for.
	listed := app
	if listed == "" {
		listed = macos.ResponsibleApp()
	}
	var drag transfer.Data
	if pane.Takes() {
		var err error
		if drag, err = transfer.FileData(app); err != nil {
			a.opts.Log.Warn("guide drag source", "err", err)
			return false
		}
	}
	if a.guide != nil && a.guide.pane != pane {
		a.closeGuide(false)
	}
	if a.guide != nil {
		return true
	}
	window := mygo.NewFlyout(mygo.FlyoutOptions{Tray: a.tray, Width: guide.Width, Height: guide.Height(pane),
		Shadow: true, Hidden: true, Content: ui.View(func(c *ui.Context) { guide.Render(c, a.store) })})
	g := &guideSession{pane: pane, window: window, returnTo: mygo.FocusedWindow(), stop: make(chan struct{})}
	a.guide = g
	a.store.Guide = runtime.Guide{Pane: pane, App: drag, Host: app == "" && listed != ""}
	if listed != "" {
		a.store.Guide.Name = filepath.Base(listed)
		if png := macos.AppIcon(listed, 64); png != nil {
			if b, err := ui.DecodeBitmap(png); err == nil {
				a.store.Guide.Icon = b
			}
		}
	}
	window.OnClosed(func() { a.endGuide(g) })
	go a.followGuide(g)
	return true
}

// closeGuide closes the guide; back returns the user to the Orb window that
// asked for the consent.
func (a *App) closeGuide(back bool) {
	g := a.guide
	if g == nil {
		return
	}
	g.window.Close()
	a.endGuide(g)
	if back && g.returnTo != nil && !g.returnTo.IsDestroyed() {
		mygo.App.Focus()
		g.returnTo.Focus()
	}
}

func (a *App) endGuide(g *guideSession) {
	if a.guide != g {
		return
	}
	a.guide = nil
	a.store.Guide = runtime.Guide{}
	close(g.stop)
}

// followGuide watches the settings window off the main thread and posts only
// changes.
func (a *App) followGuide(g *guideSession) {
	ticker := time.NewTicker(guideTick)
	defer ticker.Stop()
	started := time.Now()
	var seen, last time.Time
	var previous guideFrame
	for {
		select {
		case <-g.stop:
			return
		case now := <-ticker.C:
			frame := guideFrame{settings: macos.FindSettingsWindow(), ready: guideReady(g.pane)}
			if frame.settings.Running {
				seen, last = now, now
			}
			frame.ended = (seen.IsZero() && now.Sub(started) > guideLaunch) || (!seen.IsZero() && now.Sub(last) > guideGone)
			if frame == previous {
				continue
			}
			previous = frame
			mygo.RunOnMain(func() { a.updateGuide(g, frame) })
		}
	}
}

func (a *App) updateGuide(g *guideSession, frame guideFrame) {
	if a.guide != g {
		return
	}
	switch {
	case frame.ready:
		if g.pane == runtime.GuideMicrophone {
			// Let Orb see the consent now rather than at its next probe.
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = a.orb.RequestMicrophone(ctx)
			}()
		}
		a.closeGuide(true)
		return
	case frame.ended:
		a.closeGuide(false)
		return
	}
	s := frame.settings
	if !s.Visible || !s.Frontmost {
		g.window.Hide()
		return
	}
	bounds := mygo.Rectangle{X: s.X, Y: s.Y, Width: s.Width, Height: s.Height}
	area := mygo.Screen.DisplayMatching(bounds).WorkArea
	g.window.SetBounds(guideBounds(bounds, area, guide.Height(g.pane)))
	if !g.window.IsVisible() {
		a.store.Guide.Shown++
		g.window.ShowInactive()
	}
}

// guideBounds places the guide under the settings window, lined up with the
// pane beside its sidebar, inside the display's work area. Where the window
// reaches the bottom of the display, the guide overlaps its foot.
func guideBounds(settings, area mygo.Rectangle, height int) mygo.Rectangle {
	width := min(max(settings.Width-guideSidebar, guide.Width), area.Width-2*guideInset)
	x := clampInt(settings.X+guideSidebar, area.X+guideInset, area.X+area.Width-guideInset-width)
	y := clampInt(settings.Y+settings.Height+guideGap, area.Y+guideInset, area.Y+area.Height-guideInset-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }
