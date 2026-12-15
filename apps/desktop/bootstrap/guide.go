package bootstrap

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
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
	runtime.GuideScreenRecording: "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_ScreenCapture",
	runtime.GuideAccessibility:   "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_Accessibility",
}

type guideSession struct {
	pane     runtime.GuidePane
	next     runtime.GuidePane
	demo     *mygo.Window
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
	a.store.ReadAccess = readComputerAccess
	a.store.CloseGuide = func() { a.closeGuide(true) }
	a.store.Watch(func() {
		if a.guide != nil {
			a.guide.invalidate()
		}
	})
}

func readComputerAccess() runtime.ComputerAccess {
	if macos.AppBundle() == "" {
		return runtime.ComputerAccess{Unbundled: true}
	}
	return runtime.ComputerAccess{
		Accessibility:   macos.AccessibilityGranted(),
		ScreenRecording: macos.ScreenRecordingGranted(),
	}
}

func (g *guideSession) invalidate() {
	g.window.Invalidate()
	if g.demo != nil {
		g.demo.Invalidate()
	}
}

// A permission check is passive. Only a click can start a sequence, and
// only the OS can advance it. The microphone has its own first-run prompt.
func (a *App) openGuide(pane runtime.GuidePane) bool {
	if pane == runtime.GuideMicrophone && macos.MicrophoneStatus() == macos.MicNotDetermined {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_ = a.orb.RequestMicrophone(ctx)
		}()
		return true
	}
	steps := []runtime.GuidePane{pane}
	if pane == runtime.GuideComputer {
		access := readComputerAccess()
		if access.Unbundled {
			return false
		}
		steps = access.Missing()
		if len(steps) == 0 {
			return true
		}
	}
	return a.startGuide(steps, 1, mygo.FocusedWindow())
}

func (a *App) startGuide(steps []runtime.GuidePane, step int, back *mygo.Window) bool {
	pane := steps[0]
	url, ok := guidePanes[pane]
	if !ok {
		return false
	}
	app := macos.AppBundle()
	listed := app
	var drag transfer.Data
	if pane.Takes() {
		if app == "" || a.tray == nil {
			return false
		}
		var err error
		if drag, err = transfer.FileData(app); err != nil {
			a.opts.Log.Warn("guide drag source", "err", err)
			return false
		}
	} else if listed == "" {
		listed = macos.ResponsibleApp()
	}
	cmd := exec.Command("open", url)
	if err := cmd.Start(); err != nil {
		a.opts.Log.Warn("open system settings", "pane", pane, "err", err)
		return false
	}
	a.closeGuide(false)
	if a.tray == nil {
		go func() { _ = cmd.Wait() }()
		return true
	}
	window := mygo.NewFlyout(mygo.FlyoutOptions{Tray: a.tray, Width: guide.Width, Height: guide.Height(pane),
		Shadow: true, Hidden: true, Content: ui.View(func(c *ui.Context) { guide.Render(c, a.store) })})
	g := &guideSession{pane: pane, window: window, returnTo: back, stop: make(chan struct{})}
	if len(steps) > 1 {
		g.next = steps[1]
	}
	a.guide = g
	a.store.GuideFailed = false
	state := runtime.Guide{Pane: pane, App: drag, Host: app == "" && listed != "", Step: step, Total: step + len(steps) - 1}
	if listed != "" {
		state.Name = filepath.Base(listed)
		if pane.Takes() {
			state.Name = strings.TrimSuffix(state.Name, ".app")
		}
		if png := macos.AppIcon(listed, 64); png != nil {
			if b, err := ui.DecodeBitmap(png); err == nil {
				state.Icon = b
			}
		}
	}
	if pane.Takes() {
		// Keep all pointer events, including the actual drop, with macOS.
		g.demo = mygo.NewFlyout(mygo.FlyoutOptions{Tray: a.tray, Hidden: true, Width: guide.Width, Height: guide.ZoneHeight,
			Content: ui.View(func(c *ui.Context) { guide.Demonstrate(c, a.store) })})
		g.demo.SetIgnoreMouseEvents(true)
		state.Drag = func(active, dropped bool) {
			if a.guide != g {
				return
			}
			a.store.Guide.Dragging = active
			g.invalidate()
			if dropped {
				time.AfterFunc(5*time.Second, func() {
					mygo.RunOnMain(func() {
						if a.guide == g {
							a.store.Guide.Fallback = true
							g.invalidate()
						}
					})
				})
			}
		}
	}
	a.store.Guide = state
	window.OnClosed(func() { a.endGuide(g) })
	go func() {
		if err := cmd.Wait(); err != nil {
			a.opts.Log.Warn("open system settings", "pane", pane, "err", err)
			mygo.RunOnMain(func() {
				if a.guide == g {
					a.store.GuideFailed = true
					a.closeGuide(true)
				}
			})
			return
		}
		a.followGuide(g)
	}()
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
	if g.demo != nil {
		g.demo.Close()
	}
	if a.main != nil {
		a.main.Invalidate()
	}
}

