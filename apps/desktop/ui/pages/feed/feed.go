// Package feed renders illustrated articles and their reader discussions.
package feed

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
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
	starts        map[string]time.Time
	epoch         uint64
	sent          map[string]bool
	requests      map[string]string
	focus         string
	drafts        map[string]string
	draft, parent string
	settings      bool
	instructions  string
}

var arrowDown, _ = icons.Named("arrow-down")

func label(s *runtime.Store, key string) string { return s.Copy().Text(copy.Key("reader." + key)) }

func displayTracking(s *runtime.Store, latin float32) float32 {
	if s.Copy().Zh() {
		return 0
	}
	return latin
}

func displayLeading(s *runtime.Store, latin, zh float32) float32 {
	if s.Copy().Zh() {
		return zh
	}
	return latin
}

func pickWeight(on bool) int {
	if on {
		return 500
	}
	return 400
}

func action(c *ui.Context, t theme.Tokens, text string, on bool, fn func()) {
	color := t.Muted
	if on {
		color = t.Text
	}
	b := ui.ButtonBase(c).Label(text).Height(28).PaddingX(8).Radius(theme.RadiusMD).Center().Cursor(ui.CursorPointer).OnClick(fn)
	switch {
	case on:
		b.Background(t.FlatHover)
	case b.Hovered():
		b.Background(t.FlatFace)
		color = t.Text
	}
	b.Children(func() { ui.Text(c, text).FontSize(theme.Body).FontWeight(pickWeight(on)).TextColor(color).SingleLine() })
}

func primaryAction(c *ui.Context, t theme.Tokens, text string, fn func()) {
	b := ui.ButtonBase(c).Label(text).Height(32).PaddingX(14).Radius(theme.RadiusPill).Center().Cursor(ui.CursorPointer).Background(t.Text).OnClick(fn)
	if b.Hovered() {
		b.Opacity(0.88)
	}
	b.Children(func() { ui.Text(c, text).FontSize(theme.Body).FontWeight(500).TextColor(t.Canvas).SingleLine() })
}

func tab(c *ui.Context, t theme.Tokens, text string, on bool, height float32, fn func()) {
	color := t.Muted
	if on {
		color = t.Text
	}
	b := ui.ButtonBase(c).Label(text).Height(height).PaddingX(2).Cursor(ui.CursorPointer).OnClick(fn)
	if b.Hovered() && !on {
		color = t.Text
	}
	b.Children(func() {
		ui.Column(c).FillHeight().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Text(c, text).FontSize(theme.Body).FontWeight(pickWeight(on)).TextColor(color).SingleLine()
		})
		if on {
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(2).Background(t.Text)
		}
	})
}

func control(c *ui.Context, t theme.Tokens, icon *ui.SVG, text, accessLabel, count string, on bool, fn func()) {
	color := t.Muted
	if on {
		color = t.Text
	}
	if accessLabel == "" {
		accessLabel = text
	}
	b := ui.ButtonBase(c).Label(accessLabel).Height(28).PaddingX(7).Radius(theme.RadiusMD).Center().Cursor(ui.CursorPointer).OnClick(fn)
	switch {
	case on:
		b.Background(t.FlatHover)
	case b.Hovered():
		b.Background(t.FlatFace)
		color = t.Text
	}
	b.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
			if icon != nil {
				ui.Icon(c, icon).Size(14, 14).TextColor(color)
			}
			ui.Text(c, text).FontSize(theme.Caption + 0.5).FontWeight(pickWeight(on)).TextColor(color).SingleLine()
			if count != "" {
				ui.Text(c, count).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(color).FontFeatures("tnum").SingleLine()
			}
		})
	})
}

func byline(c *ui.Context, t theme.Tokens, s *runtime.Store, author string, at time.Time) {
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, author).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted).SingleLine()
		ui.Text(c, "·").FontSize(theme.Caption + 0.5).TextColor(t.Faint).SingleLine()
		ui.Text(c, kit.Since(s.Copy(), at)).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum").SingleLine()
	})
}

