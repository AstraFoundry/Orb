// Package app is the root of Orb's main window: the sidebar beside the page
// the router shows.
package app

import (
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/pages/feed"
	"orb.local/desktop/ui/pages/home"
	"orb.local/desktop/ui/pages/memory"
	"orb.local/desktop/ui/pages/settings"
	"orb.local/desktop/ui/pages/skills"
	"orb.local/desktop/ui/pages/triggers"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/orb"
	"orb.local/desktop/ui/widgets/sidebar"
	"orb.local/desktop/ui/widgets/voicepill"
)

// App is the main window's state.
type App struct {
	Store    *runtime.Store
	Router   *ui.Router
	sidebar  sidebar.State
	home     home.State
	feed     feed.State
	skills   skills.State
	settings settings.State
}

// New makes the main window's state, showing path first.
func New(store *runtime.Store, path string) *App {
	if path == "" {
		path = "/"
	}
	r := ui.NewRouter(path)
	r.Animation = &theme.Page
	return &App{Store: store, Router: r}
}

// Navigate shows a page. A post or goal of the feed is focused even when
// its page already shows, since the feed may have moved on since; opening a
// goal marks what its branches turned up as seen.
func (a *App) Navigate(path string) {
	// Sessions are Orb's bookkeeping, not pages: a link to one shows the
	// goal its branch serves.
	if id, ok := strings.CutPrefix(path, "/session/"); ok {
		path = "/"
		if g, _, found := a.Store.GoalOfSession(domain.SessionID(id)); found {
			path = "/feed/goal/" + string(g.ID)
		}
	}
	if rest, ok := strings.CutPrefix(path, "/feed/"); ok {
		focus := feedFocus(rest)
		a.Store.FocusSurface(focus)
		if focus.Kind == surface.Goal {
			if g, ok := a.Store.Goal(domain.GoalID(focus.ID)); ok {
				for _, s := range g.Sessions {
					if s.Unread > 0 {
						a.Store.Orb.MarkRead(s.ID)
					}
				}
			}
		}
	}
	if a.Router.Path() == path {
		return
	}
	a.Router.Push(path)
}

// SelectGoal shows a goal in the feed.
func (a *App) SelectGoal(id domain.GoalID) { a.Navigate("/feed/goal/" + string(id)) }

// feedFocus reads the post or goal a feed path names: "{post}" or
// "goal/{goal}".
func feedFocus(rest string) runtime.SurfaceTarget {
	rest = strings.Trim(rest, "/")
	if id, ok := strings.CutPrefix(rest, "goal/"); ok {
		return runtime.SurfaceTarget{Kind: surface.Goal, ID: id}
	}
	if rest == "" {
		return runtime.SurfaceTarget{}
	}
	return runtime.PostTarget(rest)
}

// View builds the window.
func (a *App) View(c *ui.Context) {
	t := theme.Apply(c)
	store := a.Store
	cat := store.Copy()
	store.ReportSurfaceTheme(t.Dark, langTag(cat), t.CSS)
	root := ui.Row(c).Lang(langTag(cat)).Fill().AlignItems(ui.Stretch).Background(t.Canvas).TextColor(t.Text)
	frame := root.LayoutBounds()
	a.shortcuts(root)
	root.Children(func() {
		sidebar.Render(c, t, store, &a.sidebar, sidebar.Props{
			Path:     a.Router.Path(),
			Navigate: a.Navigate,
		})
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		ui.Column(c).Grow(1).FillHeight().Children(func() {
			a.Router.View(c, func(r *ui.Route) {
				switch {
				case r.Match("/"):
					r.Title(cat.Text(copy.AppName))
					home.Render(c, t, store, &a.home, home.Props{Navigate: a.Navigate})
				case r.Match("/feed/{rest...}"):
					r.Title(cat.Text(copy.FeedTitle))
					focus := feedFocus(r.Param("rest"))
					if focus.ID != "" && focus != store.SurfaceFocus() {
						store.FocusSurface(focus)
					}
					feed.Render(c, t, store, &a.feed, feed.Props{Navigate: a.Navigate, Focus: focus})
					// As a layout the feed stays, with its web view, while
					// the path names another post: it has no pages inside.
					r.View(c, func(*ui.Route) {}).Grow(0).Height(0)
				case r.Match("/skills"):
					r.Title(cat.Text(copy.SkillsTitle))
					skills.Render(c, t, store, &a.skills)
				case r.Match("/triggers"):
					r.Title(cat.Text(copy.TriggersTitle))
					triggers.Render(c, t, store)
				case r.Match("/memory"):
					r.Title(cat.Text(copy.MemoryTitle))
					memory.Render(c, t, store)
				case r.Match("/settings"):
					r.Title(cat.Text(copy.SettingsTitle))
					settings.Render(c, t, store, &a.settings)
				default:
					home.Render(c, t, store, &a.home, home.Props{Navigate: a.Navigate})
				}
			})
		})
	})
	a.orb(c, t, frame)
	// When the host loses the runtime, say so quietly at the top; it reconnects on its own.
	if d := store.State.Daemon; d.State == application.NotReady || d.State == application.Unavailable {
		ui.Row(c.Key("daemon")).Absolute().Top(10).Left(theme.SidebarWidth).Right(0).Justify(ui.Center).
			Transition(kit.Enter).Children(func() {
			ui.Row(c).Height(30).PaddingX(14).Gap(8).Radius(15).AlignItems(ui.Center).Background(t.Card).Border(1, t.Border).Children(func() {
				kit.Dot(c, t.Warning, 6)
				ui.Text(c, cat.Text(copy.DaemonDown)).FontSize(theme.Body).TextColor(t.Text)
			})
		})
	}
	// Away from the stage, the conversation rides along in the capsule.
	if path := a.Router.Path(); path != "/" && voicepill.Active(store.State.Voice.Phase) {
		ui.Column(c.Key("voice")).Absolute().Left(theme.SidebarWidth).Right(0).Bottom(84).AlignItems(ui.Center).
			Transition(ui.ElementTransition{Animation: &theme.Appear, Exit: &ui.Motion{Opacity: 0, Y: 8}}).Children(func() {
			voicepill.Render(c, store, 560, false, func() { a.Navigate("/") })
		})
	}
	sunbeam.Toasts(c, cat.Text(copy.Close))
}

