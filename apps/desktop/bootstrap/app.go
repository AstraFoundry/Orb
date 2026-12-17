// Package bootstrap connects the desktop host to the daemon and wires the
// windows, menu bar and shortcuts to its facade.
package bootstrap

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"math"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/infrastructure/voiceguard"
	uiapp "orb.local/desktop/ui/app"
	"orb.local/desktop/ui/pages/hud"
	"orb.local/desktop/ui/pages/onboarding"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
	"orb.local/desktop/ui/widgets/voicepill"
)

// Options select how Orb starts.
type Options struct {
	// Preview runs the interface on the scripted preview Orb.
	Preview bool
	// Fresh starts the preview as on first run.
	Fresh bool
	// Path is the first page of the main window.
	Path string
	Log  *slog.Logger
	// SkipOnboarding and Listen set up unattended end-to-end runs.
	SkipOnboarding bool
	Listen         bool
}

// App is the running application.
type App struct {
	computer    computerControl
	opts        Options
	orb         application.Orb
	guard       *voiceguard.Guard
	store       *runtime.Store
	main        *mygo.Window
	mainWatched bool
	onb         *mygo.Window
	onbWatched  bool
	tray        *mygo.Tray
	// guide is the System Settings guide while one is open.
	guide   *guideSession
	hud     *mygo.Window
	hudLive bool
	hudHold bool
	hudGen  int
	ui      *uiapp.App
	stop    func()
	// stopSurfaces ends the watch on goals and posts.
	stopSurfaces func()
	// frames are the main window's plugin web views.
	frames pluginFrames
}

// New connects the facade and builds the UI state. Windows open in Run.
func New(opts Options) (*App, error) {
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	a := &App{opts: opts}
	var surfaces runtime.SurfaceProvider
	if opts.Preview {
		p := preview.New(systemLanguage(), opts.Fresh)
		a.orb, surfaces = p, p.Surfaces()
	} else {
		c, err := connectDaemon(opts.Log, notifier{app: a})
		if err != nil {
			return nil, err
		}
		a.orb, a.stop = c, c.Disconnect
		surfaces = newLiveSurfaces(c.SurfaceEndpoint, opts.Log)
	}
	a.store = runtime.New(a.orb)
	if a.guard != nil {
		a.store.Guard = a.guard
		a.guard.OnChange(func() { a.store.Apply(func() {}) })
	}
	a.store.Surfaces = surfaces
	a.ui = uiapp.New(a.store, opts.Path)
	a.ui.Front = a.orbInFront
	return a, nil
}

// Run shows the windows and runs the app loop until quit.
func (a *App) Run() error {
	typography.Register()
	a.mountFeed()
	a.mountGuide()
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		a.startSurfaces()
		a.startAccounts()
		if err := mygo.GlobalShortcut.Register("Alt+Space", a.toggleListening); err != nil {
			a.store.ShortcutUnavailable = true
			a.opts.Log.Warn("global shortcut unavailable", "err", err)
		}
		a.openWhenReady()
		a.closeWindowDuringTest()
		a.menuBar()
		a.floatingPill()
		a.mountComputer()
		if say := os.Getenv("ORB_DEMO_SAY"); say != "" {
			delay := 3 * time.Second
			if v := os.Getenv("ORB_DEMO_SAY_DELAY"); v != "" {
				if parsed, err := time.ParseDuration(v); err == nil && parsed > 0 {
					delay = parsed
				}
			}
			time.AfterFunc(delay, func() { a.orb.Say(say) })
		}
	})
	mygo.App.OnActivate(func(bool) {
		a.openCurrentWindow()
	})
	err := mygo.App.Run()
	a.computer.session.Stop()
	if a.stopSurfaces != nil {
		a.stopSurfaces()
	}
	if a.stop != nil {
		a.stop()
		a.guard.Close()
	}
	return err
}