func storyImage(c *ui.Context, t theme.Tokens, img ui.ImageSource, w, h float32, alt string, onClick func()) {
	edge := t.Text.Alpha(0.10)
	frame := ui.ButtonBase(c).Size(w, h).Shrink(0).Radius(theme.RadiusControl).Clip().Background(t.Subtle).Label(alt)
	if onClick != nil {
		frame.Cursor(ui.CursorPointer).OnClick(onClick)
	}
	frame.Children(func() {
		ui.Image(c, img).Fill().Fit(ui.Contain).AccessHidden(true)
		overlay := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(theme.RadiusControl).Border(1, edge).AccessHidden(true)
		if t.Dark {
			overlay.Background(t.Scrim.Alpha(0.12))
		}
	})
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
	ui.Row(c).AlignItems(ui.Center).Gap(4).Margin(2, 0, 0, -7).Children(func() {
		for _, opt := range []struct {
			key   string
			icon  *ui.SVG
			value int
			on    bool
		}{
			{"like", icons.ArrowUp, 1, item.Feedback.Vote == 1},
			{"dislike", arrowDown, -1, item.Feedback.Vote == -1},
			{"save", icons.Bookmark, 0, item.Feedback.Saved},
		} {
			text := label(s, opt.key)
			control(c, t, opt.icon, text, text, "", opt.on, func() {
				go func() {
					if err := vote(s, item, opt.value, opt.value == 0); err != nil {
						failed(s)
					}
				}()
			})
		}
		commentLabel := label(s, "comments")
		count := fmt.Sprintf("%d", item.Comments)
		control(c, t, icons.MessageCircle, commentLabel, commentLabel+" "+count, count, false, selectStory)
	})
}

func Render(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State, navigate func(string), focus runtime.SurfaceTarget, width float32) {
	top := max(theme.TitleBar, c.TitleBar().Height)
	if s.ReaderView != nil {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).FillWidth().Height(top).PaddingStart(theme.Gutter).PaddingEnd(theme.DockReserve).DragWindow()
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
		ui.Row(c).FillWidth().Height(top).DragWindow().AlignItems(ui.Center).PaddingStart(theme.Gutter).PaddingEnd(theme.DockReserve).Gap(20).Children(func() {
			ui.Text(c, label(s, "title")).Font(theme.DisplayFont).FontWeight(400).FontSize(theme.Title + 4).LetterSpacing(displayTracking(s, -0.02)).TextColor(t.Text).SingleLine()
			ui.Row(c).FillHeight().AlignItems(ui.Center).Gap(18).Children(func() {
				for _, mode := range []string{"for-you", "latest", "discussions", "saved"} {
					tab(c, t, label(s, mode), mode == r.Mode, top, func() { navigate("/feed"); st.settings = false; s.RefreshReader(mode, false) })
				}
			})
			ui.Box(c).Grow(1)
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				if s.OnEditFeed != nil {
					kit.Ghost(c, t, icons.Pencil, label(s, "edit")).OnClick(func() { s.OnEditFeed("") })
				}
				kit.Ghost(c, t, icons.SlidersHorizontal, label(s, "controls")).OnClick(func() {
					st.settings = !st.settings
					st.instructions = r.Page.Profile.Instructions
				})
				kit.Ghost(c, t, icons.RefreshCw, s.Copy().Text(copy.FeedRefresh)).OnClick(func() { s.RefreshReader(r.Mode, false) })
			})
		})
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
		if st.epoch != s.ReadEpoch || st.settings || r.Open != "" {
			st.starts = nil
			st.epoch = s.ReadEpoch
		}
		scroll := ui.Scroll(c.Key("reading" + st.focus + r.Mode)).FillWidth().Grow(1).PaddingX(theme.Gutter)
		scroll.Children(func() {
			streamW := min(float32(920), max(240, width-2*theme.Gutter))
			ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(0, 0, 40, 0).Children(func() {
				if r.Incoming || r.Stale {
					ui.Row(c).FillWidth().MaxWidth(920).Padding(12, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
						if r.Incoming {
							action(c, t, label(s, "fresh"), true, func() { s.RefreshReader(r.Mode, false) })
						}
						if r.Stale {
							action(c, t, label(s, "failed"), false, func() { s.RefreshReader(r.Mode, false) })
						}
					})
				}
				if st.settings {
					ui.Column(c).FillWidth().Padding(24, 0, 0, 0).AlignItems(ui.Center).Children(func() {
						preferences(c, t, s, st)
					})
					return
				}
				if r.Open != "" {
					ui.Column(c).FillWidth().MaxWidth(680).Padding(16, 0, 0, 0).Gap(8).Children(func() {
						b := ui.ButtonBase(c).Label(label(s, "back")).Height(28).PaddingX(8).Margin(0, 0, 0, -8).Radius(theme.RadiusMD).
							AlignSelf(ui.Start).Cursor(ui.CursorPointer).OnClick(func() { navigate("/feed") })
						color := t.Muted
						if b.Hovered() {
							b.Background(t.FlatFace)
							color = t.Text
						}
						b.Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
								ui.Icon(c, icons.ArrowLeft).Size(14, 14).TextColor(color)
								ui.Text(c, label(s, "back")).FontSize(theme.Body).TextColor(color).SingleLine()
							})
						})
						if r.Article != nil {
							article(c, t, s, st, *r.Article, min(680, streamW))
						}
					})
					return
				}
				if len(r.Page.Stories) == 0 && !r.Loading {
					next := ""
					if r.Mode == "for-you" && strings.TrimSpace(r.Query) == "" && len(r.Page.Profile.Sources) == 0 {
						next = label(s, "setup")
					}
					ui.Column(c).FillWidth().MaxWidth(420).PaddingY(48).AlignItems(ui.Center).Children(func() {
						kit.EmptyNote(c, t, label(s, "empty"), next).AlignItems(ui.Center)
					})
					return
				}
				visible := map[string]time.Time{}
				if st.sent == nil {
					st.sent = map[string]bool{}
				}
				var receipts []string
				ui.Column(c).FillWidth().MaxWidth(920).Children(func() {
					for i, item := range r.Page.Stories {
						img := kit.DataImage(item.Preview.Small, 200000)
						if img == nil {
							continue
						}
						w, h := float32(172), float32(129)
						size := float32(19)
						track := float32(-0.015)
						leading := displayLeading(s, 1.22, 1.34)
						padY := float32(20)
						gap := float32(24)
						if width < 790 {
							w, h = 112, 84
							size = 17
						}
						if i == 0 {
							w = min(460, max(204, streamW*.46))
							h = w * 9 / 16
							size = 28
							if width < 790 {
								size = 23
							}
							track = -0.02
							leading = displayLeading(s, 1.16, 1.32)
							padY = 24
							gap = 28
						}
						selectStory := func() { navigate("/feed/" + item.ID) }
						row := ui.Row(c.Key(item.ID)).FillWidth().PaddingY(padY).Gap(gap).AlignItems(ui.Start)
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
							storyImage(c, t, img, w, h, item.Preview.Alt, selectStory)
							ui.Column(c).Grow(1).Gap(8).Children(func() {
								byline(c, t, s, item.Author, item.At)
								ui.Text(c, item.Title).Font(theme.DisplayFont).FontWeight(400).FontSize(size).
									LetterSpacing(displayTracking(s, track)).LineHeight(leading).
									TextColor(t.Text).Cursor(ui.CursorPointer).OnClick(selectStory)
								ui.Text(c, item.Summary).FontSize(theme.Body + 0.5).TextColor(t.Muted).LineHeight(displayLeading(s, 1.5, 1.65))
								controls(c, t, s, item, selectStory)
							})
						})
						if i < len(r.Page.Stories)-1 {
							ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
						}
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
						ui.Row(c).FillWidth().Padding(20, 0, 0, 0).Justify(ui.Center).Children(func() {
							action(c, t, label(s, "more"), false, func() { s.RefreshReader(r.Mode, true) })
						})
					}
				})
			})
		})
	})
}

