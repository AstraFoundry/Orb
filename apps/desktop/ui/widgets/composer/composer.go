// Package composer is the line under the captions: the microphone switch, a
// field to type to Orb instead of talking, and a stop button while Orb
// speaks.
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
	OnListen    func(on bool)
	OnStop      func()
	// NoMic hides the microphone switch.
	NoMic bool
	// Hints shows, while ⌘ is held, the shortcuts that reach the composer:
	// ⌘N to type to Orb, ⌥Space to talk, Esc to stop it speaking.
	Hints               bool
	ShortcutUnavailable bool
}

// Render draws the composer as one flat pill.
func Render(c *ui.Context, t theme.Tokens, cat copy.Catalog, st *State, props Props) ui.Element {
	listening := props.Phase != domain.VoiceOff && props.Phase != ""
	pill := ui.Row(c).MinHeight(48).PaddingY(6).FillWidth().Radius(24).PaddingX(6).Gap(4).AlignItems(ui.Center).Background(t.FlatFace)
	return pill.Children(func() {
		if !props.NoMic {
			ui.Box(c).Children(func() {
				mic := round(c, t, pick(listening, icons.Mic, icons.MicOff), cat.Text(pick(listening, copy.OrbMicOn, copy.OrbMicOff)), listening)
				mic.OnClick(func() { props.OnListen(!listening) })
				if props.Hints && !props.ShortcutUnavailable {
					// ⌥Space is global: it switches listening from any app.
					kit.Keys(c, "⌥", "Space").Absolute().Top(41).Left(0).Width(80)
				}
			})
		} else {
			ui.Box(c).Width(10)
		}
		send := func() {
			text := strings.TrimSpace(st.Draft)
			if text == "" {
				return
			}
			st.Draft = ""
			st.Focus()
			props.OnSend(text)
		}
		in := ui.TextArea(c, &st.Draft).Lines(1, 4).Placeholder(props.Placeholder).Grow(1).MinHeight(36).
			Background(ui.Transparent).Border(0, ui.Transparent).FontSize(theme.Heading).PlaceholderColor(t.Faint).TextColor(t.Text).
			FocusRing(false).FocusBind(&st.focused, true)
		// MyGo TextArea.OnTextKey preserves the editor and IME state.
		// Enter submits, while Shift+Enter inserts a newline.
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			text := strings.TrimSpace(k.Text())
			if text != "" {
				k.SetText("")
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
			round(c, t, icons.Square, cat.Text(copy.StopSpeaking), false).OnClick(props.OnStop)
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

func round(c *ui.Context, t theme.Tokens, icon *ui.SVG, label string, on bool) ui.Element {
	e := ui.ButtonBase(c).Size(36, 36).Radius(18).Center().Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	color := t.Muted
	switch {
	case on:
		e.Background(e.AnimateColor("bg", t.Card, theme.Quick)).Border(1, t.Border)
		color = t.Text
	case e.Hovered():
		e.Background(t.FlatHover)
		color = t.Text
	}
	if e.Pressed() {
		e.Scale(0.94, 0.94)
	}
	return e.TextColor(color).Children(func() { ui.Icon(c, icon).Size(17, 17) })
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
