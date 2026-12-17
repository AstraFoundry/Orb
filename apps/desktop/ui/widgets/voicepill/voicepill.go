// Package voicepill is the dark capsule that carries the conversation where
// the stage is not in view: the Orb, small, and the line being said.
// One live line has one place. Home keeps the stage captions. Another page
// of the front window draws the capsule without the Orb, which already sits
// in that window. The floating pill, with the Orb, shows only while Orb is
// not the app in front.
package voicepill

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/captions"
	"orb.local/desktop/ui/widgets/orb"
)

// Active reports whether there is something to carry: Orb hears, thinks or speaks.
func Active(p domain.VoicePhase) bool {
	return p == domain.VoiceHearing || p == domain.VoiceThinking || p == domain.VoiceSpeaking
}

// Microphone uses the same Orb gesture as Home in both modes of the HUD.
func Microphone(c *ui.Context, store *runtime.Store, size float32) {
	v := store.State.Voice
	off := v.Phase == domain.VoiceOff || v.Phase == ""
	label := copy.ControlMute
	if off {
		label = copy.ControlVoice
	}
	orb.Figure(c, theme.Resolve(c), orb.Props{
		Size: size, Compact: true, Phase: v.Phase, Levels: store.Orb.Levels,
		Style: store.OrbStyle(), Presence: store.State.Presence,
		Label: store.Copy().Text(label), OnToggle: func() { store.ToggleVoice(off) },
	})
}

// Render draws the capsule, at most maxWidth wide; onClick opens the stage.
// withOrb puts the small Orb at its start.
func Render(c *ui.Context, store *runtime.Store, maxWidth float32, withOrb bool, onClick func()) ui.Element {
	s := store.State
	cat := store.Copy()
	text, muted := Line(cat, s.Voice, s.Conversation)
	return sunbeam.Scheme(c, true, func() {
		pill := ui.Row(c).Height(56).MaxWidth(maxWidth).Radius(28).Padding(0, 22, 0, pick(withOrb, float32(12), 22)).Gap(12).AlignItems(ui.Center).
			Background(sunbeam.SubstrateSurface).Border(1, sunbeam.SubstrateLine)
		pill.Shadow(0, 10, 30, -6, ui.RGBA(0, 0, 0, 0.45))
		entered := ui.Local(pill, "entered", func() bool { return false })
		pose := ui.Pose{}
		if !*entered {
			pose, *entered = ui.Pose{Y: 12, Fade: 1, Scale: 0.96}, true
			c.Invalidate()
		}
		pill.AnimatePose(pose, ui.Snappy)
		pill.Children(func() {
			if withOrb {
				Microphone(c, store, 36)
			}
			color := sunbeam.SubstrateHi
			if muted {
				color = sunbeam.SubstrateMuted
			}
			ui.ButtonBase(c.Key("stage")).Height(56).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(cat.Text(copy.MenuOpen)).OnClick(onClick).Children(func() {
				ui.Text(c, text).FontSize(theme.Heading).TextColor(color).SingleLine().Ellipsis("…").MaxWidth(maxWidth - 96)
			})
		})
	})
}

// Line is what the capsule says: the user's words while they talk, Orb's
// current sentence while it speaks, else what it is doing.
func Line(cat copy.Catalog, v domain.Voice, turns []domain.Turn) (string, bool) {
	switch v.Phase {
	case domain.VoiceHearing:
		if v.Partial != "" {
			return v.Partial, true
		}
		return cat.Text(copy.PhaseHearing), true
	case domain.VoiceThinking:
		return cat.Text(copy.PhaseThinking), true
	}
	if t, ok := captions.Last(turns); ok {
		return tail(t.Text, 62), false
	}
	return cat.Text(copy.PhaseListening), true
}

// tail keeps the end of a long reply, where Orb is speaking now.
func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
