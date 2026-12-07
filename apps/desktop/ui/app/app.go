// Package app is the root of Orb's main window: the sidebar beside the page
// the router shows.
package app

import (
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/features/newtask"
	"orb.local/desktop/ui/pages/feed"
	"orb.local/desktop/ui/pages/home"
	"orb.local/desktop/ui/pages/memory"
	"orb.local/desktop/ui/pages/session"
	"orb.local/desktop/ui/pages/settings"
	"orb.local/desktop/ui/pages/skills"
	"orb.local/desktop/ui/pages/triggers"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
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
	sessions map[domain.SessionID]*session.State
	skills   skills.State
	settings settings.State
	newTask  newtask.State
}

// New makes the main window's state, showing path first.
func New(store *runtime.Store, path string) *App {
	if path == "" {
		path = "/"
	}
	r := ui.NewRouter(path)
	r.Animation = &theme.Page
	return &App{Store: store, Router: r, sessions: map[domain.SessionID]*session.State{}}
}

// Navigate shows a page. A post or goal of the feed is focused even when
// its page already shows, since the feed may have moved on since.
func (a *App) Navigate(path string) {
	if rest, ok := strings.CutPrefix(path, "/feed/"); ok {
		a.Store.FocusSurface(feedFocus(rest))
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

// OpenSession shows a session's page.
func (a *App) OpenSession(id domain.SessionID) { a.Navigate("/session/" + string(id)) }

// View builds the window.
func (a *App) View(c *ui.Context) {
	t := theme.Apply(c)
	store := a.Store
	cat := store.Copy()
	store.ReportSurfaceTheme(t.Dark, langTag(cat), t.CSS)
	root := ui.Row(c).Lang(langTag(cat)).Fill().AlignItems(ui.Stretch).Background(t.Canvas).TextColor(t.Text)
	a.shortcuts(root)
	root.Children(func() {
		sidebar.Render(c, t, store, &a.sidebar, sidebar.Props{
			Path:     a.Router.Path(),
			Navigate: a.Navigate,
			NewTask:  func(id domain.AgentID) { a.newTask.Show(store, id) },
		})
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		ui.Column(c).Grow(1).FillHeight().Children(func() {
			a.Router.View(c, func(r *ui.Route) {
				switch {
				case r.Match("/"):
					r.Title(cat.Text(copy.AppName))
					home.Render(c, t, store, &a.home, home.Props{OpenSession: a.OpenSession, Navigate: a.Navigate})
				case r.Match("/feed/{rest...}"):
					r.Title(cat.Text(copy.FeedTitle))
					focus := feedFocus(r.Param("rest"))
					if focus.ID != "" && focus != store.SurfaceFocus() {
						store.FocusSurface(focus)
					}
					feed.Render(c, t, store, &a.feed, feed.Props{OpenSession: a.OpenSession, Navigate: a.Navigate, Focus: focus})
					// As a layout the feed stays, with its web view, while
					// the path names another post: it has no pages inside.
					r.View(c, func(*ui.Route) {}).Grow(0).Height(0)
				case r.Match("/session/{id}"):
					id := domain.SessionID(r.Param("id"))
					st := a.sessions[id]
					if st == nil {
						st = &session.State{}
						a.sessions[id] = st
					}
					r.Title(sessionTitle(store, id))
					session.Render(c, t, store, id, st)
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
					home.Render(c, t, store, &a.home, home.Props{OpenSession: a.OpenSession, Navigate: a.Navigate})
				}
			})
		})
	})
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
			voicepill.Render(c, store, 560, func() { a.Navigate("/") })
		})
	}
	newtask.Render(c, t, store, &a.newTask, a.OpenSession)
	sunbeam.Toasts(c, cat.Text(copy.Close))
}

// shortcuts: ⌘N starts a task; ⌘1 Home, ⌘2 Feed, ⌘3 Skills, ⌘4 Triggers,
// ⌘5 Memory and ⌘6 Settings; ⌘, opens settings too; Escape stops Orb
// speaking.
func (a *App) shortcuts(root ui.Element) {
	store := a.Store
	if root.Shortcut(ui.Cmd, ui.KeyN) {
		for _, ag := range store.State.Agents {
			if ag.Availability == domain.AgentReady && ag.Enabled {
				a.newTask.Show(store, ag.ID)
				break
			}
		}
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

func sessionTitle(store *runtime.Store, id domain.SessionID) string {
	for _, s := range store.State.Sessions {
		if s.ID == id {
			return s.Title
		}
	}
	return ""
}

func langTag(cat copy.Catalog) string {
	if strings.HasPrefix(string(cat.Lang), "zh") {
		return "zh-Hans"
	}
	return "en"
}
