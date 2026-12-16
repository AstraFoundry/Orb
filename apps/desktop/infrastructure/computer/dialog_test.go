package computer

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
)

func TestDialogCannotReceiveDocumentSave(t *testing.T) {
	for _, tc := range []struct {
		phase, prefix string
		reviews       int
	}{
		{"before", "invalid_step:", 0},
		{"observed", "screen_changed:", 0},
		{"approval", "user_takeover_or_screen_changed:", 1},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			d := fixture()
			d.w.Dialog = tc.phase == "before"
			reviews := 0
			s := Session{Driver: d, Review: func(context.Context, Review) bool {
				reviews++
				d.w.Dialog = true
				return true
			}}
			s.Start(false)
			defer s.Stop()
			r := s.Step(t.Context(), step{Op: "observe", Query: "Subject"})
			if r.Dialog != d.w.Dialog || len(r.Items) != 1 {
				t.Fatal(r)
			}
			if tc.phase == "observed" {
				d.w.Dialog = true
			}
			got := s.Step(t.Context(), step{Op: "key", Key: "save", Frame: r.Frame})
			if !strings.HasPrefix(got.Status, tc.prefix) || d.actions != 0 || reviews != tc.reviews {
				t.Fatal(got, reviews, d.actions)
			}
		})
	}
}

type sheetDriver struct{ *desktop }

func (d *sheetDriver) Invoke(ctx context.Context, w Window, p step) error {
	if p.Op == "click" {
		d.w.Dialog = !d.w.Dialog
	}
	return d.desktop.Invoke(ctx, w, p)
}

func TestSheetSharesWindowNumber(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &sheetDriver{fixture()}
		d.w.Items[1].Label = "Options"
		s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }}
		s.Start(false)
		defer s.Stop()
		view := s.Step(t.Context(), step{Op: "observe"})
		sheet := s.Step(t.Context(), step{Op: "click", Target: 2, Frame: view.Frame})
		if !sheet.Dialog || !strings.Contains(sheet.Status, "dialog opened") || sheet.Surface != view.Surface {
			t.Fatal(sheet)
		}
		back := s.Step(t.Context(), step{Op: "click", Target: 2, Frame: sheet.Frame})
		if back.Dialog || !strings.Contains(back.Status, "dialog closed") || back.Surface != view.Surface {
			t.Fatal(back)
		}
		s.Step(t.Context(), step{Op: "key", Key: "save", Frame: back.Frame})
		if d.actions != 3 {
			t.Fatal(d.actions)
		}
	})
}
