package captions

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/theme"
)

func TestWrittenReportOpensAtStart(t *testing.T) {
	var st State
	turns := []domain.Turn{{ID: "u", Speaker: domain.SpeakerUser, Text: "Review"}, {ID: "a", Speaker: domain.SpeakerOrb, Text: "Review pending.", Done: true}}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		tkn := theme.Apply(c)
		ui.Column(c).Fill().Children(func() {
			Render(c, tkn, copy.For("en"), &st, Props{Turns: turns, MaxWidth: 480})
		})
	}, 500, 320, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	frame := func() { tt.Frame(); tt.Advance(time.Second / 10); tt.Frame() }
	frame()
	turns = append(turns, domain.Turn{ID: "r", Speaker: domain.SpeakerOrb, ResultTaskID: "task", Done: true, Text: "**Fix**\n\n" + strings.Repeat("Review paragraph.\n\n", 25)})
	frame()
	if st.Scroll.MaxY < 250 || st.Scroll.Y > 100 {
		t.Fatalf("report opens at %.0f of %.0f", st.Scroll.Y, st.Scroll.MaxY)
	}
	y := st.Scroll.Y
	tt.Scroll(260, 200, 0, 160)
	frame()
	if st.Scroll.Y <= y {
		t.Fatalf("manual reading position was lost: %.0f", st.Scroll.Y)
	}
}