func (a *App) openWhenReady() {
	opened, onboardingRequested := false, false
	open := func() {
		if opened || (!a.opts.Preview && a.store.State.Daemon.State != application.Ready) {
			return
		}
		if a.opts.SkipOnboarding && !a.store.State.Onboarded {
			if !onboardingRequested {
				onboardingRequested = true
				a.orb.CompleteOnboarding()
				a.store.Refresh()
			}
			if !a.store.State.Onboarded {
				return
			}
		}
		opened = true
		a.openCurrentWindow()
		if a.opts.Listen {
			a.orb.Listen(true)
		}
	}
	a.store.Watch(open)
	a.store.Refresh()
	open()
}

func (a *App) openCurrentWindow() {
	if a.store.State.Onboarded {
		a.showMain()
	} else if a.onb != nil {
		a.onb.Show()
		a.onb.Focus()
	} else if a.opts.Preview || a.store.State.Daemon.State == application.Ready {
		a.showOnboarding()
	}
}

func (a *App) showMain() {
	if a.main != nil {
		a.main.Show()
		a.main.Focus()
		return
	}
	a.main = mygo.NewWindow(mygo.WindowOptions{
		Title:         "Orb",
		Width:         1240,
		Height:        800,
		MinWidth:      960,
		MinHeight:     620,
		StateKey:      "main",
		TitleBarStyle: mygo.TitleBarHidden,
		Content:       ui.View(a.ui.View),
	})
	main := a.main
	a.mountSurfaceView(main)
	main.OnClosed(func() {
		a.main = nil
		a.store.SurfaceView = nil
		a.store.ReaderView = nil
		a.dropFrames()
	})
	main.OnFocus(a.updatePill)
	main.OnBlur(a.updatePill)
	// Register once and invalidate the current main window after reopening.
	if !a.mainWatched {
		a.mainWatched = true
		a.store.Watch(func() {
			if a.main != nil {
				a.main.Invalidate()
			}
		})
	}
}

func (a *App) showOnboarding() {
	page := onboarding.New(a.store, func() {
		a.showMain()
		if a.onb != nil {
			a.onb.Close()
		}
	})
	a.onb = mygo.NewWindow(mygo.WindowOptions{
		Title:             "Orb",
		Width:             onboarding.Width,
		Height:            onboarding.Height,
		TitleBarStyle:     mygo.TitleBarHidden,
		DisableResize:     true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		Content:           ui.View(page.View),
	})
	a.onb.OnClosed(func() { a.onb = nil })
	a.onb.OnFocus(a.updatePill)
	a.onb.OnBlur(a.updatePill)
	if !a.onbWatched {
		a.onbWatched = true
		a.store.Watch(func() {
			if a.onb != nil {
				a.onb.Invalidate()
			}
		})
	}
}

