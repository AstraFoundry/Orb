// Package app is the root of Orb's main window: the sidebar beside the page
// the router shows.
package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/goal"
	featuresnav "orb.local/desktop/ui/features/settingsnav"
	"orb.local/desktop/ui/pages/feed"
	"orb.local/desktop/ui/pages/goals"
	"orb.local/desktop/ui/pages/home"
	"orb.local/desktop/ui/pages/models"
	"orb.local/desktop/ui/pages/plugins"
	"orb.local/desktop/ui/pages/settings"
	"orb.local/desktop/ui/pages/triggers"
	"orb.local/desktop/ui/pages/xpage"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/orb"
	"orb.local/desktop/ui/widgets/settingsnav"
	"orb.local/desktop/ui/widgets/sidebar"
	"orb.local/desktop/ui/widgets/voicepill"
)

// App is the main window's state.
type App struct {
	Store  *runtime.Store
	Router *ui.Router
	home   home.State
	// hints is whether shortcut hints showed last frame.
	arrived     time.Time
	hints       bool
	feed        feed.State
	goals       goals.State
	legacy      goals.State
	models      models.State
	plugins     plugins.State
	xpage       xpage.State
	settings    settings.State
	settingsNav settingsnav.Controller
	prevPath    string
	access      accessCache
	// Front reports whether Orb is the app the user is in, with a window on
	// screen. Nil means it is, so a headless window still shows its capsule.
	Front func() bool
}

type accessCache struct {
	val        runtime.ComputerAccess
	pane       runtime.GuidePane
	loaded     bool
	active     bool
	inSettings bool
}

// New makes the main window's state, showing path first.
func New(store *runtime.Store, path string) *App {
	if path == "" {
		path = "/"
	}
	a := &App{Store: store, arrived: time.Now(), prevPath: "/"}
	norm, raw := normalizeSettingsPath(path)
	if raw != "" {
		a.settings.Reveal(raw)
		path = norm
	}
	r := ui.NewRouter(path)
	r.Animation = &theme.Page
	a.Router = r
	a.settings.SetNavigate(a.Navigate)
	store.OnEditFeed = a.EditFeed
	return a
}

// normalizeSettingsPath maps /settings and /settings/<raw> to the canonical
// section route and returns the raw section/alias to pass to settings.Reveal.
func normalizeSettingsPath(path string) (normalized, reveal string) {
	if path == "/settings" || path == "/settings/" {
		return "/settings/general", "general"
	}
	raw, ok := strings.CutPrefix(path, "/settings/")
	if !ok {
		return path, ""
	}
	raw = strings.Trim(raw, "/")
	sec, _ := featuresnav.ResolveSection(raw)
	if s, found := featuresnav.FindSection(sec); found {
		return s.Route, raw
	}
	return "/settings/" + sec, raw
}

func (a *App) exitSettings() {
	target := a.prevPath
	if target == "" || featuresnav.IsSettingsRoute(target) {
		target = "/"
	}
	a.Navigate(target)
}

// EditFeed opens the ordinary Home composer without starting a turn.
func (a *App) EditFeed(suggestion string) {
	a.Navigate("/")
	a.home.EditFeed(a.Store.Copy(), suggestion)
}

