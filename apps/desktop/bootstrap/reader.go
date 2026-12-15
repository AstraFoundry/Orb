package bootstrap

import (
	"errors"
	"io/fs"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"orb.local/core/editorial"
	"orb.local/core/goal"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

var (
	readerUpdate = mygo.NewEvent[string]("reader:update")
	readerFocus  = mygo.NewEvent[string]("reader:focus")
	readerMode   = mygo.NewEvent[string]("reader:mode")
	readerSearch = mygo.NewEvent[string]("reader:search")
)

// FeedBridge intentionally exposes no task execution, plugin or permission
// methods. A reader must explicitly select delegation on a comment.
type FeedBridge struct {
	app     *App
	request atomic.Uint64
}

func (b *FeedBridge) provider() (runtime.ReaderProvider, error) {
	if p, ok := b.app.store.Surfaces.(runtime.ReaderProvider); ok {
		return p, nil
	}
	return nil, errShellFailed
}
func bridgeError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("unavailable")
	case errors.Is(err, surface.ErrConflict):
		return errors.New("conflict")
	case errors.Is(err, runtime.ErrNotDelivered):
		return errShellNotDelivered
	default:
		return errShellFailed
	}
}
func (b *FeedBridge) Theme() runtime.SurfaceTheme          { return b.app.store.SurfaceThemeNow() }
func (b *FeedBridge) Labels(lang string) map[string]string { return copy.ProductLabels(lang, "reader") }
func (b *FeedBridge) Focus() string {
	t := b.app.store.SurfaceFocus()
	if t.Kind != surface.Post || t.ID != "" && !strings.HasPrefix(t.ID, "story-") {
		return ""
	}
	return t.ID
}
func (b *FeedBridge) Page(mode, cursor, query string) (editorial.Page, error) {
	seq := b.request.Add(1)
	p, err := b.provider()
	if err != nil {
		return editorial.Page{}, err
	}
	var page editorial.Page
	if sp, ok := p.(runtime.StorySearch); ok {
		page, err = sp.SearchStories(mode, cursor, query)
	} else {
		page, err = p.Stories(mode, cursor)
	}
	if err == nil {
		b.app.store.Apply(func() {
			if b.request.Load() != seq {
				return
			}
			reader := &b.app.store.Reader
			if cursor == "" {
				reader.Page = page
			} else if mode == reader.Mode && reader.Page.Cursor == cursor {
				reader.Page.Stories = append(reader.Page.Stories, page.Stories...)
				reader.Page.Cursor = page.Cursor
			} else {
				return
			}
			reader.Mode = mode
		})
	}
	return page, bridgeError(err)
}
func (b *FeedBridge) Article(id string) (runtime.SurfaceDetail, error) {
	if !strings.HasPrefix(id, "story-") {
		return runtime.SurfaceDetail{}, errShellFailed
	}
	d, err := b.app.store.Surfaces.GetDetail(surface.Post, id)
	return d, bridgeError(err)
}
func (b *FeedBridge) Image(id, asset string) (string, error) {
	p, ok := b.app.store.Surfaces.(assetSource)
	if !ok || !strings.HasPrefix(id, "story-") || !strings.HasSuffix(asset, ".jpg") {
		return "", errShellFailed
	}
	src, err := p.AssetURL(surface.Post, id, asset)
	return src, bridgeError(err)
}
func (b *FeedBridge) Vote(id string, v editorial.Vote) (editorial.Feedback, error) {
	p, err := b.provider()
	if err != nil {
		return editorial.Feedback{}, err
	}
	f, err := p.Vote(id, v)
	return f, bridgeError(err)
}
func (b *FeedBridge) Preferences(p editorial.Profile, reset bool) (editorial.Profile, error) {
	source, err := b.provider()
	if err != nil {
		return p, err
	}
	next, err := source.Preferences(p, reset)
	return next, bridgeError(err)
}
func (b *FeedBridge) Receipts(ids []string, through map[string]uint64) error {
	p, err := b.provider()
	if err != nil {
		return err
	}
	if err := p.Receipts(ids, through); err != nil {
		return bridgeError(err)
	}
	b.app.store.Apply(func() {
		for i, st := range b.app.store.Reader.Page.Stories {
			if n := through[st.ID]; n > st.Feedback.ReadThrough {
				b.app.store.Reader.Page.Stories[i].Feedback.ReadThrough = n
			}
		}
	})
	return nil
}
func (b *FeedBridge) Discuss(id string, d runtime.Discussion) error {
	if !strings.HasPrefix(id, "story-") {
		return errShellFailed
	}
	return bridgeError(b.app.store.Discuss(runtime.PostTarget(id), d))
}
func (b *FeedBridge) Delete(id string, deleted bool) error {
	if !strings.HasPrefix(id, "story-") {
		return errShellFailed
	}
	return bridgeError(b.app.store.Surfaces.SetDeleted(surface.Post, id, deleted))
}
func (b *FeedBridge) OpenURL(url string) error { return (&GoalsBridge{app: b.app}).OpenURL(url) }
func (b *FeedBridge) Select(id string) {
	if id != "" && !strings.HasPrefix(id, "story-") {
		return
	}
	b.app.store.Apply(func() { b.app.store.Reader.Open = id })
}

func (b *GoalsBridge) Labels(lang string) map[string]string { return copy.ProductLabels(lang, "work") }
func (b *GoalsBridge) Board(id string, rev int64) (goal.Board, error) {
	p, ok := b.app.store.Surfaces.(runtime.BoardProvider)
	if !ok {
		return goal.Board{}, errShellFailed
	}
	out, err := p.Board(id, rev)
	return out, bridgeError(err)
}
func (b *GoalsBridge) Change(id string, c goal.Change) (goal.Board, error) {
	p, ok := b.app.store.Surfaces.(runtime.BoardProvider)
	if !ok {
		return goal.Board{}, errShellFailed
	}
	out, err := p.ChangeBoard(id, c)
	return out, bridgeError(err)
}
func (b *GoalsBridge) Discuss(id string, d runtime.Discussion) error {
	return bridgeError(b.app.store.Discuss(runtime.SurfaceTarget{Kind: surface.Goal, ID: id}, d))
}
func (a *App) emitReader(send func(*mygo.Page) error) {
	v := a.store.ReaderView
	if v != nil && !v.IsDestroyed() {
		_ = send(v.Page())
	}
}

var readerActive = mygo.NewEvent[bool]("reader:active")

func (b *FeedBridge) Active() bool {
	var active bool
	mygo.RunOnMain(func() { active = b.app.store.Reading })
	return active
}

func (b *GoalsBridge) Start(text string) error {
	if strings.TrimSpace(text) == "" {
		return errShellFailed
	}
	b.app.store.Orb.Say(text)
	return nil
}

func (b *GoalsBridge) Result(id, receipt string) (string, error) {
	p, ok := b.app.store.Surfaces.(runtime.ResultProvider)
	if !ok || id == "" {
		return "", errShellFailed
	}
	text, err := p.ResultBody(id, receipt)
	return text, bridgeError(err)
}

// Preview returns effective rules only. The daemon validates again on commit.
func (b *FeedBridge) Preview(markdown string) (editorial.Plan, error) {
	plan, err := editorial.Compile(markdown, time.Now())
	return plan, bridgeError(err)
}

// EditPreferences is navigation only. The user chooses what to send.
func (b *FeedBridge) EditPreferences(suggestion string) {
	if len(suggestion) > 4096 {
		return
	}
	mygo.RunOnMain(func() {
		b.app.ui.EditFeed(suggestion)
		b.app.invalidateMain()
	})
}
