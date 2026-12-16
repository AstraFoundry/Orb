package computer

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"orb.local/core/protocol"
)

type selectionDriver struct {
	*textDriver
	skip string
	seen string
}

func selectable() *selectionDriver {
	d := &selectionDriver{textDriver: editor()}
	f, b := &d.w.Items[0], &d.w.Items[1]
	f.Value, f.InsertOnly = "Review before Friday.", true
	b.Role, b.Label, b.Value = "AXCheckBox", "Bold", "off"
	return d
}

func (d *selectionDriver) Invoke(ctx context.Context, w Window, p step) error {
	d.actions++
	if p.Op == "click" {
		d.seen = focusedField(w).SelectedText
	}
	if p.Op != d.skip {
		switch p.Op {
		case "select_text":
			d.w.Items[0].SelectedText = p.Old
		case "click":
			d.w.Items[1].Value = "on"
		}
	}
	return ctx.Err()
}

func TestSelectionOnly(t *testing.T) {
	w := selectable().w
	p := step{Op: "select_text", Target: 1, Old: "Friday"}
	if r, ok := proposal(w, p); !ok || r.Detail != p.Old {
		t.Fatal(r)
	}
	if _, ok := proposal(w, step{Op: "replace", Old: p.Old, Text: "Tuesday"}); ok {
		t.Fatal("paragraph replacement allowed")
	}
	for name, alter := range map[string]func(*Item, *step){
		"write":     func(_ *Item, p *step) { p.Text = "something else" },
		"missing":   func(_ *Item, p *step) { p.Old = "Tuesday" },
		"ambiguous": func(f *Item, _ *step) { f.Value += " Friday" },
		"truncated": func(f *Item, _ *step) { f.Truncated = true },
		"no focus":  func(f *Item, _ *step) { f.Focused = false },
		"no range":  func(f *Item, _ *step) { f.RangeEditable = false },
		"read only": func(f *Item, _ *step) { f.ReadOnly = true },
	} {
		bad, cmd := selectable().w, p
		alter(&bad.Items[0], &cmd)
		if _, ok := proposal(bad, cmd); ok {
			t.Error(name)
		}
	}
	called := 0
	a := AUV{Path: filepath.Join(t.TempDir(), "no-keyboard"), SelectText: func(_ context.Context, _ Window, field Item, old string) error {
		called++
		if old != "Friday" || field != w.Items[0] {
			t.Fatal("wrong selection")
		}
		return nil
	}}
	if err := a.Invoke(t.Context(), w, p); err != nil || called != 1 {
		t.Fatal(err, called)
	}
}

func TestReviewedSelectionAndToggle(t *testing.T) {
	for _, skip := range []string{"select_text", "click", "none", "takeover", "mixed"} {
		t.Run(skip, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := selectable()
				d.skip = skip
				if skip == "mixed" {
					d.w.Items[1].Value = "mixed"
				}
				var approvals []string
				s := Session{Driver: d, Review: func(_ context.Context, r Review) bool {
					approvals = append(approvals, r.Detail)
					if skip == "takeover" && len(approvals) == 2 {
						d.w.Items[0].SelectedText = "Review"
					}
					return true
				}}
				s.Start(false)
				defer s.Stop()
				ctx := t.Context()
				r := s.Step(ctx, step{Op: "observe"})
				r = s.Step(ctx, step{Op: "select_text", Old: "Friday", Target: 1, Frame: r.Frame})
				if skip == "select_text" {
					if !strings.HasPrefix(r.Status, "selection_unverified") || r.Frame != "" || d.actions != 1 {
						t.Fatal(r)
					}
					return
				}
				if len(r.Items) != 2 || r.Items[0].SelectedText != "Friday" || r.Frame == "" {
					t.Fatal(r)
				}
				r = s.Step(ctx, step{Op: "observe", Query: "Bold"})
				if len(r.Items) != 1 {
					t.Fatal(r)
				}
				r = s.Step(ctx, step{Op: "click", Target: 1, Frame: r.Frame})
				if skip == "mixed" {
					if !strings.HasPrefix(r.Status, "toggle_unverified") || d.actions != 1 || len(approvals) != 1 {
						t.Fatal(r)
					}
					return
				}
				if !slices.Equal(approvals, []string{"Friday", "Bold · Friday"}) {
					t.Fatal(approvals)
				}
				if skip == "takeover" {
					if !strings.HasPrefix(r.Status, "user_takeover") || d.actions != 1 {
						t.Fatal(r)
					}
					return
				}
				if d.seen != "Friday" || d.actions != 2 {
					t.Fatal(d.seen, d.actions)
				}
				if skip == "click" {
					if !strings.HasPrefix(r.Status, "toggle_unverified") || r.Frame != "" {
						t.Fatal(r)
					}
				} else if r.Status != protocol.SelectionSwitched || r.Frame == "" {
					t.Fatal(r)
				}
			})
		})
	}
}

