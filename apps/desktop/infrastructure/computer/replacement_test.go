package computer

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"

	"orb.local/core/protocol"
)

func TestReplacementKeepsUniqueWholeCharacters(t *testing.T) {
	for _, tc := range []struct{ doc, old, text, wantOld, wantNew string }{
		{"One\nTeam 12 seats", "Team 12 seats", "Team 30 seats", "12", "30"},
		{"Team 12 seats\nRow 12 seats", "Row 12 seats", "Row 30 seats", "w 12", "w 30"},
		{"Title\nPrice e\u0301", "Price e\u0301", "Price e\u0308", "e\u0301", "e\u0308"},
		{"Title\n手势👍🏻", "手势👍🏻", "手势👍🏿", "👍🏻", "👍🏿"},
		{"Title\nTotal 20", "20", "25", "0", "5"},
	} {
		p := step{Op: "replace", Old: tc.old, Text: tc.text, Frame: "observed", Target: 2}
		result := strings.Replace(tc.doc, p.Old, p.Text, 1)
		actual := narrowReplacement(Item{Value: tc.doc}, p, result)
		expected := p
		expected.Old, expected.Text = tc.wantOld, tc.wantNew
		if actual != expected {
			t.Errorf("%q got %+v", tc.doc, actual)
		}
		if got := narrowReplacement(Item{Value: tc.doc}, p, result+"!"); got != p {
			t.Fatal("changed approved output")
		}
	}
}

type spanCapture struct {
	*textDriver
	sent step
}

func (d *spanCapture) Invoke(ctx context.Context, w Window, p step) error {
	d.sent = p
	return d.textDriver.Invoke(ctx, w, p)
}

func TestShorterDispatchKeepsFullReview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &spanCapture{textDriver: editor()}
		reviews := 0
		s := Session{Driver: d, Review: func(_ context.Context, r Review) bool {
			reviews++
			return r.Detail == "Count 20 → Count 35"
		}}
		s.Start(false)
		defer s.Stop()
		r := s.Step(t.Context(), step{Op: "observe"})
		r = s.Step(t.Context(), step{Op: "replace", Target: 1, Old: "Count 20", Text: "Count 35", Frame: r.Frame})
		if reviews != 1 || d.actions != 1 || r.Status != "edit_verified" || d.sent.Old != "20" || d.sent.Text != "35" {
			t.Fatal(r.Status, d.sent)
		}
		if d.w.Items[0].Value != "项目 🍵\nCount 35\nNext" {
			t.Fatal(d.w.Items[0].Value)
		}
		got := s.edit
		if got.end-got.start != 2 || got.line != 2 {
			t.Fatal("wrong Undo interval")
		}
		partial, _ := d.Read(t.Context())
		partial.Items[0].Value = strings.Replace(d.w.Items[0].Value, "35", "", 1)
		next, status := got.undo(d.w, partial, 0)
		if status != protocol.PartialUndo {
			t.Fatal(status)
		}
		previous := editor().w
		previous.Items[0].SelectedText = "20"
		if _, status = next.undo(partial, previous, 0); status != protocol.EditRestored {
			t.Fatal(status)
		}
	})
}
