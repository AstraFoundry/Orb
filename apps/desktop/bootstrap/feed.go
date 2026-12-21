package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/pages/goals"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/shell"
)

// Events the feed shell listens to.
var (
	themeSync     = mygo.NewEvent[runtime.SurfaceTheme]("theme:sync")
	feedFocus     = mygo.NewEvent[runtime.SurfaceTarget]("feed:focus")
	surfaceUpdate = mygo.NewEvent[struct{}]("surface:update")
	contextSync   = mygo.NewEvent[struct{}]("context:sync")
	feedFilter    = mygo.NewEvent[string]("feed:filter")
	feedSearch    = mygo.NewEvent[string]("feed:search")
	sessionUpdate = mygo.NewEvent[[]domain.SessionID]("session:update")
	keysHints     = mygo.NewEvent[bool]("keys:hints")
)

// Errors the shell tells apart; their text is the code it reads.
var (
	errShellFailed       = errors.New("failed")
	errShellNotDelivered = errors.New("not-delivered")
)

// GoalsBridge is the feed shell's only way into Orb: the page calls it as
// mygo.call("GoalsBridge.<Method>"). Calls run on their own goroutines; they
// read the store on the main thread and reach the surfaces directly.
type GoalsBridge struct{ app *App }

// ShellAsset is where the shell shows an asset.
type ShellAsset struct {
	URL string `json:"url"`
}

// assetSource is a provider that can show assets; the preview has none.
type assetSource interface {
	AssetURL(kind surface.Kind, id, src string) (string, error)
}

func (b *GoalsBridge) onMain(fn func(store *runtime.Store)) {
	mygo.RunOnMain(func() { fn(b.app.store) })
}

func (b *GoalsBridge) provider() (runtime.SurfaceProvider, error) {
	if p := b.app.store.Surfaces; p != nil {
		return p, nil
	}
	return nil, errShellFailed
}

// shellError keeps the cause in the log and gives the shell a code.
func (b *GoalsBridge) shellError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, runtime.ErrNotDelivered) {
		return errShellNotDelivered
	}
	b.app.opts.Log.Warn("feed shell call failed", "op", op, "err", err)
	return errShellFailed
}

// changed reloads the surfaces after a change; the reload tells the shell.
func (b *GoalsBridge) changed() { b.app.store.RefreshSurfaces() }

// Directory serves current work and links from the earlier delivery archive.
func (b *GoalsBridge) Directory() goals.ShellFeed {
	var out goals.ShellFeed
	b.onMain(func(store *runtime.Store) { out = goals.FeedOf(store) })
	return out
}

// Search returns the keys of the rows a query matches (ADR 023).
func (b *GoalsBridge) Search(query string) []string {
	var out []string
	b.onMain(func(store *runtime.Store) { out = goals.Search(store, query) })
	return out
}

// GetContext returns the sessions, agents and marks the shell names.
func (b *GoalsBridge) GetContext() goals.ShellContext {
	var out goals.ShellContext
	b.onMain(func(store *runtime.Store) { out = goals.ContextOf(store) })
	return out
}

// GetFocus returns the section, and the post or goal in it, the window last
// asked the shell to show.
func (b *GoalsBridge) GetFocus() runtime.SurfaceTarget {
	t := b.app.store.SurfaceFocus()
	if t.Kind != surface.Post || t.ID == "" || strings.HasPrefix(t.ID, "story-") {
		if t.Kind != surface.Goal {
			return runtime.SurfaceTarget{Kind: surface.Goal}
		}
	}
	return t
}

// GetThemeLang returns the window's appearance and language.
func (b *GoalsBridge) GetThemeLang() runtime.SurfaceTheme { return b.app.store.SurfaceThemeNow() }

// HoldCmd tells the window ⌘ went down or up in the shell, whose key events
// the window never sees, so the sidebar shows its shortcuts either way.
func (b *GoalsBridge) HoldCmd(held bool) {
	mygo.RunOnMain(func() {
		if b.app.store.ShellCmd != held {
			b.app.store.ShellCmd = held
			b.app.invalidateMain()
		}
	})
}

// Shortcut runs the window shortcut ⌘key the shell received ("1"…"7", "n"
// or ","), so they work wherever the focus is.
func (b *GoalsBridge) Shortcut(key string) {
	mygo.RunOnMain(func() {
		if run := b.app.store.Shortcut; run != nil {
			// The shell may leave the window with the shortcut and never see
			// ⌘ go up; the window's own key events take over from here.
			b.app.store.ShellCmd = false
			run(key)
			b.app.invalidateMain()
		}
	})
}

