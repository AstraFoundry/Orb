package bootstrap

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/macos"
	"orb.local/desktop/ui/pages/control"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

type computerControl struct {
	frames  atomic.Uint64
	session computer.Session
	panel   control.Panel
	height  int
	width   int
	pace    atomic.Int64
	scroll  atomic.Bool
	window  *mygo.Window
	stepID  atomic.Uint64
	timer   *time.Timer
	mode    string
	review  uint64
}

func (a *App) mountComputer() {
	if a.opts.Preview {
		return
	}
	cc := &a.computer
	a.store.ToggleComputer = a.toggleComputer
	a.store.SetShareFrames = func(on bool) {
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
	cc.session.LiveCapture = macos.WindowJPEG
	cc.session.Paint = macos.Paint
	cc.session.OverlayRevision = macos.OverlayRevision
	cc.session.InputGeneration = macos.InputGeneration
	cc.session.Front = macos.FrontMatches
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
	cc.session.Driver = computer.AUV{SelectText: macos.SelectText, Annotate: macos.Annotate, Observe: macos.FrontControls, Takeover: func() bool {
		return macos.EscapeStop() || cc.session.InputChanged()
	}}
	cc.session.Capture = computer.GuardedCapture(cc.session.Driver, func(ctx context.Context, w computer.Window) bool {
		return !macos.EscapeStop() && !cc.session.InputChanged() && macos.FrontMatches(ctx, w)
	})
	cc.session.Review = a.reviewComputer
	cc.panel = control.Panel{Store: a.store, Interrupt: func() { a.orb.Interrupt(); cc.panel.Status = ""; cc.window.Invalidate() },
		Resize: func(width, height int) {
			if cc.height == height && cc.width == width {
				return
			}
			cc.height, cc.width = height, width
			a.store.Dispatch(func() {
				if cc.window != nil && cc.height == height && cc.width == width {
					x, y := cc.window.Position()
					area := mygo.Screen.PrimaryDisplay().WorkArea
					if x >= area.X && x < area.X+area.Width {
						x = min(x, area.X+area.Width-width)
						cc.window.SetPosition(x, y)
					}
					cc.window.SetContentSize(width, height)
				}
			})
		}, Voice: a.toggleListening, Listening: func() bool {
			phase := a.store.State.Voice.Phase
			return phase != "" && phase != domain.VoiceOff
		}, Submit: func(v string) { cc.window.Blur(); a.orb.Say(v) }}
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
		cc.window.Invalidate()
	})
}

func (a *App) toggleComputer() {
	cc := &a.computer
	if a.store.ComputerActive {
		a.endComputer()
		a.orb.Interrupt()
		return
	}
	if !a.store.State.Onboarded || a.store.State.Daemon.State != application.Ready {
		return
	}
	fail := func(k copy.Key) {
		a.showMain()
		a.store.Notice(runtime.Notice{Text: a.store.Copy().Text(k), Type: "error"})
	}
	access := readComputerAccess()
	if access.Unbundled {
		fail(copy.ComputerBundle)
		return
	}
	if !access.ScreenRecording || !access.Accessibility {
		if !a.openGuide(runtime.GuideComputer) {
			fail(copy.ComputerFailed)
		}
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
	if cc.window == nil {
		area := mygo.Screen.PrimaryDisplay().WorkArea
		cc.height, cc.width = control.Height, control.Width
		cc.window = mygo.NewWindow(mygo.WindowOptions{Title: a.store.Copy().Text(copy.ComputerTitle),
			Width: control.Width, Height: control.Height, X: area.X + (area.Width-control.Width)/2, Y: area.Y + 12,
			Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true, Panel: true, DisableResize: true, Hidden: true, Content: ui.View(cc.panel.View)})
		cc.window.OnClosed(func() { cc.window = nil; a.endComputer() })
	}
	cc.panel.Compact = false
	cc.panel.Started = time.Now()
	cc.panel.Status = ""
	macos.WatchInput(true)
	cc.session.Start(cc.mode == "live")
	a.store.ComputerActive = true
	cc.window.ShowInactive()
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
	cc := &a.computer
	if cc.frames.Load()%2 == 1 {
		cc.frames.Add(1)
	}
	a.store.ShareFrames = false
	cc.session.Stop()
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
	cc.panel.Detail, cc.panel.Draft, cc.panel.App = "", "", ""
	if cc.window != nil {
		cc.window.Hide()
	}
	a.store.Apply(func() {})
}

func (a *App) reviewComputer(ctx context.Context, r computer.Review) bool {
	cc := &a.computer
	if (r.Op == "scroll_up" || r.Op == "scroll_down") && cc.scroll.Load() {
		// The session checks the original observation after this callback.
		// Only an explicit local decision can renew that generation.
		return ctx.Err() == nil
	}
	answer := make(chan bool, 1)
	mygo.RunOnMain(func() {
		if ctx.Err() != nil || !a.store.ComputerActive {
			return
		}
		cc.review++
		id := cc.review

		cc.panel.App, cc.panel.Op, cc.panel.Detail = r.App, r.Op, r.Detail
		cc.panel.Decide = func(allow bool) {
			if ctx.Err() != nil || cc.review != id || cc.panel.Decide == nil {
				return
			}
			cc.panel.Decide = nil
			cc.panel.Status = copy.ControlWorking
			cc.panel.Detail = ""
			cc.window.Blur()
			if allow {
				cc.session.ApproveInput()
			}
			cc.window.Invalidate()
			answer <- allow
		}
		cc.window.Invalidate()
		context.AfterFunc(ctx, func() {
			mygo.RunOnMain(func() {
				if cc.review == id && cc.panel.Decide != nil {
					// A new utterance withdrew this request. Leave keyboard
					// focus and the new turn's status untouched.
					cc.panel.Decide = nil
					cc.panel.Detail = ""
					cc.window.Invalidate()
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
	// Automatic reads require explicit frame sharing, including during
	// text turns. Never clear a mark, extend the lease or flash the panel.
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
	id := cc.stepID.Add(1)
	update := func(key copy.Key) {
		mygo.RunOnMain(func() {
			if a.store.ComputerActive && cc.window != nil && cc.stepID.Load() == id {
				cc.panel.Status = key
				cc.window.Invalidate()
			}
		})
	}
	update(copy.ControlWorking)
	if p.Op != "observe" && !computer.Annotation(p.Op) {
		mygo.RunOnMain(macos.EraseMarks)
	}
	r := cc.session.Step(ctx, p)
	switch {
	case ctx.Err() != nil || r.Status == "interrupted" || r.Status == "observed" || r.Status == "cleared":
		update("")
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
