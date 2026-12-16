package computer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/protocol"
)

type textDriver struct{ *desktop }

func editor() *textDriver {
	d := &textDriver{fixture()}
	it := &d.w.Items[0]
	it.Role, it.Focused, it.RangeEditable = "AXTextArea", true, true
	it.Value = "项目 🍵\nCount 20\nNext"
	return d
}

func (d *textDriver) Invoke(ctx context.Context, w Window, p step) error {
	if p.Op == "replace" {
		field := &d.w.Items[0]
		field.Value = strings.Replace(field.Value, p.Old, p.Text, 1)
	}
	return d.desktop.Invoke(ctx, w, p)
}

func TestSpanBoundaries(t *testing.T) {
	change := step{Op: "replace", Target: 1, Old: "20", Text: "25"}
	for name, alter := range map[string]func(*Item, *step){
		"capability":       func(f *Item, _ *step) { f.RangeEditable = false },
		"read only":        func(f *Item, _ *step) { f.ReadOnly = true },
		"truncated":        func(f *Item, _ *step) { f.Truncated = true },
		"insert only":      func(f *Item, _ *step) { f.InsertOnly = true },
		"wrong role":       func(f *Item, _ *step) { f.Role = "AXTextField" },
		"unfocused":        func(f *Item, _ *step) { f.Focused = false },
		"different target": func(_ *Item, p *step) { p.Target = 2 },
		"no change":        func(_ *Item, p *step) { p.Text = p.Old },
		"missing":          func(_ *Item, p *step) { p.Old = "19" },
		"ambiguous":        func(f *Item, _ *step) { f.Value += "20" },
		"overlap":          func(f *Item, p *step) { f.Value += "aaa"; p.Old = "aa" },
		"cross line":       func(_ *Item, p *step) { p.Old = "20\nNext" },
		"new line":         func(_ *Item, p *step) { p.Text = "25\n" },
		"format":           func(f *Item, _ *step) { f.Value += "\u202E" },
		"length":           func(f *Item, _ *step) { f.Value += strings.Repeat("x", 120) },
		"grows past limit": func(_ *Item, p *step) { p.Text = strings.Repeat("x", 120) },
	} {
		t.Run(name, func(t *testing.T) {
			w, p := editor().w, change
			alter(&w.Items[0], &p)
			if _, ok := proposal(w, p); ok {
				t.Fatal("allowed unsafe edit")
			}
		})
	}
	w := editor().w
	if r, ok := proposal(w, change); !ok || r.Detail != "项目 🍵\nCount 25\nNext" {
		t.Fatal(r)
	}
	args := arguments(w, change, "private")
	if args[2] != "input.typeText" || !slices.Equal(args[len(args)-2:], []string{"--", "25"}) || strings.Contains(strings.Join(args, " "), "Count") {
		t.Fatal(args)
	}
}

func TestNoTypingWithoutSelection(t *testing.T) {
	w := editor().w
	p := step{Op: "replace", Target: 1, Old: "20", Text: "25"}
	path := filepath.Join(t.TempDir(), "auv")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ntouch \"$0.invoked\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := AUV{Path: path}
	check := func() {
		t.Helper()
		if d.Invoke(t.Context(), w, p) == nil {
			t.Fatal("unconfirmed selection accepted")
		}
		if _, err := os.Stat(path + ".invoked"); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("AUV reached")
		}
	}
	check()
	d.SelectText = func(context.Context, Window, Item, string) error { return errors.New("denied") }
	check()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.SelectText = func(_ context.Context, _ Window, field Item, old string) error {
		if field.Value != w.Items[0].Value || old != p.Old {
			t.Fatal("wrong selection")
		}
		cancel()
		return nil
	}
	if d.Invoke(ctx, w, p) == nil {
		t.Fatal("cancellation ignored")
	}
	if _, err := os.Stat(path + ".invoked"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("AUV reached after cancellation")
	}
}

func TestShortLivedEditLocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := editor()
		var reviews []string
		s := Session{Driver: d, Review: func(_ context.Context, r Review) bool {
			reviews = append(reviews, r.Detail)
			return r.Op == "replace"
		}}
		s.Start(false)
		defer s.Stop()
		observe := func() Result { return s.Step(t.Context(), step{Op: "observe"}) }
		r := observe()
		r = s.Step(t.Context(), step{Op: "replace", Frame: r.Frame, Old: "20", Text: "25"})
		if r.Status != "edit_verified" || r.Items[0].LastEditLine != 2 || s.window.Items[0].LastEditLine != 0 {
			t.Fatal(r)
		}
		if out := s.Step(t.Context(), step{Op: "key", Frame: r.Frame, Key: "save"}); !strings.HasPrefix(out.Status, "declined") {
			t.Fatal(out)
		}
		r = observe()
		if r.Items[0].LastEditLine != 2 || d.actions != 1 {
			t.Fatal(r)
		}
		r = s.Step(t.Context(), step{Op: "replace", Frame: r.Frame, Old: "25", Text: "26"})
		if r.Status != "edit_verified" || !slices.Equal(reviews, []string{"Count 20 → Count 25", "cmd + s", "Count 25 → Count 26"}) {
			t.Fatal(r, reviews)
		}
		time.Sleep(time.Minute + time.Second)
		if observe().Items[0].LastEditLine != 0 {
			t.Fatal("stale location")
		}
	})
}

func TestEditLocationInvalidation(t *testing.T) {
	for name, alter := range map[string]func(*Window){
		"other app":     func(w *Window) { w.App = "another" },
		"other window":  func(w *Window) { w.ID++ },
		"other tab":     func(w *Window) { w.Title = "other" },
		"changed value": func(w *Window) { w.Items[0].Value += "x" },
		"other field":   func(w *Window) { w.Items[0].X++ },
		"lost focus":    func(w *Window) { w.Items[0].Focused = false },
		"extra focus":   func(w *Window) { w.Items[1].Focused = true },
		"protected":     func(w *Window) { w.NoPreview = true },
	} {
		t.Run(name, func(t *testing.T) {
			d := editor()
			w, _ := d.Read(t.Context())
			e := editLocation{line: 2, at: time.Now(), lease: 3}
			w.Items[0].ID++
			if !e.visible(d.w, w, 3) || e.visible(d.w, w, 5) {
				t.Fatal("incorrect lease or transient ID")
			}
			alter(&w)
			if e.visible(d.w, w, 3) {
				t.Fatal("reused stale edit")
			}
		})
	}
}

func TestUndoMatchesOnlyOneVerifiedReplacement(t *testing.T) {
	p := step{Op: "replace", Old: "Count 20", Text: "Amount 25"}
	d := editor()
	e := rememberEdit(d.w.Items[0], p, 7)
	document := func(line string) Window {
		w, _ := d.Read(t.Context())
		w.Items[0].Value = strings.Replace(w.Items[0].Value, p.Old, line, 1)
		return w
	}
	w := document(p.Text)
	damaged := document("Amount")
	damaged.Items[0].Value += "!"
	for _, bad := range []Window{document("Wrong"), document("25"), w, damaged} {
		if next, note := e.undo(w, bad, 7); next.line != 0 || note != "" {
			t.Fatal(note)
		}
	}
	if _, note := e.undo(w, d.w, 8); note != "" {
		t.Fatal("changed lease")
	}
	original := e
	for _, partial := range []string{"Amount", ""} {
		next := document(partial)
		var note string
		e, note = e.undo(w, next, 7)
		if e.line != 2 || !strings.Contains(note, "only part") {
			t.Fatal(note)
		}
		w = next
	}
	if e, note := e.undo(w, d.w, 7); e.line != 0 || note != protocol.EditRestored {
		t.Fatal(note)
	}
	if e, note := original.undo(document(p.Text), d.w, 7); e.line != 0 || note != protocol.EditRestored {
		t.Fatal(note)
	}
}

func TestUndoSelectionMatchesRestoredRangeOnly(t *testing.T) {
	d := editor()
	p := step{Op: "replace", Old: "Count 20", Text: "Amount 25"}
	e := rememberEdit(d.w.Items[0], p, 3)
	partial, _ := d.Read(t.Context())
	partial.Items[0].Value = strings.Replace(partial.Items[0].Value, p.Old, "", 1)
	e.end = e.start
	for _, sel := range []string{p.Old, "Next", "Count"} {
		after, _ := d.Read(t.Context())
		after.Items[0].SelectedText = sel
		after.Items[0].SelectionStyle = "normal"
		_, note := e.undo(partial, after, 3)
		if (note == protocol.EditRestored) != (sel == p.Old) {
			t.Fatal(sel, note)
		}
		if e.visible(d.w, after, 3) {
			t.Fatal("selection changed during review")
		}
		after.Items[0].Value += "!"
		if _, note := e.undo(partial, after, 3); note != "" {
			t.Fatal("accepted changed suffix")
		}
	}
}