// GetSession returns a branch's agent session for its read-only page: its
// state from the snapshot and its timeline from the daemon.
func (b *GoalsBridge) GetSession(id string) (goals.ShellSession, error) {
	var out goals.ShellSession
	var ok bool
	b.onMain(func(store *runtime.Store) { out, ok = goals.SessionInfo(store, domain.SessionID(id)) })
	if !ok {
		return goals.ShellSession{}, errShellFailed
	}
	return out.WithTimeline(b.app.store.Orb.Timeline(domain.SessionID(id))), nil
}

// GetDetail returns a post or goal with its document, comments and answers.
func (b *GoalsBridge) GetDetail(kind surface.Kind, id string) (runtime.SurfaceDetail, error) {
	p, err := b.provider()
	if err != nil {
		return runtime.SurfaceDetail{}, err
	}
	if kind == surface.Post && strings.HasPrefix(id, "story-") {
		return runtime.SurfaceDetail{}, errShellFailed
	}
	d, err := p.GetDetail(kind, id)
	return d, b.shellError("detail", err)
}

// PostComment adds the user's words without assigning execution authority.
func (b *GoalsBridge) PostComment(kind surface.Kind, id, text, parentID, blockID, quote string) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	err = p.PostComment(kind, id, strings.TrimSpace(text), parentID, blockID, quote)
	b.changed()
	return b.shellError("comment", err)
}

// PostAnswer answers an ask.
func (b *GoalsBridge) PostAnswer(kind surface.Kind, id, askID, value string) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	err = p.PostAnswer(kind, id, askID, value)
	b.changed()
	return b.shellError("answer", err)
}

// AskReview asks Orb to have the post or goal reviewed against its
// evidence; Orb picks the reviewer.
func (b *GoalsBridge) AskReview(kind surface.Kind, id, parentID, text string) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	err = p.AskReview(kind, id, parentID, strings.TrimSpace(text))
	b.changed()
	return b.shellError("review", err)
}

// SetDeleted soft-deletes a post or goal, or restores it when deleted is false.
func (b *GoalsBridge) SetDeleted(kind surface.Kind, id string, deleted bool) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	err = p.SetDeleted(kind, id, deleted)
	b.changed()
	return b.shellError("delete", err)
}

// SetArchived archives a post or goal, or unarchives it when archived is false.
func (b *GoalsBridge) SetArchived(kind surface.Kind, id string, archived bool) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	err = p.SetArchived(kind, id, archived)
	b.changed()
	return b.shellError("archive", err)
}

// SetDelivery pins or mutes a post.
func (b *GoalsBridge) SetDelivery(id string, pinned, muted bool) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	err = p.SetDelivery(id, pinned, muted)
	b.changed()
	return b.shellError("delivery", err)
}

// ReportView tells Orb what the shell shows: the post or goal selected and
// the Feed's filter, so Orb sees the page as the user does (ADR 013).
func (b *GoalsBridge) ReportView(kind surface.Kind, id, filter, query string) {
	b.app.store.ReportShell(runtime.ShellView{Selected: runtime.SurfaceTarget{Kind: kind, ID: id}, Filter: filter, Query: query})
}

// SelectGoal shows a goal among the Goals.
func (b *GoalsBridge) SelectGoal(id string) {
	mygo.RunOnMain(func() {
		b.app.ui.SelectGoal(domain.GoalID(id))
		b.app.invalidateMain()
	})
}

// SelectPost shows a post in the Feed.
func (b *GoalsBridge) SelectPost(id string) {
	mygo.RunOnMain(func() {
		b.app.ui.Navigate("/feed/" + url.PathEscape(id))
		b.app.invalidateMain()
	})
}

// CopyText puts text on the clipboard.
func (b *GoalsBridge) CopyText(text string) error {
	return b.shellError("copy", mygo.Clipboard.Write(transfer.TextData(text)))
}

// OpenURL opens a web link in the default browser.
func (b *GoalsBridge) OpenURL(href string) error {
	u, err := url.Parse(href)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errShellFailed
	}
	return b.shellError("open", mygo.Shell.OpenExternal(u.String()))
}

// ShellWidget is a plugin widget the shell frames in a document: its
// entry's URL and title. URL is empty when the plugin is off or orbd is out
// of reach; the shell then keeps a quiet placeholder with the title.
type ShellWidget struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// Widget returns where to frame the plugin widget a document places
// (docs/plugins/ui-contract.md §4).
func (b *GoalsBridge) Widget(plugin domain.PluginID, name string) ShellWidget {
	var out ShellWidget
	b.onMain(func(store *runtime.Store) {
		for _, v := range store.State.Views {
			if v.Slot != domain.SlotWidget || v.Plugin != plugin || v.ID != name {
				continue
			}
			out.Title = v.Title
			if o, ok := store.Surfaces.(pluginOrigin); ok {
				out.URL, _ = o.PluginURL(v.Web)
			}
		}
	})
	return out
}