// followGuide watches the settings window off the main thread and posts only
// changes.
func (a *App) followGuide(g *guideSession) {
	ticker := time.NewTicker(guideTick)
	defer ticker.Stop()
	started := time.Now()
	var last, checked time.Time
	var ready bool
	var previous guideFrame
	for {
		select {
		case <-g.stop:
			return
		case now := <-ticker.C:
			// As in Arion, keep permission probes slower than window tracking.
			if now.Sub(checked) >= 300*time.Millisecond {
				ready, checked = guideReady(g.pane), now
			}
			frame := guideFrame{settings: macos.FindSettingsWindow(), ready: ready}
			if frame.settings.Visible {
				last = now
			}
			frame.ended = guideExpired(started, last, now)
			if frame == previous {
				continue
			}
			previous = frame
			mygo.RunOnMain(func() { a.updateGuide(g, frame) })
		}
	}
}

// System Settings can keep running without any open window.
func guideExpired(started, last, now time.Time) bool {
	if last.IsZero() {
		return now.Sub(started) > guideLaunch
	}
	return now.Sub(last) > guideGone
}

func (a *App) updateGuide(g *guideSession, frame guideFrame) {
	if a.guide != g {
		return
	}
	switch {
	case frame.ready:
		if g.next != "" && !guideReady(g.next) {
			if !a.startGuide([]runtime.GuidePane{g.next}, 2, g.returnTo) {
				a.store.GuideFailed = true
				a.closeGuide(true)
			}
			return
		}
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
		a.store.GuideFailed = a.store.Guide.Shown == 0
		a.closeGuide(false)
		return
	}
	s := frame.settings
	if !s.Visible || !s.Frontmost {
		g.window.Hide()
		if g.demo != nil {
			g.demo.Hide()
		}
		return
	}
	bounds := mygo.Rectangle{X: s.X, Y: s.Y, Width: s.Width, Height: s.Height}
	area := mygo.Screen.DisplayMatching(bounds).WorkArea
	card := guideBounds(bounds, area, guide.Height(g.pane))
	if g.demo != nil {
		card = dragCardBounds(bounds, area)
	}
	g.window.SetBounds(card)
	if !g.window.IsVisible() {
		a.store.Guide.Shown++
		g.window.ShowInactive()
		if a.main != nil {
			a.main.Invalidate()
		}
	}
	if g.demo != nil {
		zone := demonstrationBounds(bounds, card, area)
		if zone.Height < guide.ZoneHeight || zone.Width < guide.Width {
			g.demo.Hide()
			return
		}
		g.demo.SetBounds(zone)
		if !g.demo.IsVisible() {
			g.demo.ShowInactive()
		}
	}
}

// As in Grok Bot's PermissionDragDemonstrationLayout, target the upper
// list area, never an individual switch. The list is an estimate because
// we may have neither Accessibility nor Screen Recording permission.
func dragCardBounds(settings, area mygo.Rectangle) mygo.Rectangle {
	width := min(guide.Width, area.Width-32)
	height := guide.Height(runtime.GuideAccessibility)
	center := settings.X + settings.Width - 20 - min(230, max(0, settings.Width-40)/2)
	x := clampInt(center-width/2, area.X+16, area.X+area.Width-16-width)
	y := clampInt(settings.Y+settings.Height+16, area.Y+16, area.Y+area.Height-16-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func demonstrationBounds(settings, card, area mygo.Rectangle) mygo.Rectangle {
	top := max(settings.Y+89, area.Y)
	w := min(460, settings.Width-40, area.Width)
	x := clampInt(card.X+(card.Width-w)/2, area.X, area.X+area.Width-w)
	return mygo.Rectangle{X: x, Y: top, Width: w, Height: card.Y - top}
}

// Keep the existing Arion-derived microphone guide aligned with the pane.
func guideBounds(settings, area mygo.Rectangle, height int) mygo.Rectangle {
	width := min(max(settings.Width-guideSidebar, guide.Width), area.Width-2*guideInset)
	x := clampInt(settings.X+guideSidebar, area.X+guideInset, area.X+area.Width-guideInset-width)
	y := clampInt(settings.Y+settings.Height+guideGap, area.Y+guideInset, area.Y+area.Height-guideInset-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }
