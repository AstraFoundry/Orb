// Package hud is the floating voice pill: while Orb hears or speaks and its
// window is not in front, a small dark pill near the bottom of the screen
// shows the Orb and the live caption, so the user can talk to it from any
// app. It is dark in both appearances, as Arion's dictation pill is.
package hud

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

// Window geometry.
const (
	Width  = 600
	Height = 96
)

// Page is the pill's state.
type Page struct {
	Store *runtime.Store
	// Open brings the main window forward when the pill is clicked.
	Open func()
}

// View builds the pill.
func (p *Page) View(c *ui.Context) {
	theme.Apply(c)
	c.Root().Background(ui.Transparent)
	s := p.Store.State
	cat := p.Store.Copy()
	text, muted := line(cat, s.Voice, s.Conversation)
	ui.Column(c).Fill().Background(ui.Transparent).AlignItems(ui.Center).Justify(ui.End).Padding(0, 0, 14, 0).Children(func() {
		sunbeam.Scheme(c, true, func() {
			t := theme.Resolve(c)
			pill := ui.ButtonBase(c).Height(56).MaxWidth(Width - 24).Radius(28).Padding(0, 22, 0, 12).Gap(12).AlignItems(ui.Center).
				Background(sunbeam.SubstrateSurface).Border(1, sunbeam.SubstrateLine).Cursor(ui.CursorPointer).Label(cat.Text(copy.MenuOpen))
			pill.Shadow(0, 10, 30, -6, ui.RGBA(0, 0, 0, 0.45))
			if p.Open != nil {
				pill.OnClick(p.Open)
			}
			entered := ui.Local(pill, "entered", func() bool { return false })
			pose := ui.Pose{}
			if !*entered {
				pose, *entered = ui.Pose{Y: 12, Fade: 1, Scale: 0.96}, true
				c.Invalidate()
			}
			pill.AnimatePose(pose, ui.Snappy)
			pill.Children(func() {
				orb.Figure(c, t, orb.Props{Size: 32, Compact: true, Phase: s.Voice.Phase, Levels: p.Store.Orb.Levels, Label: cat.Text(copy.AppName)})
				color := sunbeam.SubstrateHi
				if muted {
					color = sunbeam.SubstrateMuted
				}
				ui.Text(c, text).FontSize(theme.Heading).TextColor(color).SingleLine().Ellipsis("…").MaxWidth(Width - 120)
			})
		})
	})
}

// line is what the pill says: the user's words while they talk, Orb's
// current sentence while it speaks, else what it is doing.
func line(cat copy.Catalog, v domain.Voice, turns []domain.Turn) (string, bool) {
	switch v.Phase {
	case domain.VoiceHearing:
		if v.Partial != "" {
			return v.Partial, true
		}
		return cat.Text(copy.PhaseHearing), true
	case domain.VoiceThinking:
		return cat.Text(copy.PhaseThinking), true
	case domain.VoiceSpeaking:
		if t, ok := captions.Last(turns); ok {
			return tail(t.Text, 62), false
		}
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