// WidgetAction runs a widget's view action as that widget. A widget asks
// its own confirmations; opening goes to a page of Orb only.
func (b *GoalsBridge) WidgetAction(plugin domain.PluginID, name string, action domain.ViewAction) (json.RawMessage, error) {
	action.Confirm = ""
	if action.Kind == domain.ActOpen {
		p := action.Path
		if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\x00") {
			return nil, errFramePath
		}
		go mygo.RunOnMain(func() { b.app.ui.Navigate(p) })
		return nil, nil
	}
	return b.app.store.Orb.CallViewAction(plugin, name, action)
}

// Asset returns where to show an asset of a post or goal.
func (b *GoalsBridge) Asset(kind surface.Kind, id, src string) (ShellAsset, error) {
	p, err := b.provider()
	if err != nil {
		return ShellAsset{}, err
	}
	a, ok := p.(assetSource)
	if !ok {
		return ShellAsset{}, errShellFailed
	}
	u, err := a.AssetURL(kind, id, src)
	return ShellAsset{URL: u}, b.shellError("asset", err)
}

// mountFeed serves the shell and binds the bridge. Call it before Run.
func (a *App) mountFeed() {
	mygo.SetFrontend(shell.Frontend())
	mygo.Bind(&GoalsBridge{app: a}, &FeedBridge{app: a}, &PluginBridge{app: a})
	store := a.store
	store.PluginWeb = a.pluginWeb
	store.OnReading = func(active bool) { a.emitReader(func(p *mygo.Page) error { return readerActive.EmitPage(p, active) }) }
	cardFocus := mygo.NewEvent[map[string]string]("goals:card")
	store.OnCardFocus = func(id domain.GoalID, card domain.GoalTaskID) {
		a.emitShell(func(p *mygo.Page) error {
			return cardFocus.EmitPage(p, map[string]string{"goal": string(id), "card": string(card)})
		})
	}
	store.OnReaderMode = func(mode string) { a.emitReader(func(p *mygo.Page) error { return readerMode.EmitPage(p, mode) }) }
	store.OnReaderSearch = func(q string) { a.emitReader(func(p *mygo.Page) error { return readerSearch.EmitPage(p, q) }) }
	store.OnSurfaceTheme = func(th runtime.SurfaceTheme) {
		a.emitShell(func(p *mygo.Page) error { return themeSync.EmitPage(p, th) })
		a.emitReader(func(p *mygo.Page) error { return themeSync.EmitPage(p, th) })
		a.emitFrames(func(p *mygo.Page) error { return themeSync.EmitPage(p, th) })
	}
	store.OnSurfaceFocus = func(t runtime.SurfaceTarget) {
		if t.Kind == surface.Post && (t.ID == "" || strings.HasPrefix(t.ID, "story-")) {
			a.emitReader(func(p *mygo.Page) error { return readerFocus.EmitPage(p, t.ID) })
			return
		}
		a.emitShell(func(p *mygo.Page) error { return feedFocus.EmitPage(p, t) })
	}
	store.OnSurfaceFilter = func(filter string) {
		a.emitShell(func(p *mygo.Page) error { return feedFilter.EmitPage(p, filter) })
	}
	store.OnSurfaceSearch = func(query string) {
		a.emitShell(func(p *mygo.Page) error { return feedSearch.EmitPage(p, query) })
	}
	store.OnHints = func(on bool) { a.emitShell(func(p *mygo.Page) error { return keysHints.EmitPage(p, on) }) }
	store.OnSurfaces = func() { a.emitShell(func(p *mygo.Page) error { return surfaceUpdate.EmitPage(p, struct{}{}) }) }
	var seen string
	sessions := map[domain.SessionID]string{}
	store.Watch(func() {
		if sig := contextSignature(store); sig != seen {
			seen = sig
			a.emitShell(func(p *mygo.Page) error { return contextSync.EmitPage(p, struct{}{}) })
		}
		if changed := changedSessions(store, sessions); len(changed) > 0 {
			a.emitShell(func(p *mygo.Page) error { return sessionUpdate.EmitPage(p, changed) })
		}
	})
}