// The voice capsule and computer controls share one nonactivating panel.
// Preserve its bottom center as the reply or local review grows upward.
func pillBounds(r mygo.Rectangle, area mygo.Rectangle, width, height int) mygo.Rectangle {
	x, y := r.X+r.Width/2-width/2, r.Y+r.Height-height
	x = max(area.X, min(x, area.X+area.Width-width))
	y = max(area.Y, min(y, area.Y+area.Height-height))
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func (a *App) sizePill(width, height int) {
	r := a.hud.Bounds()
	a.hud.SetBounds(pillBounds(r, mygo.Screen.DisplayMatching(r).WorkArea, width, height))
}

func (a *App) floatingPill() {
	page := &hud.Page{Store: a.store, Open: func() { a.showMain() }}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	a.hud = mygo.NewWindow(mygo.WindowOptions{
		Title:         "Orb",
		Width:         hud.Width,
		Height:        hud.Height,
		X:             area.X + (area.Width-hud.Width)/2,
		Y:             area.Y + area.Height - hud.Height - 18,
		Frameless:     true,
		Transparent:   true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		Panel:         true,
		DisableShadow: true,
		DisableResize: true,
		Hidden:        true,
		Content: ui.View(func(c *ui.Context) {
			if a.store.ComputerActive {
				a.computer.panel.View(c)
				return
			}
			page.View(c)
		}),
	})
	a.store.Watch(a.updatePill)
	mygo.App.OnDidBecomeActive(a.updatePill)
	mygo.App.OnDidResignActive(a.updatePill)
}

// orbInFront reports whether the user is in Orb with a window on screen.
// The goals page is a web view, so keyboard focus is not the signal.
func (a *App) orbInFront() bool {
	return voicepill.InFront(mygo.App.IsActive(), a.windowOnScreen(a.main), a.windowOnScreen(a.onb))
}

func (a *App) windowOnScreen(w *mygo.Window) bool {
	return w != nil && w.IsVisible() && !w.IsMinimized()
}

func (a *App) updatePill() {
	if a.hud == nil {
		return
	}
	a.hud.Invalidate()
	live := voicepill.Active(a.store.State.Voice.Phase)
	if a.store.ComputerActive {
		// Controls stay available with a quiet microphone, even over Settings.
		a.hudLive, a.hudHold = false, false
		a.hudGen++
		if !a.hud.IsVisible() {
			a.hud.ShowInactive()
		}
		return
	}
	switch voicepill.Floating(live, a.orbInFront(), a.hudLive, a.hudHold) {
	case voicepill.FloatShow:
		a.hudLive = true
		a.hudHold = false
		a.hudGen++
		if !a.hud.IsVisible() {
			a.hud.ShowInactive()
		}
	case voicepill.FloatHold:
		if !a.hudHold {
			a.hudHold = true
			gen := a.hudGen
			time.AfterFunc(voicepill.HUDLinger, func() {
				mygo.RunOnMain(func() {
					if a.hudGen != gen {
						return
					}
					a.hudLive = false
					a.hudHold = false
					a.hudGen++
					a.updatePill()
				})
			})
		}
		if !a.hud.IsVisible() {
			a.hud.ShowInactive()
		}
	default:
		a.hudLive = false
		a.hudHold = false
		a.hudGen++
		if a.hud.IsVisible() {
			a.hud.Hide()
		}
	}
}

func (a *App) toggleListening() {
	phase := a.store.State.Voice.Phase
	a.store.ToggleVoice(phase == domain.VoiceOff || phase == "")
}

// menuBar adds Orb's item to the menu bar: a ring that fills while Orb
// listens, and a menu to open the window, switch listening and quit.
func (a *App) menuBar() {
	cat := a.store.Copy()
	listening := func() bool {
		p := a.store.State.Voice.Phase
		return p != domain.VoiceOff && p != ""
	}
	accelerator := "Alt+Space"
	if a.store.ShortcutUnavailable {
		accelerator = ""
	}
	menu := func() *mygo.Menu {
		label := cat.Text(copy.MenuListen)
		if listening() {
			label = cat.Text(copy.MenuMute)
		}
		return mygo.NewMenu([]*mygo.MenuItem{
			{Label: cat.Text(copy.MenuOpen), Click: func(*mygo.MenuItem, *mygo.Window) {
				a.openCurrentWindow()
			}},
			{Label: label, Accelerator: accelerator, Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleListening() }},
			{Type: mygo.MenuItemSeparator},
			{Label: cat.Text(copy.MenuQuit), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		})
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "orb", Icon: trayIcon(listening()), IconIsTemplate: true, ToolTip: "Orb", Menu: menu()})
	if err != nil {
		a.opts.Log.Warn("menu bar item unavailable", "err", err)
		return
	}
	a.tray = tray
	was := listening()
	a.store.Watch(func() {
		cat = a.store.Copy()
		if now := listening(); now != was {
			was = now
			_ = tray.SetIcon(trayIcon(now), true)
		}
		tray.SetMenu(menu())
	})
}

// trayIcon draws Orb's menu bar mark at 32×32 pixels: a ring, filled while
// listening, as a template image the menu bar tints.
func trayIcon(filled bool) []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := float64(size) / 2
	outer, inner := 11.5, 9.0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			d := math.Hypot(float64(x)+0.5-c, float64(y)+0.5-c)
			var a float64
			if filled {
				a = clamp(outer + 0.5 - d)
			} else {
				a = math.Min(clamp(outer+0.5-d), clamp(d-inner+0.5))
			}
			img.Set(x, y, color.NRGBA{A: uint8(a * 255)})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func clamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func systemLanguage() application.Language {
	for _, k := range []string{"ORB_LANG", "LC_ALL", "LANG"} {
		if v := os.Getenv(k); len(v) >= 2 && v[:2] == "zh" {
			return application.SimplifiedChinese
		}
	}
	return application.English
}
