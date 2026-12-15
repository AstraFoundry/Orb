// Package feed renders illustrated articles and their reader discussions.
package feed

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

type State struct {
	starts             map[string]time.Time
	epoch              uint64
	sent               map[string]bool
	requests           map[string]string
	focus              string
	drafts             map[string]string
	draft, parent      string
	settings           bool
	interests, sources string
}

func label(s *runtime.Store, key string) string { return s.Copy().Text(copy.Key("reader." + key)) }
func action(c *ui.Context, t theme.Tokens, text string, on bool, fn func()) {
	color := t.Muted
	if on {
		color = t.Text
	}
	b := ui.ButtonBase(c).Label(text).Height(28).PaddingX(5).Radius(6).Center().Cursor(ui.CursorPointer).OnClick(fn)
	if b.Hovered() || on {
		b.Background(t.FlatHover)
	}
	b.Children(func() { ui.Text(c, text).FontSize(theme.Body).TextColor(color).SingleLine() })
}
func failed(s *runtime.Store) { s.Apply(func() { s.Reader.Stale = true }) }
func open(s *runtime.Store, id string) {
	s.Reader.Open = id
	s.Reader.Article = nil
	if id == "" || s.Surfaces == nil {
		return
	}
	go func() {
		d, err := s.Surfaces.GetDetail(surface.Post, id)
		if err != nil {
			failed(s)
			return
		}
		s.Apply(func() {
			if s.Reader.Open == id {
				s.Reader.Article = &d
			}
		})
		if p, ok := s.Surfaces.(runtime.ReaderProvider); ok {
			if err := p.Receipts(nil, map[string]uint64{id: d.Comments.Snapshot}); err != nil {
				failed(s)
			}
		}
	}()
}
func vote(s *runtime.Store, item editorial.Story, value int, save bool) error {
	p, ok := s.Surfaces.(runtime.ReaderProvider)
	if !ok {
		return editorial.ErrUnavailable
	}
	if item.Feedback.Vote == value {
		value = 0
	}
	v := editorial.Vote{RequestID: rand.Text(), Value: value, Base: item.Feedback.Revision}
	if save {
		next := !item.Feedback.Saved
		v.Saved = &next
	}
	f, err := p.Vote(item.ID, v)
	if err != nil {
		return err
	}
	s.Apply(func() {
		for i, st := range s.Reader.Page.Stories {
			if st.ID == item.ID {
				s.Reader.Page.Stories[i].Feedback = f
			}
		}
	})
	return nil
}
func controls(c *ui.Context, t theme.Tokens, s *runtime.Store, item editorial.Story, selectStory func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		for _, opt := range []struct {
			key   string
			value int
			on    bool
		}{{"like", 1, item.Feedback.Vote == 1}, {"dislike", -1, item.Feedback.Vote == -1}, {"save", 0, item.Feedback.Saved}} {
			action(c, t, label(s, opt.key), opt.on, func() {
				go func() {
					if err := vote(s, item, opt.value, opt.value == 0); err != nil {
						failed(s)
					}
				}()
			})
		}
		action(c, t, fmt.Sprintf("%s %d", label(s, "comments"), item.Comments), false, selectStory)
	})
}

