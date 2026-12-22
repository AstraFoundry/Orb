package bootstrap

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"orb.local/core/application"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/macos"
	"orb.local/desktop/ui/pages/control"
	"orb.local/desktop/ui/pages/hud"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

type computerControl struct {
	preference    string
	automatic     atomic.Bool
	frames        atomic.Uint64
	session       computer.Session
	canvas        computer.DisplayBoard
	canvasEnabled atomic.Bool
	panel         control.Panel
	height        int
	width         int
	pace          atomic.Int64
	scroll        atomic.Bool
	stepID        atomic.Uint64
	timer         *time.Timer
	mode          string
	review        uint64
	browsing      browserGrant
}

// Like ChatGPT's app policy, check every command but reuse the person's
// decision. Orb grants a single browser for one daemon-issued user turn on
// this Mac. The main thread owns the grant alongside the review callbacks.
type browserGrant struct {
	scope, bundle string
	until         time.Time
}

func canBrowse(r computer.Review) bool {
	return r.Browse && r.Scope != "" && protocol.BrowserApp(r.Bundle)
}

func (g *browserGrant) allow(r computer.Review, now time.Time) {
	if canBrowse(r) {
		*g = browserGrant{r.Scope, r.Bundle, now.Add(3 * time.Minute)}
	}
}

func (g *browserGrant) covers(r computer.Review, now time.Time) bool {
	if r.Scope != g.scope || r.Bundle != g.bundle || !now.Before(g.until) {
		*g = browserGrant{}
		return false
	}
	return canBrowse(r)
}