func saveProfile(s *runtime.Store, st *State, next editorial.Profile) {
	p, ok := s.Surfaces.(runtime.ReaderProvider)
	if !ok {
		return
	}
	go func() {
		saved, err := p.Preferences(next, false)
		if err != nil {
			failed(s)
			return
		}
		s.Apply(func() {
			s.Reader.Page.Profile = saved
			if next.Action == "undo" {
				st.instructions = saved.Instructions
				return
			}
			st.settings = false
			s.RefreshReader("for-you", false)
		})
	}()
}

func preferences(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State) {
	if c.Shortcut(0, ui.KeyEscape) {
		st.settings = false
	}
	pill := func(text string, primary bool, fn func()) {
		b := ui.ButtonBase(c).Label(text).Height(40).PaddingX(18).Radius(theme.RadiusPill).
			Center().Cursor(ui.CursorPointer).OnClick(fn)
		fg := t.Muted
		if primary {
			b.Background(t.Text)
			fg = t.Canvas
			if b.Hovered() {
				b.Opacity(0.88)
			}
		} else if b.Hovered() {
			b.Background(t.FlatFace)
			fg = t.Text
		}
		b.Children(func() {
			ui.Text(c, text).FontSize(theme.Body).FontWeight(500).TextColor(fg).SingleLine()
		})
	}
	profile := s.Reader.Page.Profile
	panel := sunbeam.Panel(c.Key("feed-prefs"), func() {
		// sunbeam.Panel adds SpaceTileInset (8); 14×16×12×16 yields 22×24×20 total.
		ui.Column(c).FillWidth().Padding(14, 16, 12, 16).Gap(14).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, label(s, "controls")).FontWeight(600).FontSize(theme.Heading + 1).
					TextColor(t.Text)
				kit.Hint(c, t, label(s, "prefsHint"))
			})
			// Wrap TextAreaBase so the neutral focus border is never overwritten by MyGo's Accent inputBorder.
			well := ui.Column(c).FillWidth().Radius(12).Background(t.FlatFace)
			border := ui.Transparent
			if well.FocusWithin() {
				border = t.Border.Mix(t.Text, 0.22)
			}
			well.Border(1, border).Children(func() {
				ui.TextAreaBase(c, &st.instructions).Lines(8, 16).MinHeight(200).FillWidth().
					Padding(14, 16).Background(ui.Transparent).Border(0, ui.Transparent).
					FontSize(theme.Body + 1.5).TextColor(t.Text).PlaceholderColor(t.Faint).
					Placeholder(label(s, "prefsPlaceholder")).Label(label(s, "controls")).
					FocusRing(false)
			})
			if profile.Paused {
				ui.Text(c, label(s, "paused")).FontSize(theme.Caption + 0.5).TextColor(t.Muted).LineHeight(displayLeading(s, 1.45, 1.6))
			}
			ui.Row(c).FillWidth().Padding(4, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
				if len(profile.History) > 0 {
					pill(label(s, "undo"), false, func() {
						next := profile
						next.Action = "undo"
						saveProfile(s, st, next)
					})
				}
				ui.Box(c).Grow(1)
				pill(label(s, "cancel"), false, func() { st.settings = false })
				pill(label(s, "apply"), true, func() {
					// Preserve all deterministic profile fields untouched; update only natural-language instructions.
					next := profile
					next.Action = ""
					next.Instructions = st.instructions
					saveProfile(s, st, next)
				})
			})
		})
	})
	panel.FillWidth().MaxWidth(480)
}