func Render(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State, navigate func(string), focus runtime.SurfaceTarget, width float32) {
	if s.ReaderView != nil {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).FillWidth().Height(max(theme.TitleBar, c.TitleBar().Height)).DragWindow()
			ui.WebView(c, s.ReaderView).FillWidth().Grow(1)
		})
		return
	}
	if st.focus != focus.ID {
		if st.drafts == nil {
			st.drafts = map[string]string{}
		}
		st.drafts[st.focus+":"+st.parent] = st.draft
		st.focus = focus.ID
		st.parent = ""
		st.draft = st.drafts[st.focus+":"]
		open(s, focus.ID)
	}
	r := &s.Reader
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Height(max(theme.TitleBar+14, c.TitleBar().Height)).DragWindow().AlignItems(ui.Center).PaddingStart(theme.Gutter).PaddingEnd(theme.DockReserve).Gap(13).Children(func() {
			ui.Text(c, label(s, "title")).Font(theme.DisplayFont).FontSize(theme.Display).TextColor(t.Text)
			for _, mode := range []string{"for-you", "latest", "discussions", "saved"} {
				action(c, t, label(s, mode), mode == r.Mode, func() { navigate("/feed"); st.settings = false; s.RefreshReader(mode, false) })
			}
			ui.Box(c).Grow(1)
			if s.OnEditFeed != nil {
				kit.Ghost(c, t, icons.Pencil, label(s, "edit")).OnClick(func() { s.OnEditFeed("") })
			}
			kit.Ghost(c, t, icons.SlidersHorizontal, label(s, "controls")).OnClick(func() {
				st.settings = !st.settings
				st.interests = strings.Join(r.Page.Profile.Interests, ", ")
				st.sources = strings.Join(r.Page.Profile.Sources, ", ")
			})
			kit.Ghost(c, t, icons.RefreshCw, s.Copy().Text(copy.FeedRefresh)).OnClick(func() { s.RefreshReader(r.Mode, false) })
		})
		ui.Box(c).Height(1).FillWidth().Background(t.Border)
		if st.epoch != s.ReadEpoch || st.settings || r.Open != "" {
			st.starts = nil
			st.epoch = s.ReadEpoch
		}
		scroll := ui.Scroll(c.Key("reading" + st.focus + r.Mode)).FillWidth().Grow(1).PaddingX(theme.Gutter)
		scroll.Children(func() {
			if r.Incoming {
				action(c, t, label(s, "fresh"), true, func() { s.RefreshReader(r.Mode, false) })
			}
			if r.Stale {
				action(c, t, label(s, "failed"), false, func() { s.RefreshReader(r.Mode, false) })
			}
			if st.settings {
				preferences(c, t, s, st)
				return
			}
			if r.Open != "" {
				action(c, t, label(s, "back"), false, func() { navigate("/feed") })
				if r.Article != nil {
					article(c, t, s, st, *r.Article)
				}
				return
			}
			if len(r.Page.Stories) == 0 && !r.Loading {
				key := "empty"
				if len(r.Page.Profile.Sources) == 0 {
					key = "setup"
				}
				action(c, t, label(s, key), false, func() { st.settings = true })
			}
			visible := map[string]time.Time{}
			if st.sent == nil {
				st.sent = map[string]bool{}
			}
			var receipts []string
			for i, item := range r.Page.Stories {
				img := kit.DataImage(item.Preview.Small, 200000)
				if img == nil {
					continue
				}
				w, h := float32(172), float32(129)
				size := float32(20)
				if width < 790 {
					w, h = 112, 84
				}
				if i == 0 {
					w = min(460, max(204, (width-2*theme.Gutter)*.46))
					h = w * 9 / 16
					size = 26
				}
				selectStory := func() { navigate("/feed/" + item.ID) }
				row := ui.Row(c.Key(item.ID)).FillWidth().PaddingY(21).Gap(24).AlignItems(ui.Center)
				if s.Reading && !st.sent[item.ID] && item.Feedback.SeenAt.IsZero() {
					b, v := row.Bounds(), scroll.Bounds()
					if b.H == 0 || v.H == 0 {
						c.After(50 * time.Millisecond)
					} else if min(v.Y+v.H, b.Y+b.H)-max(v.Y, b.Y) >= .75*min(b.H, v.H) {
						start := st.starts[item.ID]
						if start.IsZero() {
							start = c.Now()
						}
						if elapsed := c.Now().Sub(start); elapsed >= time.Second {
							receipts = append(receipts, item.ID)
							st.sent[item.ID] = true
						} else {
							visible[item.ID] = start
							c.After(time.Second - elapsed)
						}
					}
				}
				row.Children(func() {
					ui.Image(c, img).Size(w, h).Fit(ui.Contain).Radius(10).Label(item.Preview.Alt).Cursor(ui.CursorPointer).OnClick(selectStory)
					ui.Column(c).Grow(1).Gap(6).Children(func() {
						ui.Text(c, item.Author+"    "+kit.Since(s.Copy(), item.At)).FontSize(theme.Body).TextColor(t.Muted)
						ui.Text(c, item.Title).FontWeight(600).FontSize(size).TextColor(t.Text).Cursor(ui.CursorPointer).OnClick(selectStory)
						ui.Text(c, item.Summary).FontSize(theme.Body + 1).TextColor(t.Muted).LineHeight(1.45)
						controls(c, t, s, item, selectStory)
					})
				})
				ui.Box(c).Height(1).FillWidth().Background(t.Border)
			}
			st.starts = visible
			if p, ok := s.Surfaces.(runtime.ReaderProvider); ok && len(receipts) > 0 {
				go func() {
					if p.Receipts(receipts, nil) != nil {
						s.Apply(func() {
							for _, key := range receipts {
								delete(st.sent, key)
							}
							s.Reader.Stale = true
						})
					}
				}()
			}
			if r.Page.Cursor != "" {
				action(c, t, label(s, "more"), false, func() { s.RefreshReader(r.Mode, true) })
			}
		})
	})
}

