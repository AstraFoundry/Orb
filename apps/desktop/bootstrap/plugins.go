package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
)

// Plugin web entries (ADR 031, docs/plugins/ui-contract.md §3). Each plugin
// view with a web entry gets a web view of its own in the main window,
// loading the shell's plugin host page, which frames the entry from orbd's
// loopback origin in a sandbox and relays orb-bridge/1 to PluginBridge.

var (
	errFrameGone = errors.New("This view is no longer open.")
	errFramePath = errors.New("A plugin can only open a page of Orb.")
)

// frameHeights bound what an entry may ask for (contract: 100–2,000 px).
const (
	frameMin = 100
	frameMax = 2000
)

// pluginFrame is one plugin view's web view.
type pluginFrame struct {
	view   domain.PluginView
	src    string
	web    *mygo.WebView
	height float32
}

// pluginFrames keeps the main window's plugin web views by view, and by
// the page that calls the bridge, so a call knows which view made it.
type pluginFrames struct {
	mu     sync.Mutex
	byView map[string]*pluginFrame
	byPage map[*mygo.Page]*pluginFrame
}

// pluginOrigin is a surface provider that can turn an entry's path into a
// URL on orbd's loopback server. Only the live daemon can.
type pluginOrigin interface {
	PluginURL(path string) (string, bool)
}

func frameKey(v domain.PluginView) string { return string(v.Plugin) + "/" + v.ID }

// pluginWeb returns the web view for v and the height its entry asked for
// (0 before it asks), creating it on first use and again when the entry
// moved to a new generation. Main thread.
func (a *App) pluginWeb(v domain.PluginView) (*mygo.WebView, float32) {
	origin, ok := a.store.Surfaces.(pluginOrigin)
	if !ok || a.main == nil || v.Web == "" {
		return nil, 0
	}
	src, ok := origin.PluginURL(v.Web)
	if !ok {
		return nil, 0
	}
	f := &a.frames
	f.mu.Lock()
	defer f.mu.Unlock()
	key := frameKey(v)
	if cur := f.byView[key]; cur != nil {
		if cur.src == src && !cur.web.IsDestroyed() {
			cur.view = v
			return cur.web, cur.height
		}
		delete(f.byPage, cur.web.Page())
		delete(f.byView, key)
		cur.web.Destroy()
	}
	web, err := a.main.NewWebView(mygo.WebViewOptions{URL: "/plugin.html", Transparent: true})
	if err != nil {
		a.opts.Log.Warn("plugin view unavailable", "plugin", v.Plugin, "view", v.ID, "err", err)
		return nil, 0
	}
	if f.byView == nil {
		f.byView = map[string]*pluginFrame{}
		f.byPage = map[*mygo.Page]*pluginFrame{}
	}
	fr := &pluginFrame{view: v, src: src, web: web}
	f.byView[key] = fr
	f.byPage[web.Page()] = fr
	return web, 0
}

// dropFrames forgets every plugin web view; the main window closed them.
func (a *App) dropFrames() {
	a.frames.mu.Lock()
	a.frames.byView, a.frames.byPage = nil, nil
	a.frames.mu.Unlock()
}

// emitFrames sends an event to every plugin host page.
func (a *App) emitFrames(send func(*mygo.Page) error) {
	a.frames.mu.Lock()
	var pages []*mygo.Page
	for _, fr := range a.frames.byView {
		if !fr.web.IsDestroyed() {
			pages = append(pages, fr.web.Page())
		}
	}
	a.frames.mu.Unlock()
	for _, p := range pages {
		_ = send(p)
	}
}

// PluginBridge is the Go service the plugin host page calls for the entry
// it frames.
type PluginBridge struct{ app *App }

// PluginInit is what the host needs to frame an entry and greet it.
type PluginInit struct {
	Src      string               `json:"src"`
	Title    string               `json:"title"`
	Plugin   domain.PluginID      `json:"plugin"`
	View     string               `json:"view"`
	Lang     string               `json:"lang"`
	Props    json.RawMessage      `json:"props"`
	Settings json.RawMessage      `json:"settings"`
	Theme    runtime.SurfaceTheme `json:"theme"`
}

func (b *PluginBridge) frame(ctx context.Context) (*pluginFrame, error) {
	page := mygo.CallerPage(ctx)
	f := &b.app.frames
	f.mu.Lock()
	defer f.mu.Unlock()
	if fr := f.byPage[page]; page != nil && fr != nil {
		return fr, nil
	}
	return nil, errFrameGone
}

// Init returns the entry to frame and what to greet it with.
func (b *PluginBridge) Init(ctx context.Context) (PluginInit, error) {
	fr, err := b.frame(ctx)
	if err != nil {
		return PluginInit{}, err
	}
	store := b.app.store
	th := store.SurfaceThemeNow()
	in := PluginInit{Src: fr.src, Title: fr.view.Title, Plugin: fr.view.Plugin, View: fr.view.ID, Lang: th.Lang,
		Props: json.RawMessage("{}"), Settings: json.RawMessage("{}"), Theme: th}
	if p, ok := store.Plugin(fr.view.Plugin); ok && p.Settings != nil && len(p.Settings.Values) > 0 {
		in.Settings = p.Settings.Values
	}
	return in, nil
}

// Resize sets the height the entry asked for, within the contract's bounds.
func (b *PluginBridge) Resize(ctx context.Context, height int) error {
	fr, err := b.frame(ctx)
	if err != nil {
		return err
	}
	h := float32(min(max(height, frameMin), frameMax))
	b.app.frames.mu.Lock()
	changed := fr.height != h
	fr.height = h
	b.app.frames.mu.Unlock()
	if changed {
		go mygo.RunOnMain(b.app.invalidateMain)
	}
	return nil
}

// Call runs a view action as the entry's own view. An entry asks its own
// confirmations, so the native one is not shown for it.
func (b *PluginBridge) Call(ctx context.Context, action domain.ViewAction) (json.RawMessage, error) {
	fr, err := b.frame(ctx)
	if err != nil {
		return nil, err
	}
	action.Confirm = ""
	if action.Kind == domain.ActOpen {
		return nil, b.Open(ctx, action.Path)
	}
	return b.app.store.Orb.CallViewAction(fr.view.Plugin, fr.view.ID, action)
}

// Open shows a page of Orb; an entry cannot send the window anywhere else.
func (b *PluginBridge) Open(ctx context.Context, path string) error {
	if _, err := b.frame(ctx); err != nil {
		return err
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\x00") {
		return errFramePath
	}
	go mygo.RunOnMain(func() { b.app.ui.Navigate(path) })
	return nil
}