// startSurfaces loads the surfaces and follows their changes.
func (a *App) startSurfaces() {
	p := a.store.Surfaces
	if p == nil {
		return
	}
	if live, ok := p.(*liveSurfaces); ok {
		stopGoals := live.watchScope("goals", func(u surfaceUpdateEvent) { a.store.Dispatch(a.store.RefreshGoals) })
		stopActions := live.watchScope("actions", func(u surfaceUpdateEvent) { a.store.Dispatch(a.store.RefreshActions) })
		// The badge follows all participated articles. A partial page cannot
		// determine the total. The stream callback serializes invalidations.
		stopReader := live.watchScope("feed", func(u surfaceUpdateEvent) {
			if u.ID == "" || u.ID == "preferences" || u.Type == "comment" || u.Type == "state" || u.Type == "read" {
				var n int
				if err := live.do("GET", "/surface/feed/unread", nil, &n); err == nil {
					a.store.Apply(func() { a.store.ReaderUnread = &n })
				}
			}
			if u.Type == "read" {
				return
			}
			if u.Type == "feed.alert" {
				if err := (notifier{app: a}).Notify(domain.FeedItem{ID: domain.FeedID(u.ID), Title: u.Title}); err != nil {
					a.opts.Log.Warn("article notification unavailable")
				}
				return
			}
			if u.Type == "asset" || u.Type == "document" {
				return
			}
			a.store.Dispatch(func() {
				if u.ID == "preferences" {
					if proposal := a.store.FeedProposal; proposal != nil && !proposal.Saving {
						a.store.FeedProposal = nil
					}
					a.store.Reader = runtime.ReaderState{LoadStatus: runtime.LoadStatus{Revision: a.store.Reader.Revision + 1}}
				}
				if a.store.ReaderView == nil {
					if u.Type == "feed.updated" && len(a.store.Reader.Page.Stories) > 0 {
						a.store.Reader.Incoming = true
						return
					}
					a.store.RefreshReader(a.store.Reader.Mode, false)
					return
				}
				a.emitReader(func(p *mygo.Page) error { return readerUpdate.EmitPage(p, u.ID) })
			})
		})
		a.stopSurfaces = func() { stopGoals(); stopReader(); stopActions() }
		a.store.RefreshGoals()
		a.store.RefreshActions()
		return
	}
	a.stopSurfaces = p.Watch(func(runtime.SurfaceTarget) { a.store.RefreshSurfaces() })
	a.store.RefreshSurfaces()
}

// mountSurfaceView creates the main window's web view for the feed shell.
// Without one the feed page draws itself natively.
func (a *App) mountSurfaceView(w *mygo.Window) {
	// Load "/" rather than "/index.html": http.FileServerFS redirects
	// "/index.html" with 301, which WKURLSchemeHandler does not follow.
	if reader, err := w.NewWebView(mygo.WebViewOptions{URL: "/reader.html", BackgroundColor: "light-dark(#faf8f5, #090706)"}); err == nil {
		a.store.ReaderView = reader
	} else {
		a.opts.Log.Warn("reader unavailable", "err", err)
		a.store.RefreshReader("", false)
	}
	view, err := w.NewWebView(mygo.WebViewOptions{URL: "/", BackgroundColor: "light-dark(#faf8f5, #090706)"})
	if err != nil {
		a.opts.Log.Warn("feed shell unavailable", "err", err)
		return
	}
	a.store.SurfaceView = view
	w.Invalidate()
}

func (a *App) emitShell(send func(*mygo.Page) error) {
	view := a.store.SurfaceView
	if view == nil || view.IsDestroyed() {
		return
	}
	_ = send(view.Page())
}

func (a *App) invalidateMain() {
	if a.main != nil {
		a.main.Invalidate()
	}
}

// changedSessions lists the goals' sessions whose state or timeline moved
// since last asked, so an open session page refetches. seen keeps each
// session's last signature.
func changedSessions(store *runtime.Store, seen map[domain.SessionID]string) []domain.SessionID {
	var changed []domain.SessionID
	claimed := map[domain.SessionID]bool{}
	for _, g := range store.Goals() {
		for _, s := range g.Sessions {
			claimed[s.ID] = true
		}
		for _, t := range g.Tasks {
			if t.SessionID != "" {
				claimed[t.SessionID] = true
			}
		}
	}
	for _, s := range store.State.Sessions {
		if claimed[s.ID] {
			sig := fmt.Sprintf("%s|%s|%s|%d|%d", s.Status, s.Activity, s.UpdatedAt.Format(time.RFC3339Nano), len(s.Plan), s.Unread)
			if seen[s.ID] != sig {
				seen[s.ID] = sig
				changed = append(changed, s.ID)
			}
		}
	}
	return changed
}

// contextSignature changes when what GetContext and the goal rows show
// changes: the goals' branches and the unread work behind them.
func contextSignature(store *runtime.Store) string {
	var sb strings.Builder
	for _, tr := range store.State.Triggers {
		fmt.Fprintf(&sb, "%s|%t|%d|%d\n", tr.ID, tr.Enabled, tr.LastFired.Unix(), tr.NextFire.Unix())
	}
	for _, g := range store.Goals() {
		fmt.Fprintf(&sb, "%s|%s|%s|%d\n", g.ID, g.Title, g.Status, g.Unread())
		for _, t := range g.Tasks {
			fmt.Fprintf(&sb, " %s|%s|%s|%s|%s\n", t.ID, t.SessionID, t.Title, t.Status, t.Activity)
		}
	}
	return sb.String()
}
