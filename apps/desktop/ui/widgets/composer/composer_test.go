package composer

import (
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/theme"
	"testing"
)

func TestEnterKeepsFocusForFollowup(t *testing.T) {
	var st State
	var sent []string
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), copy.For("en"), &st, Props{OnSend: func(text string) { sent = append(sent, text) }})
	}, 400, 200)
	st.Focus()
	tt.Frame()
	tt.Frame()
	tt.Type("first")
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("line")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("next")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(sent) != 2 || sent[0] != "first\nline" || sent[1] != "next" || st.Draft != "" {
		t.Fatalf("sent %q, draft %q", sent, st.Draft)
	}
}

func TestInstructionDraftPausesBeforeEnter(t *testing.T) {
	var st State
	var editing, started, sent bool
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), copy.For("en"), &st, Props{
			OnCompose: func(active bool) { editing = active; started = started || active },
			OnSend:    func(text string) { sent = text == "correct" && started && !editing },
		})
	}, 400, 200)
	st.Focus()
	tt.Frame()
	tt.Frame()
	tt.Type("correct")
	tt.Frame()
	if !editing || sent {
		t.Fatal("typing did not pause before submission")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !sent || editing {
		t.Fatal("submission kept the draft active")
	}
}