func TestUndoContinuationChecksBeforeAndAfterReview(t *testing.T) {
	for _, mode := range []string{"missing", "expired", "refuse", "takeover", "cancel", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := editor()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				reviews := 0
				s := Session{Driver: d, Review: func(context.Context, Review) bool {
					reviews++
					switch mode {
					case "expired":
						time.Sleep(2 * time.Second)
					case "refuse":
						return false
					case "takeover":
						d.w.Items[0].Focused = false
					case "cancel":
						cancel()
					}
					return true
				}}
				s.Start(false)
				defer s.Stop()
				r := s.Step(ctx, step{Op: "observe"})
				s.edit = rememberEdit(d.w.Items[0], step{Old: "Count 20", Text: "Amount 25"}, 0)
				s.edit.partial = mode != "missing"
				if mode == "expired" {
					s.edit.at = time.Now().Add(-59 * time.Second)
				}
				s.Step(ctx, step{Op: "key", Key: "undo", ContinueUndo: true, Frame: r.Frame})
				if (d.actions == 1) != (mode == "unchanged") || (reviews == 1) != (mode != "missing") {
					t.Fatal(mode, reviews, d.actions)
				}
			})
		})
	}
}

func TestSharedDocumentBounds(t *testing.T) {
	prefix := strings.Repeat(strings.Repeat("a", 63)+"\n", 15)
	doc := prefix + strings.Repeat("包", 62) + "🍵"
	if !protocol.ValidEditorDocument(doc) || protocol.ValidEditorDocument(doc+"x") || protocol.ValidEditorDocument(prefix+strings.Repeat("🍵", 33)) ||
		protocol.ValidEditorDocument("top\n"+strings.Repeat("a", 121)) || protocol.ValidEditorDocument(prefix+"\u2028") || protocol.ValidEditorDocument(prefix+"\t") {
		t.Fatal("wrong character limit")
	}
	w := editor().w
	w.Items[0].Value = doc
	if _, ok := proposal(w, step{Op: "replace", Old: "🍵", Text: "abc"}); ok {
		t.Fatal("edit exceeds document bound")
	}
}

func TestLargerEditorNeedsCurrentSharing(t *testing.T) {
	for _, state := range []string{"allowed", "not-live", "off", "protected", "revoked", "restarted", "during-review", "changed", "multi-focus", "selected"} {
		t.Run(state, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := editor()
				f := &d.w.Items[0]
				f.Value = strings.Repeat("Notes and dates\n", 18) + f.Value
				old := f.Value
				f.SelectedText = "Count"
				if state == "selected" {
					f.SelectedText = f.Value
				}
				if state == "multi-focus" {
					d.w.Items[1].Focused = true
				}
				d.w.NoPreview = state == "protected"
				lease := uint64(1)
				if state == "off" {
					lease = 0
				}
				reviews := 0
				s := Session{Driver: d, Sharing: func() uint64 { return lease }, Review: func(_ context.Context, r Review) bool {
					reviews++
					if r.Detail != "Count 20 → Count 25" {
						t.Fatal("unexpected review", r.Detail)
					}
					if state == "during-review" {
						lease += 2
					}
					if state == "changed" {
						f.Value = "X" + f.Value[1:]
					}
					return true
				}}
				s.Start(state != "not-live")
				defer s.Stop()
				view := s.Step(t.Context(), step{Op: "observe"})
				x := view.Items[0]
				hidden := state == "off" || state == "not-live" || state == "protected" || state == "multi-focus" || state == "selected"
				if hidden && (x.Value != "" || x.SelectedText != "" || !x.Truncated || x.RangeEditable || x.Empty) || !hidden && x.Value != old || f.Value != old {
					t.Fatal("wrong projection", x)
				}
				if state == "revoked" {
					lease++
				}
				if state == "restarted" {
					lease += 2
				}
				out := s.Step(t.Context(), step{Op: "replace", Frame: view.Frame, Old: "20", Text: "25"})
				if state == "allowed" {
					if out.Status != "edit_verified" || reviews != 1 || d.actions != 1 || out.Items[0].Value != strings.Replace(old, "20", "25", 1) {
						t.Fatal(out.Status, reviews, d.actions)
					}
				} else if d.actions != 0 || reviews != 0 && state != "during-review" && state != "changed" {
					t.Fatal("unsafe edit", out.Status, reviews, d.actions)
				}
			})
		})
	}
}