// dockFlight is how the Orb flies between the stage and its dock: quick,
// with a slight overshoot as it lands.
var dockFlight = ui.Animation{Spring: ui.SpringOptions{Duration: 460 * time.Millisecond, Bounce: 0.18}}

// orb draws the window's one Orb. On Home it sits large on the stage, over
// the slot the page keeps for it; on every other page it rests small at the
// top right. Leaving Home or coming back, it flies between the two, shrinking
// or growing as it goes, and its moons shrink away before it docks. Being
// one figure, it keeps its motion, wake ripple and levels in flight, and a
// click anywhere along the way starts or stops the conversation.
func (a *App) orb(c *ui.Context, t theme.Tokens, frame ui.Rect) {
	if frame.W == 0 {
		return // laid out once first, so the stage and the dock are known
	}
	store := a.Store
	path := a.Router.Path()
	onHome := path == "/" || path == ""
	top := max(c.TitleBar().Height, theme.TitleBar)

	slot := a.home.Slot
	if slot.W == 0 {
		// Home not laid out yet: the stage's place, centered over its column.
		w, h := float32(home.OrbSize)*1.9, float32(home.OrbSize)*1.32
		column := frame.W - theme.SidebarWidth - 1 - theme.FeedWidth - 1
		slot = ui.Rect{X: frame.X + theme.SidebarWidth + 1 + (column-w)/2, Y: frame.Y + top, W: w, H: h}
	}
	stageX, stageY := slot.X+slot.W/2, slot.Y+slot.H*0.46
	dockX, dockY := frame.X+frame.W-14-theme.DockOrb/2, frame.Y+top/2

	box := ui.Box(c.Key("orb")).Absolute().ZIndex(10)
	p := box.AnimateTo("dock", pick(onHome, float32(0), 1), dockFlight)
	size := max(theme.DockOrb*0.8, lerp(home.OrbSize, theme.DockOrb, p))
	cx, cy := lerp(stageX, dockX, p), lerp(stageY, dockY, p)
	w, h := size*1.9, size*1.32
	box.Left(cx - frame.X - w/2).Top(cy - frame.Y - h*0.46)

	props := home.OrbProps(store, &a.home, home.Props{Navigate: a.Navigate})
	props.Size = size
	props.HideMoons = min(1, max(0, p*2.5))
	if !onHome {
		props.Hover = nil
		if p > 0.99 {
			props.Moons = nil
		}
	}
	box.Children(func() { orb.Figure(c, t, props) })
}

func lerp(from, to, p float32) float32 { return from + (to-from)*p }

func pick[T any](cond bool, x, y T) T {
	if cond {
		return x
	}
	return y
}

// shortcuts: ⌘N asks Orb for something new on Home; ⌘1 Home, ⌘2 Feed,
// ⌘3 Skills, ⌘4 Triggers, ⌘5 Memory and ⌘6 Settings; ⌘, opens settings
// too; Escape stops Orb speaking.
func (a *App) shortcuts(root ui.Element) {
	store := a.Store
	if root.Shortcut(ui.Cmd, ui.KeyN) {
		a.Navigate("/")
		a.home.Composer.Focus()
	}
	for i, p := range []string{"/", "/feed", "/skills", "/triggers", "/memory", "/settings"} {
		if root.Shortcut(ui.Cmd, ui.Key1+ui.Key(i)) {
			a.Navigate(p)
		}
	}
	if root.Shortcut(ui.Cmd, ui.KeyComma) {
		a.Navigate("/settings")
	}
	if store.State.Voice.Phase == domain.VoiceSpeaking && root.Shortcut(0, ui.KeyEscape) {
		store.Orb.Interrupt()
	}
}

func langTag(cat copy.Catalog) string {
	if strings.HasPrefix(string(cat.Lang), "zh") {
		return "zh-Hans"
	}
	return "en"
}