func preferences(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State) {
	ui.Column(c).PaddingY(20).Gap(12).FillWidth().Children(func() {
		ui.Text(c, label(s, "controls")).FontSize(theme.Lead).TextColor(t.Text)
		for _, field := range []struct {
			key   string
			value *string
		}{{"interests", &st.interests}, {"sources", &st.sources}} {
			ui.Text(c, label(s, field.key)).TextColor(t.Muted)
			ui.TextInput(c, field.value).FillWidth().Height(36).TextColor(t.Text)
		}
		ui.Text(c, label(s, "privacy")).TextColor(t.Muted)
		action(c, t, label(s, "apply"), true, func() {
			p, ok := s.Surfaces.(runtime.ReaderProvider)
			if !ok {
				return
			}
			profile := s.Reader.Page.Profile
			split := func(v string) []string {
				var out []string
				for _, item := range strings.Split(strings.ReplaceAll(v, "，", ","), ",") {
					if item = strings.TrimSpace(item); item != "" {
						out = append(out, item)
					}
				}
				return out
			}
			profile.Interests, profile.Sources = split(st.interests), split(st.sources)
			go func() {
				if _, err := p.Preferences(profile, false); err != nil {
					failed(s)
					return
				}
				s.Apply(func() { st.settings = false; s.RefreshReader("for-you", false) })
			}()
		})
	})
}

func article(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State, d runtime.SurfaceDetail) {
	ui.Column(c).FillWidth().Gap(12).PaddingY(22).Children(func() {
		ui.Text(c, d.Headline).FontSize(theme.Display).TextColor(t.Text)
		for _, story := range s.Reader.Page.Stories {
			if story.ID == d.ID {
				if src := kit.DataImage(story.Preview.Small, 200000); src != nil {
					ui.Image(c, src).Height(224).FillWidth().Fit(ui.Contain).Label(story.Preview.Alt)
				}
				controls(c, t, s, story, func() {})
			}
		}
		for _, b := range d.Document.Blocks {
			if b.Tag != "headline" {
				ui.Text(c, b.PlainText()).FontSize(theme.Lead).TextColor(t.Text).LineHeight(1.55)
			}
		}
		ui.Text(c, label(s, "comments")).FontWeight(600).TextColor(t.Text)
		for _, th := range d.Comments.Threads {
			for _, comment := range th.Comments {
				ui.Text(c, comment.Text).TextColor(t.Text)
				action(c, t, label(s, "reply"), st.parent == comment.ID, func() {
					if st.drafts == nil {
						st.drafts = map[string]string{}
					}
					st.drafts[d.ID+":"+st.parent] = st.draft
					if st.parent == comment.ID {
						st.parent = ""
					} else {
						st.parent = comment.ID
					}
					st.draft = st.drafts[d.ID+":"+st.parent]
				})
			}
		}
		ui.TextInput(c, &st.draft).Placeholder(label(s, "draft")).FillWidth().Height(38).TextColor(t.Text)
		ui.Row(c).Gap(10).Children(func() {
			for _, key := range []string{"send", "delegate"} {
				action(c, t, label(s, key), false, func() {
					if strings.TrimSpace(st.draft) == "" {
						return
					}
					if st.requests == nil {
						st.requests = map[string]string{}
					}
					fingerprint := strings.Join([]string{d.ID, key, st.parent, st.draft}, "\x00")
					if st.requests[fingerprint] == "" {
						st.requests[fingerprint] = rand.Text()
					}
					req := runtime.Discussion{RequestID: st.requests[fingerprint], Text: st.draft, ParentID: st.parent, Delegate: key == "delegate"}
					go func() {
						if err := s.Discuss(d.SurfaceTarget, req); err != nil {
							failed(s)
							return
						}
						s.Apply(func() {
							if s.Reader.Open == d.ID {
								delete(st.requests, fingerprint)
								delete(st.drafts, d.ID+":"+req.ParentID)
								if st.draft == req.Text && st.parent == req.ParentID {
									st.draft = ""
									st.parent = ""
								}
								open(s, d.ID)
							}
						})
					}()
				})
			}
		})
	})
}