func (a *App) mountComputer() {
	if a.opts.Preview {
		return
	}
	// Arion passes the native MyGo handle to its macOS overlay adapter.
	// Identify our single pill explicitly so no other panel changes level.
	macos.RegisterDisplayPill(a.hud.NativeHandle())
	cc := &a.computer
	cc.canvas.Current = func(ctx context.Context) (computer.Display, error) {
		if !cc.canvasEnabled.Load() {
			return computer.Display{}, context.Canceled
		}
		return macos.CanvasDisplay(ctx)
	}
	cc.canvas.Paint = macos.PaintDisplay
	cc.canvas.Locator = computer.DisplayLocator{
		Surfaces: macos.DisplaySurfaces,
		Capture: func(ctx context.Context) ([]byte, error) {
			if !cc.canvasEnabled.Load() || !macos.ScreenRecordingGranted() {
				return nil, context.Canceled
			}
			return captureScreen(ctx, protocol.Action{})
		},
	}
	cc.canvas.Revision = macos.DisplayInkRevision
	updateCanvas := func() {
		state := a.store.State
		visual := state.Settings.Visual
		enabled := state.Onboarded && state.Daemon.State == application.Ready && (visual == "live" || visual == "on-demand")
		if cc.canvasEnabled.Swap(enabled) && !enabled {
			macos.ClearDisplayInk()
		}
	}
	updateCanvas()
	a.store.Watch(updateCanvas)
	a.mountControlPolicy()
	a.store.ToggleComputer = a.toggleComputer
	a.store.SetShareFrames = func(on bool) {
		if on && !a.store.ComputerActive && a.store.ComputerEnabled && a.store.State.Settings.Visual == "live" {
			a.startComputer(true)
		}
		if !a.store.ComputerActive || cc.mode != "live" || on == a.store.ShareFrames {
			return
		}
		cc.frames.Add(1)
		if !on {
			cc.session.ForgetPicture()
			macos.InvalidateInk()
		}
		a.store.ShareFrames = on
		a.store.Apply(func() {})
	}
	a.store.ComputerSpeed = 1
	cc.pace.Store(int64(160 * time.Millisecond))
	cc.session.Sharing = cc.frames.Load
	cc.session.BackgroundRead = macos.BackgroundControls
	cc.session.LiveCapture = macos.WindowJPEG
	cc.session.Paint = macos.Paint
	cc.session.OverlayRevision = macos.OverlayRevision
	cc.session.InputGeneration = macos.InputGeneration
	cc.session.Activity = macos.InputActivity
	cc.session.ForegroundApp = macos.ForegroundApp
	cc.session.Front = macos.FrontMatches
	cc.session.ResolveApp = macos.ResolveApp
	cc.session.OpenApp = macos.OpenApp
	cc.session.Visible = macos.VisibleTarget
	cc.session.Activate = macos.ActivateTarget
	cc.session.Pace = func() time.Duration { return time.Duration(cc.pace.Load()) }
	a.store.SetControlOptions = func(speed int, scroll bool) {
		if speed < 0 || speed > 2 {
			return
		}
		cc.pace.Store(int64([3]time.Duration{550 * time.Millisecond, 160 * time.Millisecond, 0}[speed]))
		cc.scroll.Store(scroll)
		a.store.ComputerSpeed = speed
		a.store.AutoScroll = scroll
		a.store.Apply(func() {})
	}
	cc.session.Driver = computer.AUV{PressButton: macos.PressButton, SelectText: macos.SelectText, Annotate: macos.Annotate, Observe: macos.FrontControls, Takeover: func() bool {
		return macos.EscapeStop() || cc.session.InputChanged()
	}}
	cc.session.Capture = computer.GuardedCapture(cc.session.Driver, func(ctx context.Context, w computer.Window) bool {
		return !macos.EscapeStop() && !cc.session.InputChanged() && macos.FrontMatches(ctx, w)
	})
	cc.session.Review = a.reviewComputer
	a.store.ComposeInstruction = func(active bool) {
		if cc.session.SetComposing(active) && active {
			cc.browsing = browserGrant{}
			cc.stepID.Add(1)
			cc.panel.Status = ""
			cc.panel.Compact = false
			cc.review++
			cc.panel.Decide, cc.panel.AllowNavigation = nil, nil
			cc.panel.Detail = ""
			a.orb.Interrupt()
			a.hud.Invalidate()
		}
	}
	cc.panel = control.Panel{Store: a.store, Compose: a.store.ComposeInstruction, Interrupt: func() { a.orb.Interrupt(); cc.panel.Status = ""; a.hud.Invalidate() },
		Resize: func(width, height int) {
			if cc.height == height && cc.width == width {
				return
			}
			cc.height, cc.width = height, width
			// Measure during layout, then change the native frame outside it.
			a.store.Dispatch(func() {
				if a.store.ComputerActive && cc.height == height && cc.width == width {
					a.sizePill(width, height)
				}
			})
		}, Submit: func(v string) { a.hud.Blur(); a.orb.Say(v) }}
	if err := mygo.GlobalShortcut.Register("Alt+Shift+Space", a.toggleComputer); err != nil {
		a.store.Notice(runtime.Notice{Text: a.store.Copy().Text(copy.ControlUnavailable), Type: "error"})
	}
	a.store.Watch(func() {
		if !a.store.ComputerActive {
			return
		}
		if a.store.State.Daemon.State != application.Ready || cc.mode != a.store.State.Settings.Visual {
			a.endComputer()
			return
		}
	})
}

func (a *App) toggleComputer() {
	if a.store.ComputerActive {
		a.endComputer()
		a.orb.Interrupt()
		return
	}
	if !a.store.ComputerEnabled {
		a.store.SetComputerPolicy(true, false)
	}
	a.startComputer(true)
}
func (a *App) startComputer(interactive bool) {
	cc := &a.computer
	if !a.store.ComputerEnabled || !a.store.State.Onboarded || a.store.State.Daemon.State != application.Ready {
		return
	}
	fail := func(k copy.Key) {
		if !interactive {
			return
		}
		a.showMain()
		if k == copy.ControlOff || k == copy.ComputerBundle {
			a.ui.Navigate("/settings/computer_use")
			a.invalidateMain()
		}
		a.store.Notice(runtime.Notice{Text: a.store.Copy().Text(k), Type: "error"})
	}
	access := readComputerAccess()
	if access.Unbundled {
		fail(copy.ComputerBundle)
		return
	}
	if !access.ScreenRecording || !access.Accessibility {
		if !interactive {
			return
		}
		a.showMain()
		a.ui.Navigate("/settings/computer_use")
		a.invalidateMain()
		return
	}
	cc.mode = a.store.State.Settings.Visual
	if cc.mode != "on-demand" && cc.mode != "live" {
		fail(copy.ControlOff)
		return
	}
	if computer.Find() == "" {
		fail(copy.ControlInstall)
		return
	}
	cc.height, cc.width = control.Height, control.Width
	a.sizePill(cc.width, cc.height)
	cc.panel.Compact = false
	cc.panel.Started = time.Now()
	cc.browsing = browserGrant{}
	cc.panel.Status = ""
	macos.WatchInput(true)
	cc.session.Start(cc.mode == "live")
	a.store.ComputerSession++
	a.store.ComputerActive = true
	a.store.Apply(func() {})
	a.pollComputer()
}

