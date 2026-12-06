// Package captions shows Orb's conversation as live captions: what the user
// said, and Orb's reply with the part already spoken in ink and the rest
// still faint, so the words light up as Orb says them. What Orb did in a
// turn shows as chips under it.
package captions

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/theme"
)

// State keeps the scroll position, following the newest line unless the
// user scrolled up.
type State struct {
	Scroll ui.ScrollState
	seen   int
}

// Props configure the captions.
type Props struct {
	Turns   []domain.Turn
	Partial string // the user's live transcript
	// MaxWidth bounds the line length; captions center in their column.
	MaxWidth float32
	Compact  bool
	OnRef    func(kind domain.ActionKind, ref string)
}

// Render draws the captions, growing to fill their parent.
func Render(c *ui.Context, t theme.Tokens, cat copy.Catalog, st *State, props Props) ui.Element {
	follow := st.Scroll.Y >= st.Scroll.MaxY-24
	if n := len(props.Turns); n != st.seen || props.Partial != "" {
		st.seen = n
		if follow {
			st.Scroll.Y = math.MaxFloat32
		}
	} else if follow {
		st.Scroll.Y = math.MaxFloat32
	}
	scroll := ui.Scroll(c).TrackScroll(&st.Scroll).Grow(1).FillWidth()
	scroll.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, 0), At: 0},
		{Color: ui.RGBA(0, 0, 0, 1), At: 0.22},
		{Color: ui.RGBA(0, 0, 0, 1), At: 1},
	}})
	return scroll.Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).PaddingY(48).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(props.MaxWidth).Gap(22).PaddingX(theme.Gutter).Children(func() {
				turns := props.Turns
				if len(turns) > 40 {
					turns = turns[len(turns)-40:]
				}
				for i, turn := range turns {
					age := len(turns) - 1 - i
					line(c.Key(turn.ID), t, cat, turn, age, props)
				}
				if props.Partial != "" {
					ui.Text(c.Key("partial"), props.Partial).FontSize(theme.Heading).TextColor(t.Muted).LineHeight(1.55).
						Transition(kit.Enter)
				}
			})
		})
	})
}

func line(c *ui.Context, t theme.Tokens, cat copy.Catalog, turn domain.Turn, age int, props Props) {
	// Older lines step back: the last exchange is the one to read.
	fade := float32(1)
	if age >= 2 {
		fade = 0.55
	}
	ui.Column(c).Gap(10).Opacity(fade).Transition(kit.Enter).Children(func() {
		if turn.Speaker == domain.SpeakerUser {
			ui.Text(c, turn.Text).FontSize(theme.Heading).TextColor(t.Muted).LineHeight(1.55).Selectable()
			return
		}
		spoken := clampSpoken(turn)
		said, rest := turn.Text[:spoken], turn.Text[spoken:]
		size := float32(theme.Lead + 3)
		if props.Compact {
			size = theme.Lead
		}
		restColor := t.Faint
		if turn.Interrupted {
			restColor = t.Faint.Alpha(0.5)
		}
		spans := []ui.Span{{Text: said, Size: size, Color: t.Text}}
		if rest != "" {
			spans = append(spans, ui.Span{Text: rest, Size: size, Color: restColor, Strikethrough: turn.Interrupted, DecorationColor: t.Faint.Alpha(0.5)})
		}
		if turn.Text == "" && !turn.Done {
			ui.Box(c).Height(size * 1.5)
		} else {
			ui.RichText(c, spans...).LineHeight(1.5).Selectable().Label(turn.Text)
		}
		if turn.Interrupted || len(turn.Actions) > 0 {
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for i, a := range turn.Actions {
					a := a
					var on func()
					if a.Ref != "" && props.OnRef != nil {
						on = func() { props.OnRef(a.Kind, a.Ref) }
					}
					kit.Chip(c.Key(i), t, actionIcon(a), a.Label, on).Transition(kit.Enter)
				}
				if turn.Interrupted {
					ui.Text(c, cat.Text(copy.Interrupted)).FontSize(theme.Caption).TextColor(t.Faint).PaddingX(2)
				}
			})
		}
	})
}

// clampSpoken returns the spoken byte count on a rune boundary.
func clampSpoken(turn domain.Turn) int {
	n := turn.Spoken
	if turn.Done && !turn.Interrupted {
		n = len(turn.Text)
	}
	if n > len(turn.Text) {
		n = len(turn.Text)
	}
	for n > 0 && n < len(turn.Text) && !utf8.RuneStart(turn.Text[n]) {
		n--
	}
	if n < 0 {
		n = 0
	}
	return n
}

func actionIcon(a domain.TurnAction) *ui.SVG {
	if a.Failed {
		return icons.CircleAlert
	}
	if a.Pending {
		return icons.Ellipsis
	}
	switch a.Kind {
	case domain.ActionOpenedSession, domain.ActionPromptedSession:
		return icons.ArrowRight
	case domain.ActionCancelledSession:
		return icons.Square
	case domain.ActionAnsweredPermission:
		return icons.Check
	case domain.ActionCreatedTrigger:
		return icons.Zap
	case domain.ActionRanSkill, domain.ActionLearnedSkill:
		return icons.WandSparkles
	case domain.ActionRemembered:
		return icons.Bookmark
	case domain.ActionBorrowed:
		return icons.Package
	case domain.ActionLookedUp:
		return icons.Eye
	}
	return icons.Check
}

// Last returns the latest Orb reply text, for compact captions.
func Last(turns []domain.Turn) (domain.Turn, bool) {
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Speaker == domain.SpeakerOrb && strings.TrimSpace(turns[i].Text) != "" {
			return turns[i], true
		}
	}
	return domain.Turn{}, false
}