func TestToolbarAfterSelection(t *testing.T) {
	items := make([]Item, 90)
	for i := range items {
		items[i] = Item{ID: i + 1, Role: "AXButton"}
	}
	items[0] = selectable().w.Items[0]
	items[0].SelectedText = "Friday"
	for i := 64; i < len(items); i++ {
		items[i].Role = "AXToggleButton"
		items[i].Y = i - 20
	}
	items[89].Label = "Nearest"
	visible := visibleItems(items)
	if len(visible) != 64 || visible[63].Label != "Nearest" || visible[63].ID != 64 || items[89].ID != 90 {
		t.Fatal("lost nearby toggle or mutated source")
	}
}

func TestDocumentNavigationNeedsUniqueFocus(t *testing.T) {
	for key, dir := range map[string]string{"document_end": "down", "document_start": "up"} {
		p := step{Op: "key", Key: key}
		w := editor().w
		w.Items[0].Truncated = true
		w.Items[0].Value = ""
		r, ok := proposal(w, p)
		args := arguments(w, p, "private")
		if !ok || !protocol.NavigationKey(key) || r.Detail != "cmd + "+dir || !slices.Equal(args[len(args)-2:], []string{"cmd", dir}) {
			t.Fatal(r, args)
		}
		w.Items[0].Role = "AXTextField"
		if _, ok := proposal(w, p); ok {
			t.Fatal("non-document shortcut")
		}
		d := editor()
		d.w.Items[1].Focused = true
		s := Session{Driver: d, Review: func(context.Context, Review) bool { t.Fatal("ambiguous focus reached review"); return false }}
		s.Start(false)
		p.Frame = s.Step(t.Context(), step{Op: "observe", Query: "Subject"}).Frame
		if r := s.Step(t.Context(), p); !strings.HasPrefix(r.Status, "invalid_step") || d.actions != 0 {
			t.Fatal(r)
		}
		s.Stop()
	}
}

func TestReviewedScrollDistance(t *testing.T) {
	w := editor().w
	w.Items[0].Truncated = true
	w.Items[0].H = 100
	p := step{Op: "scroll_down", Target: 1, Pages: 4}
	r, ok := proposal(w, p)
	args := arguments(w, p, "private")
	if !ok || r.Detail != "Subject ×4" || ScrollDistance(w, p) != 300 || !strings.Contains(strings.Join(args, " "), "--dy 300 ") {
		t.Fatal(r, args)
	}
	p.Op = "scroll_up"
	if ScrollDistance(w, p) != -300 {
		t.Fatal("direction")
	}
	p.Pages = 0
	if ScrollDistance(w, p) != -75 {
		t.Fatal("default changed")
	}
	for _, p := range []step{{Op: "scroll_down", Target: 1, Pages: -1}, {Op: "scroll_up", Target: 1, Pages: 5}, {Op: "key", Key: "down", Pages: 2}, {Op: "click", Target: 2, Pages: 1}} {
		if _, ok := proposal(w, p); ok || ScrollDistance(w, p) != 0 {
			t.Fatal(p)
		}
	}
}