func (a *App) pollComputer() {
	cc := &a.computer
	if !a.store.ComputerActive {
		return
	}
	if macos.VoiceShortcut() {
		a.toggleListening()
	}
	escape := macos.EscapeStop()
	if escape || !cc.session.Active() || !macos.AccessibilityGranted() || !macos.ScreenRecordingGranted() {
		a.endComputer()
		if escape {
			a.orb.Interrupt()
		}
		return
	}
	cc.timer = time.AfterFunc(80*time.Millisecond, func() { mygo.RunOnMain(a.pollComputer) })
}

func (a *App) endComputer() {
	macos.ClearDisplayInk()
	a.pauseComputer()
}

// Revoking control does not revoke the user's committed desktop artwork.
func (a *App) pauseComputer() {
	cc := &a.computer
	if cc.frames.Load()%2 == 1 {
		cc.frames.Add(1)
	}
	a.store.ShareFrames = false
	cc.session.Stop()
	cc.browsing = browserGrant{}
	if !a.store.ComputerActive {
		return
	}
	a.store.ComputerActive = false
	cc.stepID.Add(1)
	if cc.timer != nil {
		cc.timer.Stop()
	}
	macos.InvalidateInk()
	macos.WatchInput(false)
	cc.review++
	cc.panel.Decide = nil
	cc.panel.AllowNavigation = nil
	cc.panel.Detail, cc.panel.Draft, cc.panel.App = "", "", ""
	a.hud.Blur()
	a.sizePill(hud.Width, hud.Height)
	a.store.Apply(func() {})
}

func (a *App) reviewComputer(ctx context.Context, r computer.Review) bool {
	cc := &a.computer
	answer := make(chan bool, 1)
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || !a.store.ComputerActive || cc.session.Composing() {
			answer <- false
			return
		}
		if cc.browsing.covers(r, time.Now()) || r.Navigation && cc.automatic.Load() || (r.Op == "scroll_up" || r.Op == "scroll_down") && cc.scroll.Load() {
			// Only an explicit local decision can renew the input generation.
			answer <- true
			return
		}
		cc.review++
		id := cc.review

		cc.panel.App, cc.panel.Op, cc.panel.Detail = r.App, r.Op, r.Detail
		decide := func(allow, browse bool) {
			if ctx.Err() != nil || cc.review != id || cc.panel.Decide == nil {
				return
			}
			cc.panel.Decide = nil
			cc.panel.AllowNavigation = nil
			cc.panel.Status = copy.ControlWorking
			cc.panel.Detail = ""
			a.hud.Blur()
			if allow {
				if browse {
					cc.browsing.allow(r, time.Now())
				}
				cc.session.ApproveInput()
			} else {
				cc.browsing = browserGrant{}
			}
			a.hud.Invalidate()
			answer <- allow
		}
		cc.panel.Decide = func(allow bool) { decide(allow, false) }
		cc.panel.AllowNavigation = nil
		if canBrowse(r) {
			cc.panel.AllowNavigation = func() { decide(true, true) }
		}
		a.hud.Invalidate()
		context.AfterFunc(ctx, func() {
			mygo.RunOnMain(func() {
				if cc.review == id && cc.panel.Decide != nil {
					// A new utterance withdrew this request. Leave keyboard
					// focus and the new turn's status untouched.
					cc.panel.Decide = nil
					cc.panel.AllowNavigation = nil
					cc.browsing = browserGrant{}
					cc.panel.Detail = ""
					a.hud.Invalidate()
				}
			})
		})
	})
	select {
	case <-ctx.Done():
		return false
	case ok := <-answer:
		return ok
	}
}