// Navigate shows a page. A post of the Feed or a goal of the Goals is
// focused even when its page already shows, since the shell may have moved
// on since; opening a goal marks what its branches turned up as seen.
func (a *App) Navigate(path string) {
	currentPath := a.Router.Path()
	if norm, raw := normalizeSettingsPath(path); raw != "" {
		a.settings.Reveal(raw)
		path = norm
	}
	// Sessions are Orb's bookkeeping, not pages: a link to one shows the
	// goal its branch serves.
	var card domain.GoalTaskID
	if id, ok := strings.CutPrefix(path, "/session/"); ok {
		path = "/"
		if g, branch, found := a.Store.GoalOfSession(domain.SessionID(id)); found {
			card = branch.ID
			path = goal.Path(g)
		}
	}
	if !featuresnav.IsSettingsRoute(currentPath) && featuresnav.IsSettingsRoute(path) {
		a.prevPath = currentPath
	}
	if focus, ok := surfaceFocus(path); ok {
		a.Store.FocusSurface(focus)
		if card != "" && a.Store.OnCardFocus != nil {
			a.Store.OnCardFocus(domain.GoalID(focus.ID), card)
		}
		if focus.Kind == surface.Post && focus.ID != "" && !strings.HasPrefix(focus.ID, "story-") {
			a.Store.RefreshActions()
		}
		if focus.Kind == surface.Goal && focus.ID != "" {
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
	a.arrived = time.Now()
	a.Router.Push(path)
}

// SelectGoal shows a goal among the goals.
func (a *App) SelectGoal(id domain.GoalID) { a.Navigate(goal.PathOf(id)) }

// surfaceFocus reads the stream a path shows and the post or goal it names:
// "/feed" or "/feed/{post}", "/goals" or "/goals/{goal}". The ID is empty
// when the path names the stream alone.
func surfaceFocus(path string) (runtime.SurfaceTarget, bool) {
	for _, s := range []struct {
		prefix string
		kind   surface.Kind
	}{{"/feed", surface.Post}, {"/goals", surface.Goal}} {
		rest, ok := strings.CutPrefix(path, s.prefix)
		if !ok || rest != "" && rest[0] != '/' {
			continue
		}
		return runtime.SurfaceTarget{Kind: s.kind, ID: strings.Trim(rest, "/")}, true
	}
	return runtime.SurfaceTarget{}, false
}

// View builds the window.
func (a *App) View(c *ui.Context) {
	t := theme.Apply(c)
	store := a.Store
	cat := store.Copy()
	store.ReportSurfaceTheme(t.Dark, langTag(cat), t.CSS)
	root := ui.Row(c).Lang(langTag(cat)).Fill().AlignItems(ui.Stretch).Background(t.Canvas).TextColor(t.Text)
	frame := root.LayoutBounds()
	a.shortcuts(c, root)
	hints := kit.Hints(c, store.ShellCmd)
	if hints != a.hints {
		a.hints = hints
		if store.OnHints != nil {
			store.OnHints(hints)
		}
	}
	root.Children(func() {
		path := a.Router.Path()
		if featuresnav.IsSettingsRoute(path) {
			settingsnav.Render(c, t, store, settingsnav.Props{
				Path:              path,
				Controller:        &a.settingsNav,
				BadgePlugins:      len(store.State.Skills) + len(store.State.Connectors),
				AttentionComputer: a.computerAttention(c, store),
				AttentionStatus:   statusAttention(store.State.Health),
				AttentionVoice:    voiceAttention(store),
				OnBack:            a.exitSettings,
				OnSelect: func(sectionID, anchorID string) {
					sec, ok := featuresnav.FindSection(sectionID)
					if !ok {
						return
					}
					a.Navigate(sec.Route)
					if anchorID != "" && sec.Route != "/models" && sec.Route != "/plugins" {
						a.settings.Reveal(anchorID)
					}
				},
			})
		} else {
			a.access.inSettings = false
			sidebar.Render(c, t, store, sidebar.Props{
				Path:     path,
				Navigate: a.Navigate,
				Hints:    hints,
			})
		}
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		ui.Column(c).Grow(1).FillHeight().Children(func() {
			a.Router.View(c, func(r *ui.Route) {
				switch {
				case r.Match("/"):
					r.Title(cat.Text(copy.AppName))
					home.Render(c, t, store, &a.home, home.Props{Navigate: a.Navigate, Hints: hints})
				case r.Match("/feed/{rest...}"):
					r.Title(cat.Text(copy.FeedTitle))
					focus, _ := surfaceFocus(r.Path())
					if focus != store.SurfaceFocus() {
						store.FocusSurface(focus)
					}
					if focus.ID != "" && !strings.HasPrefix(focus.ID, "story-") {
						goals.Render(c, t, store, &a.legacy, goals.Props{Section: goals.Posts, Navigate: a.Navigate, Focus: focus})
					} else {
						feed.Render(c, t, store, &a.feed, a.Navigate, focus, frame.W-theme.SidebarWidth)
					}
					r.View(c, func(*ui.Route) {}).Grow(0).Height(0)
				case r.Match("/goals/{rest...}"):
					r.Title(cat.Text(copy.NavGoals))
					focus, _ := surfaceFocus(r.Path())
					if focus != store.SurfaceFocus() {
						store.FocusSurface(focus)
					}
					goals.Render(c, t, store, &a.goals, goals.Props{Section: goals.Goals, Navigate: a.Navigate, Focus: focus})
					r.View(c, func(*ui.Route) {}).Grow(0).Height(0)
				case r.Match("/models"):
					r.Title(cat.Text(copy.NavModels))
					models.Render(c, t, store, &a.models)
				case r.Match("/plugins/{rest...}"):
					r.Title(cat.Text(copy.NavPlugins))
					plugins.Render(c, t, store, &a.plugins, plugins.Props{Path: r.Path(), Navigate: a.Navigate})
				case r.Match("/x/{rest...}"):
					if v, ok := a.pluginPage(r.Path()); ok {
						r.Title(v.Title)
					}
					xpage.Render(c, t, store, &a.xpage, xpage.Props{Path: r.Path(), Navigate: a.Navigate})
				case r.Match("/triggers"):
					r.Title(cat.Text(copy.TriggersTitle))
					triggers.Render(c, t, store)
				case r.Match("/settings"), r.Match("/settings/{rest...}"):
					r.Title(cat.Text(copy.SettingsTitle))
					settings.Render(c, t, store, &a.settings)
				default:
					home.Render(c, t, store, &a.home, home.Props{Navigate: a.Navigate, Hints: hints})
				}
			})
		})
	})
	path := a.Router.Path()
	reading := (path == "/feed" || path == "/feed/" || strings.HasPrefix(path, "/feed/story-")) && (a.Front == nil || a.Front())
	if store.Reading != reading {
		store.ReadEpoch++
		store.Reading = reading
		if store.OnReading != nil {
			store.OnReading(reading)
		}
	}
	a.declarePage()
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
	// Away from the stage, and only while this window is the one in front.
	// The screen pill carries the same line when another app is in front.
	inFront := true
	if a.Front != nil {
		inFront = a.Front()
	}
	if !store.ComputerActive && voicepill.WindowCaption(a.Router.Path(), store.State.Voice.Phase, inFront) {
		ui.Column(c.Key("voice")).Absolute().Left(theme.SidebarWidth).Right(0).Bottom(84).AlignItems(ui.Center).
			Transition(ui.ElementTransition{Animation: &theme.Fade, Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0}}).Children(func() {
			voicepill.Render(c, store, 560, false, func() { a.Navigate("/") })
		})
	}
	if inFront && a.Router.Path() != "/" && a.Router.Path() != "" && !voicepill.Active(store.State.Voice.Phase) {
		line := home.ReceiptLine(cat, store.State, false)
		var preview string
		if turns := store.State.Conversation; line == "" && len(turns) > 0 {
			last := turns[len(turns)-1]
			if last.Speaker == domain.SpeakerOrb && last.Done && !last.Interrupted && time.Since(last.At) < 30*time.Second {
				line = cat.Text(copy.TaskOpenReply)
				preview = inlineAnswer(turns, a.arrived)
				c.After(30*time.Second - time.Since(last.At))
			}
		}
		if line != "" {
			ui.Column(c.Key("task-link")).Absolute().Left(theme.SidebarWidth).Right(0).Bottom(84).AlignItems(ui.Center).Children(func() {
				ui.ButtonBase(c).MinHeight(36).MaxWidth(560).Radius(18).Padding(9, 16).Gap(8).AlignItems(ui.Center).Background(t.Text).Label(line).Cursor(ui.CursorPointer).OnClick(func() { a.Navigate("/") }).Children(func() {
					if preview != "" {
						ui.Text(c, preview).MaxWidth(490).FontSize(theme.Heading).TextColor(t.Canvas).LineHeight(1.4)
						ui.Icon(c, icons.ArrowUpRight).Size(16, 16).TextColor(t.Canvas)
					} else {
						ui.Text(c, line).FontSize(theme.Body).TextColor(t.Canvas).SingleLine()
					}
				})
			})
		}
	}
	a.notices(c, cat)
	kit.Toasts(c, cat.Text(copy.Close))
}

// Only repeat a short spoken answer to a question begun on this page.
// Earlier conversations and background task reports keep a neutral link.
func inlineAnswer(turns []domain.Turn, arrived time.Time) string {
	if len(turns) < 2 {
		return ""
	}
	q, a := turns[len(turns)-2], turns[len(turns)-1]
	if q.Speaker != domain.SpeakerUser || q.Typed || q.At.Before(arrived) || a.Speaker != domain.SpeakerOrb || a.ResultTaskID != "" || a.Interrupted || !a.Done {
		return ""
	}
	text := strings.TrimSpace(a.Text)
	if strings.ContainsAny(text, "\r\n") || utf8.RuneCountInString(text) > 100 {
		return ""
	}
	return text
}

// pluginPage is the plugin page a path shows, while its plugin runs.
func (a *App) pluginPage(path string) (domain.PluginView, bool) {
	id, view, ok := xpage.Of(path)
	if !ok {
		return domain.PluginView{}, false
	}
	return a.Store.View(id, view)
}

// notices turns what happened off screen into toasts: failures of plugin
// actions, and each change Orb made to itself, said once with a way back
// (ADR 031).
func (a *App) notices(c *ui.Context, cat copy.Catalog) {
	store := a.Store
	for _, n := range store.TakeNotices() {
		c.AddToast(ui.Toast{Title: n.Text, Type: n.Type, Action: n.Label, OnAction: n.Action})
	}
	for _, ch := range store.NewChanges() {
		toast := ui.Toast{ID: "change:" + string(ch.ID), Title: ch.Title, Description: ch.Why, Timeout: 8 * time.Second}
		if ch.Undoable && ch.Undone == "" {
			id := ch.ID
			toast.Action = cat.Text(copy.HistoryUndo)
			toast.OnAction = func() {
				go func() {
					if err := store.Orb.UndoChange(id); err != nil {
						store.Fail(err)
					}
				}()
			}
		}
		c.AddToast(toast)
	}
}

// sections are where go_to goes, by name.
var sections = map[string]string{
	"home": "/", "feed": "/feed", "goals": "/goals", "models": "/models",
	"plugins": "/plugins", "triggers": "/triggers",
	"settings": "/settings/general", "general": "/settings/general",
	"appearance": "/settings/appearance", "behavior": "/settings/behavior",
	"suggestions": "/settings/suggestions", "voice": "/settings/voice",
	"voice_protection": "/settings/voice_protection",
	"computer":         "/settings/computer", "computer_use": "/settings/computer_use",
	"permissions": "/settings/permissions",
	"agents":      "/settings/agents", "hands": "/settings/hands",
	"status": "/settings/status", "health": "/settings/health",
}

var sectionNames = slices.Sorted(maps.Keys(sections))

// declarePage tells Orb what the window shows and what it may do there
// (ADR 013): the page's own context and tools, and go_to on every page.
func (a *App) declarePage() {
	store, path := a.Store, a.Router.Path()
	var d runtime.PageDecl
	switch focus, ok := surfaceFocus(path); {
	case ok && focus.Kind == surface.Goal:
		d = goals.Tools(store, &a.goals, goals.Props{Section: goals.Goals, Navigate: a.Navigate, Focus: focus})
	case ok:
		if focus.ID != "" && !strings.HasPrefix(focus.ID, "story-") {
			d = goals.Tools(store, &a.legacy, goals.Props{Section: goals.Posts, Navigate: a.Navigate, Focus: focus})
		} else {
			d = feed.Tools(store, a.Navigate)
		}
	case path == "/models":
		d = models.Tools(store, &a.models)
	case strings.HasPrefix(path, "/plugins"):
		d = plugins.Tools(store, &a.plugins, plugins.Props{Path: path, Navigate: a.Navigate})
	case strings.HasPrefix(path, "/x/"):
		d = xpage.Tools(store, xpage.Props{Path: path, Navigate: a.Navigate})
	case path == "/triggers":
		d = triggers.Tools(store)
	case path == "/settings" || strings.HasPrefix(path, "/settings/"):
		d = settings.Tools(store)
	default:
		d = home.Tools(store)
		d.Actions = append(d.Actions, settings.Tools(store).Actions...)
	}
	d.Actions = append(d.Actions, pluginTools(store, path)...)
	d.Actions = append(d.Actions, runtime.PageAction{
		Tool: domain.PageTool{Name: "go_to", Risk: domain.PageRead,
			Description: "Show Orb and bring the requested page or settings group into view. This grants no permissions.",
			Parameters: runtime.Schema([]string{"section"}, map[string]any{
				"section": runtime.Str("Use computer_use for control, screen viewing or Mac access, agents for connected hands, health for device or service status.", sectionNames...)})},
		Run: func(raw json.RawMessage) (string, error) {
			var args struct{ Section string }
			if err := runtime.Args(raw, &args); err != nil {
				return "", err
			}
			to, ok := sections[args.Section]
			if !ok {
				return "", fmt.Errorf("no section %q", args.Section)
			}
			a.Navigate(to)
			return "Showing " + args.Section + ".", nil
		},
	})
	store.DeclarePage(path, d)
}

// pluginTools are the page tools running plugins offer on path (ADR 031):
// each runs its plugin's action with the arguments Orb gives. Their names
// carry the plugin's ID, so two plugins never clash with each other or with
// the page's own tools.
func pluginTools(store *runtime.Store, path string) []runtime.PageAction {
	var out []runtime.PageAction
	for _, pt := range store.PluginTools(path) {
		pt := pt
		tool := pt.Tool
		tool.Name = string(pt.Plugin) + "__" + tool.Name
		if p, ok := store.Plugin(pt.Plugin); ok {
			tool.Description = "(" + p.Name + ") " + tool.Description
		}
		out = append(out, runtime.PageAction{
			Tool: tool,
			Work: func(raw json.RawMessage) (string, error) {
				return "Done.", store.Orb.RunViewAction(pt.Plugin, "", runtime.MergeArgs(pt.Action, raw))
			},
		})
	}
	return out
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

// order is the sidebar's pages in order, ⌘1 to ⌘7: the four rows, then
// the avatar menu's pages (ADR 025).
var order = []string{"/", "/feed", "/goals", "/triggers", "/models", "/plugins", "/settings"}

// shortcuts: ⌘N asks Orb for something new on Home; ⌘1 Home, ⌘2 Feed,
// ⌘3 Goals, ⌘4 Triggers, then the avatar menu's ⌘5 Models, ⌘6 Plugins and
// ⌘7 Settings; ⌘, opens settings too; Escape stops Orb speaking.
// Holding ⌘ shows each one beside what it presses. The feed's web shell
// forwards the ⌘-keys it receives through Store.Shortcut.
func (a *App) shortcuts(c *ui.Context, root ui.Element) {
	store := a.Store
	store.Shortcut = a.shortcut
	if root.Shortcut(ui.Cmd, ui.KeyN) {
		a.shortcut("n")
	}
	for i := range order {
		if root.Shortcut(ui.Cmd, ui.Key1+ui.Key(i)) {
			a.shortcut(string(rune('1' + i)))
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		a.shortcut(",")
	}
	inSettings := featuresnav.IsSettingsRoute(a.Router.Path())
	if inSettings && c.Shortcut(ui.Cmd, ui.KeyF) {
		a.shortcut("f")
	}
	if _, subPage := plugins.PluginOf(a.Router.Path()); inSettings && c.Shortcut(ui.Cmd, ui.KeyBracketLeft) {
		if subPage {
			a.Navigate("/plugins")
		} else {
			a.exitSettings()
		}
	}
	// A voice proposal can open without any focused descendant.
	if c.Shortcut(0, ui.KeyEscape) {
		if store.State.Voice.Phase == domain.VoiceSpeaking {
			store.Orb.Interrupt()
		} else if a.Router.Path() == "/" {
			if proposal := store.FeedProposal; proposal != nil {
				if !proposal.Saving {
					store.FeedProposal = nil
				}
			} else {
				a.home.CancelFeedEdit()
			}
		} else if inSettings {
			if a.settingsNav.HasQuery() {
				a.settingsNav.ClearSearch()
			} else {
				a.exitSettings()
			}
		}
	}
}

// shortcut runs the window shortcut ⌘key.
func (a *App) shortcut(key string) {
	switch {
	case key == "n":
		a.Navigate("/")
		a.home.Composer.Focus()
	case key == ",":
		if featuresnav.IsSettingsRoute(a.Router.Path()) {
			a.exitSettings()
		} else {
			a.Navigate("/settings/general")
		}
	case key == "f":
		if featuresnav.IsSettingsRoute(a.Router.Path()) {
			a.settingsNav.RequestFocus()
		}
	case len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(order):
		a.Navigate(order[key[0]-'1'])
	}
}

func (a *App) computerAttention(c *ui.Context, store *runtime.Store) bool {
	if store.ReadAccess == nil {
		return false
	}
	active := c.WindowActive()
	if !a.access.loaded || !a.access.inSettings || a.access.pane != store.Guide.Pane || active && !a.access.active {
		a.access.val = store.ReadAccess()
		a.access.pane = store.Guide.Pane
		a.access.loaded = true
	}
	a.access.active = active
	a.access.inSettings = true
	if a.access.val.Unbundled {
		return false
	}
	return !a.access.val.ScreenRecording || !a.access.val.Accessibility
}

func statusAttention(h application.Health) bool {
	for _, dep := range []application.Dependency{h.Microphone, h.Hearing, h.Brain, h.Voice} {
		if dep.State == application.NotReady || dep.State == application.Unavailable {
			return true
		}
	}
	return false
}

func voiceAttention(store *runtime.Store) bool {
	if store.Guard == nil {
		return false
	}
	s := store.Guard.Status()
	if s.Problem != "" {
		return true
	}
	if s.Restricted {
		for _, v := range s.Profiles {
			if v.Trusted {
				return false
			}
		}
		return true
	}
	return false
}

func langTag(cat copy.Catalog) string {
	if strings.HasPrefix(string(cat.Lang), "zh") {
		return "zh-Hans"
	}
	return "en"
}