func TestMovementDuringReviewStopsJump(t *testing.T) {
	d := editor()
	d.w.Items[0].ScrollY = "10%"
	s := Session{Driver: d, Review: func(context.Context, Review) bool {
		d.w.Items[0].ScrollY = "20%"
		return true
	}}
	s.Start(false)
	defer s.Stop()
	view := s.Step(t.Context(), step{Op: "observe"})
	r := s.Step(t.Context(), step{Op: "key", Key: "document_end", Frame: view.Frame})
	if !strings.HasPrefix(r.Status, "user_takeover_or_screen_changed") || d.actions != 0 {
		t.Fatal(r)
	}
}

func TestPressedToggleCanShareEditorFocusOnReadback(t *testing.T) {
	d := selectable()
	d.w.Items[0].SelectedText = "Friday"
	d.w.Items[0].SelectionStyle = "weight:400"
	after, _ := d.Read(t.Context())
	after.Items[1].Focused = true
	after.Items[1].Value = "on"
	after.Items[0].SelectionStyle = "weight:600"
	if !switchedSelection(d.w, after, d.w.Items[1]) || !after.Items[1].Focused || selectionStyleChanged(d.w, after) {
		t.Fatal("unexpected focus handling")
	}
	after.Items = append(after.Items, Item{Role: "AXTextArea", Focused: true})
	if switchedSelection(d.w, after, d.w.Items[1]) {
		t.Fatal("second editor ignored")
	}
	after.Items = after.Items[:2]
	after.Items[1].Focused = false
	if !selectionStyleChanged(d.w, after) {
		t.Fatal("missing style feedback")
	}
	after.Items[0].SelectedText = "Review"
	if switchedSelection(d.w, after, d.w.Items[1]) || selectionStyleChanged(d.w, after) {
		t.Fatal("changed selection")
	}
	after.Items[0].SelectedText = "Friday"
	after.Items[0].SelectionStyle = ""
	if selectionStyleChanged(d.w, after) {
		t.Fatal("missing style counted as change")
	}
}

func TestSwitchEvidence(t *testing.T) {
	before := selectable().w
	button := before.Items[1]
	after := before
	after.Items = slices.Clone(before.Items)
	after.Items[1].ID = 7
	after.Items[1].Value = "on"
	if switchChange(before, after, button) != protocol.SwitchOn || switchChange(after, before, after.Items[1]) != protocol.SwitchOff {
		t.Fatal("missing transition")
	}
	for name, mutate := range map[string]func(*Window){
		"same":      func(w *Window) { w.Items[1].Value = "off" },
		"mixed":     func(w *Window) { w.Items[1].Value = "mixed" },
		"role":      func(w *Window) { w.Items[1].Role = "AXButton" },
		"hidden":    func(w *Window) { w.Items[1].VisualOnly = true },
		"window":    func(w *Window) { w.ID++ },
		"document":  func(w *Window) { w.Title = "other" },
		"moved":     func(w *Window) { w.Items[1].Y++ },
		"renamed":   func(w *Window) { w.Items[1].Label = "other" },
		"protected": func(w *Window) { w.NoPreview = true },
		"duplicate": func(w *Window) { w.Items = append(w.Items, w.Items[1]); w.Items[2].Y += 28 },
	} {
		changed := after
		changed.Items = slices.Clone(changed.Items)
		mutate(&changed)
		if switchChange(before, changed, button) != "" || switchChange(changed, before, after.Items[1]) != "" {
			t.Errorf("unreliable evidence %s", name)
		}
	}
}

func TestBareSwitchActionNeedsReview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := selectable()
		reviews := 0
		s := Session{Driver: d, Review: func(_ context.Context, r Review) bool { reviews++; return r.Op == "click" && r.Detail == "Bold" }}
		s.Start(false)
		defer s.Stop()
		frame := s.Step(t.Context(), step{Op: "observe"}).Frame
		result := s.Step(t.Context(), step{Op: "click", Target: 2, Frame: frame})
		if result.Status != protocol.SwitchOn || reviews != 1 || d.actions != 1 {
			t.Fatalf("%+v reviews=%d actions=%d", result, reviews, d.actions)
		}
	})
}