func (a *App) computerStep(ctx context.Context, p protocol.ComputerStep) computer.Result {
	cc := &a.computer
	// Freehand drawings cannot open a control session or sample the desktop.
	switch p.Op {
	case protocol.PauseComputer:
		// Serialize revocation with the control toggle and idle timer.
		done := make(chan computer.Result, 1)
		mygo.RunOnMain(func() {
			if ctx.Err() != nil {
				return
			}
			result := cc.session.Step(ctx, p)
			if result.Status == "paused" {
				a.pauseComputer()
			}
			done <- result
		})
		select {
		case result := <-done:
			return result
		case <-ctx.Done():
			return computer.Result{Status: "interrupted"}
		}
	case protocol.DisplayBegin, protocol.DisplayInk, protocol.DisplayClear, protocol.DisplayCircle, protocol.DisplayWindow, protocol.DisplayRegion:
		if !cc.canvasEnabled.Load() {
			return computer.Result{Status: "display_disabled"}
		}
		ctx, cancel := cc.session.WithControl(ctx)
		defer cancel()
		return cc.canvas.Step(ctx, p)
	case "stop":
		mygo.RunOnMain(macos.ClearDisplayInk)
	}
	// Automatic reads require explicit frame sharing, including during
	// text turns. Never clear a mark, extend the lease or flash the panel.
	if p.Op != "stop" && cc.session.Composing() {
		return computer.Result{Status: "interrupted"}
	}
	if p.Op == "ink" {
		return cc.session.Step(ctx, p)
	}
	if p.Op == "prime" {
		lease := cc.frames.Load()
		if lease%2 == 0 {
			return computer.Result{Status: "inactive"}
		}
		result := cc.session.Step(ctx, p)
		if lease != cc.frames.Load() || !cc.session.Active() {
			return computer.Result{Status: "inactive"}
		}
		return result
	}
	// A bound follow-up must never restart control after the user stopped.
	if (p.Op == "open_app" || p.Op == "observe" && p.ExpectedApp == "") && !cc.session.Active() && !a.ensureControl(ctx) {
		return computer.Result{Status: "off: computer control is unavailable"}
	}
	id := cc.stepID.Add(1)
	update := func(key copy.Key) {
		mygo.RunOnMain(func() {
			if a.store.ComputerActive && a.hud != nil && cc.stepID.Load() == id {
				cc.panel.Status = key
				a.hud.Invalidate()
			}
		})
	}
	update(copy.ControlWorking)
	if p.Op != "observe" && !computer.Annotation(p.Op) {
		mygo.RunOnMain(macos.EraseMarks)
	}
	r := cc.session.Step(ctx, p)
	switch {
	case ctx.Err() != nil || r.Status == "interrupted" || r.Status == "app_frontmost" || r.Status == "app_not_found" || r.Status == "app_unverified" || r.Status == "observed" || r.Status == "cleared":
		update("")
	case strings.HasPrefix(r.Status, "stale_context:"):
		update(copy.ControlWorking)
	case strings.HasPrefix(r.Status, "saved:"):
		update(copy.ControlSaved)
	case r.Status == "edit_verified":
		update(copy.ControlEdited)
	case r.Status == "highlighted":
		update(copy.ControlPoint)
	case strings.HasPrefix(r.Status, "input_delivered"):
		update(copy.ControlCheck)
	case strings.HasPrefix(r.Status, "declined"):
		update(copy.ControlDenied)
	default:
		update(copy.ControlFailed)
	}
	return r
}
