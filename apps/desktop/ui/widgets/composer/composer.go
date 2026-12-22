// Package composer renders the text field, send and stop controls.
// The Orb above the captions owns the microphone gesture.
package composer

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/theme"
)

// State is the draft being typed.
type State struct {
	Draft string
	// focused is true while the field has, or is asked to take, the focus.
	focused bool
}

// Focus puts the cursor in the field.
func (st *State) Focus() { st.focused = true }

// Props wire the composer.
type Props struct {
	Phase       domain.VoicePhase
	Placeholder string
	OnSend      func(text string)
	OnCompose   func(bool)
	OnStop      func()
	// Hints shows the typing and interruption shortcuts while ⌘ is held.
	Hints bool
}

// Render draws the composer as one flat pill.
func Render(c *ui.Context, t theme.Tokens, cat copy.Catalog, st *State, props Props) ui.Element {
	pill := ui.Row(c).MinHeight(48).Padding(6, 6, 6, 16).FillWidth().Radius(24).Gap(4).AlignItems(ui.Center).Background(t.FlatFace)
	return pill.Children(func() {
		draftChanged := func(text string) {
			if props.OnCompose != nil {
				props.OnCompose(strings.TrimSpace(text) != "")
			}
		}
		send := func() {
			text := strings.TrimSpace(st.Draft)
			if text == "" {
				return
			}
			st.Draft = ""
			draftChanged("")
			st.Focus()
			props.OnSend(text)
		}
		in := ui.TextArea(c, &st.Draft).Lines(1, 4).Placeholder(props.Placeholder).Grow(1).MinHeight(36).
			Background(ui.Transparent).Border(0, ui.Transparent).FontSize(theme.Heading).PlaceholderColor(t.Faint).TextColor(t.Text).
			FocusRing(false).FocusBind(&st.focused, true)
		in.OnChange(func() { draftChanged(st.Draft) })
		// MyGo TextArea.OnTextKey preserves the editor and IME state.
		// Enter submits, while Shift+Enter inserts a newline.
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			text := strings.TrimSpace(k.Text())
			if text != "" {
				k.SetText("")
				draftChanged("")
				st.Focus()
				props.OnSend(text)
			}
			return true
		})
		if props.Hints {
			switch {
			case props.Phase == domain.VoiceSpeaking && props.OnStop != nil:
				kit.Keys(c, "esc").Margin(0, 4, 0, 0)
			case strings.TrimSpace(st.Draft) == "" && !st.focused:
				kit.Keys(c, "⌘", "N").Margin(0, 4, 0, 0)
			}
		}
		switch {
		case props.Phase == domain.VoiceSpeaking && strings.TrimSpace(st.Draft) == "" && props.OnStop != nil:
			stop(c, t, cat.Text(copy.StopSpeaking)).OnClick(props.OnStop)
		case strings.TrimSpace(st.Draft) != "":
			b := ui.ButtonBase(c).Size(36, 36).Radius(18).Center().Cursor(ui.CursorPointer).Label(cat.Text(copy.ComposerSend)).
				Background(t.Text).TextColor(t.Canvas).OnClick(send)
			if b.Pressed() {
				b.Scale(0.94, 0.94)
			}
			b.Transition(ui.ElementTransition{Animation: &theme.Fade, Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0}})
			b.Children(func() { ui.Icon(c, icons.ArrowUp).Size(18, 18) })
		}
	})
}

func stop(c *ui.Context, t theme.Tokens, label string) ui.Element {
	e := ui.ButtonBase(c).Size(36, 36).Radius(18).Center().Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	color := t.Muted
	if e.Hovered() {
		e.Background(t.FlatHover)
		color = t.Text
	}
	if e.Pressed() {
		e.Scale(0.94, 0.94)
	}
	return e.TextColor(color).Children(func() { ui.Icon(c, icons.Square).Size(17, 17) })
}