func Tools(s *runtime.Store, navigate func(string)) runtime.PageDecl {
	list := s.Reader.Page.Stories
	rows := []map[string]string{}
	for _, item := range list[:min(16, len(list))] {
		rows = append(rows, map[string]string{"id": item.ID, "title": item.Title, "author": item.Author})
	}
	current := s.Reader.Open
	d := runtime.PageDecl{Title: label(s, "title"), Context: map[string]any{"section": "feed", "mode": s.Reader.Mode, "stories": rows, "open": current}}
	d.Actions = []runtime.PageAction{{Tool: domain.PageTool{Name: "open", Risk: domain.PageRead, Description: "Open a listed article.", Parameters: runtime.Schema([]string{"id"}, map[string]any{"id": runtime.Str("Article ID")})}, Run: func(raw json.RawMessage) (string, error) {
		var a struct{ ID string }
		if err := runtime.Args(raw, &a); err != nil {
			return "", err
		}
		if !slices.ContainsFunc(list, func(i editorial.Story) bool { return i.ID == a.ID }) {
			return "", editorial.ErrUnavailable
		}
		navigate("/feed/" + a.ID)
		return "Opened.", nil
	}}}
	d.Actions = append(d.Actions, runtime.PageAction{Tool: domain.PageTool{Name: "view", Risk: domain.PageRead, Description: "Choose the reading list.", Parameters: runtime.Schema([]string{"mode"}, map[string]any{"mode": runtime.Str("List", "for-you", "latest", "discussions", "saved")})}, Run: func(raw json.RawMessage) (string, error) {
		var a struct{ Mode string }
		if err := runtime.Args(raw, &a); err != nil {
			return "", err
		}
		if !slices.Contains([]string{"for-you", "latest", "discussions", "saved"}, a.Mode) {
			return "", editorial.ErrInvalid
		}
		s.Reader.Query = ""
		if s.ReaderView != nil && s.OnReaderMode != nil {
			s.OnReaderMode(a.Mode)
		} else {
			navigate("/feed")
			s.RefreshReader(a.Mode, false)
		}
		return "Showing " + a.Mode + ".", nil
	}}, runtime.PageAction{Tool: domain.PageTool{Name: "search", Risk: domain.PageRead, Description: "Find stories in this reading list. Empty query clears search.", Parameters: runtime.Schema([]string{"query"}, map[string]any{"query": runtime.Str("Topic or text")})}, Run: func(raw json.RawMessage) (string, error) {
		var a struct{ Query string }
		if err := runtime.Args(raw, &a); err != nil {
			return "", err
		}
		s.Reader.Query = a.Query
		if s.ReaderView != nil && s.OnReaderSearch != nil {
			s.OnReaderSearch(a.Query)
		} else {
			navigate("/feed")
			s.RefreshReader(s.Reader.Mode, false)
		}
		return "Searched.", nil
	}})
	if current != "" {
		p := s.Surfaces
		d.Actions = append(d.Actions, runtime.PageAction{Tool: domain.PageTool{Name: "reply", Risk: domain.PageWrite, Description: "Discuss the article without starting work.", Parameters: runtime.Schema([]string{"text"}, map[string]any{"text": runtime.Str("Comment")})}, Work: func(raw json.RawMessage) (string, error) {
			var a struct{ Text string }
			if err := runtime.Args(raw, &a); err != nil {
				return "", err
			}
			if p == nil {
				return "", editorial.ErrUnavailable
			}
			return "Replied.", s.Discuss(runtime.PostTarget(current), runtime.Discussion{Text: a.Text})
		}})
	}
	return d
}