func article(c *ui.Context, t theme.Tokens, s *runtime.Store, st *State, d runtime.SurfaceDetail, mediaW float32) {
	ui.Column(c).FillWidth().Gap(16).PaddingY(12).Children(func() {
		ui.Text(c, d.Headline).Font(theme.DisplayFont).FontWeight(400).FontSize(theme.Display).
			LetterSpacing(displayTracking(s, -0.02)).LineHeight(displayLeading(s, 1.16, 1.3)).TextColor(t.Text)
		for _, story := range s.Reader.Page.Stories {
			if story.ID == d.ID {
				byline(c, t, s, story.Author, story.At)
				if src := kit.DataImage(story.Preview.Small, 200000); src != nil {
					storyImage(c, t, src, mediaW, min(360, mediaW*9/16), story.Preview.Alt, nil)
				}
				controls(c, t, s, story, func() {})
			}
		}
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
		ui.Column(c).FillWidth().Gap(14).Children(func() {
			for _, b := range d.Document.Blocks {
				if b.Tag != "headline" {
					ui.Text(c, b.PlainText()).FontSize(theme.Heading).TextColor(t.Text).LineHeight(displayLeading(s, 1.62, 1.75))
				}
			}
		})
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline).Margin(16, 0, 0, 0)
		var count int
		for _, th := range d.Comments.Threads {
			count += len(th.Comments)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, label(s, "comments")).FontSize(theme.Body).FontWeight(500).TextColor(t.Text)
			ui.Text(c, "·").FontSize(theme.Body).TextColor(t.Faint)
			ui.Text(c, fmt.Sprintf("%d", count)).Font(theme.MonoFont).FontSize(theme.Caption + 0.5).TextColor(t.Muted).FontFeatures("tnum")
		})
		for _, th := range d.Comments.Threads {
			for _, comment := range th.Comments {
				ui.Column(c).FillWidth().Gap(4).PaddingY(8).Children(func() {
					ui.Text(c, comment.Text).FontSize(theme.Body + 1).TextColor(t.Text).LineHeight(displayLeading(s, 1.55, 1.68))
					ui.Row(c).Margin(0, 0, 0, -8).Children(func() {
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
					})
				})
				ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
			}
		}
		ui.TextInput(c, &st.draft).Placeholder(label(s, "draft")).FillWidth().Height(38).TextColor(t.Text)
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			for _, key := range []string{"send", "delegate"} {
				submit := func() {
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
				}
				if key == "send" {
					primaryAction(c, t, label(s, key), submit)
				} else {
					action(c, t, label(s, key), false, submit)
				}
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
