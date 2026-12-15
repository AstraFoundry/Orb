// Package captions shows Orb's conversation the way a person hears it: only
// the present. What the user just said sits small above Orb's reply, which
// reads as a live subtitle — the part already spoken in ink, the rest faint
// — with what Orb did as chips under it. Earlier exchanges are not a
// transcript to page through: they wait above, out of sight, and come down
// only when the user scrolls or swipes up for them. A new utterance glides
// everything back to the present, and so does leaving it alone a while.
package captions

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/theme"
)

// recallFor is how long earlier exchanges stay down after the user stops
// scrolling before the view glides back to the present.
const recallFor = 12 * time.Second

// peek is how much of the exchange before the present shows, faded, at the
// top: enough to tell there is more above, not enough to read.
const peek = 26

// State keeps where the user scrolled and the sizes the layout measured.
type State struct {
	Scroll  ui.ScrollState
	viewH   float32
	nowH    float32
	present string
	lastY   float32
	movedAt time.Time
	free    bool // the user scrolled away from the present
}

// Props configure the captions.
type Props struct {
	Turns   []domain.Turn
	Partial string // the user's live transcript
	// MaxWidth bounds the line length; captions center in their column.
	MaxWidth float32
	OnRef    func(kind domain.ActionKind, ref string)
	// Mark returns the LobeHub mark for an action's reference (an agent's
	// session), when it has one.
	Mark func(ref string) (icons.Mark, bool)
}

// Render draws the captions, growing to fill their parent.
func Render(c *ui.Context, t theme.Tokens, cat copy.Catalog, st *State, props Props) ui.Element {
	history, present := split(props.Turns, props.Partial != "")
	key := presentKey(present, props.Partial)
	now := c.Now()

	// A new present glides into place; so does an idle recall.
	// The view stays pinned to the present until the user scrolls away
	// from it; a new present, or a while left alone, pins it again.
	report := len(present) > 0 && readingReport(present[len(present)-1])
	if report {
		key = string(present[len(present)-1].ID)
	}
	revealReport := report && key != st.present
	if st.Scroll.Y != st.lastY && !st.Scroll.Scrolling() {
		st.free = st.Scroll.Y < st.Scroll.MaxY-2
		st.movedAt = now
	}
	st.lastY = st.Scroll.Y
	switch {
	case key != st.present:
		st.present, st.free = key, false
	case st.free && now.Sub(st.movedAt) > recallFor:
		st.free = false
	case st.free:
		c.After(recallFor)
	}
	if !report && !st.free && !st.Scroll.Scrolling() {
		st.Scroll.Y = math.MaxFloat32
	}

	scroll := ui.Scroll(c).TrackScroll(&st.Scroll).Grow(1).FillWidth().Scrollbars(false)
	if b := scroll.Bounds(); b.H > 0 {
		st.viewH = b.H
	}
	scroll.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, 0), At: 0},
		{Color: ui.RGBA(0, 0, 0, 1), At: 0.16},
		{Color: ui.RGBA(0, 0, 0, 1), At: 1},
	}})
	return scroll.Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(props.MaxWidth).PaddingX(theme.Gutter).Children(func() {
				// Earlier exchanges, above the present.
				ui.Column(c.Key("history")).FillWidth().Gap(18).Padding(24, 0, 28, 0).Children(func() {
					for _, turn := range history {
						recalled(c.Key(turn.ID), t, cat, turn, props)
					}
				})
				nowBlock := ui.Column(c.Key("present")).FillWidth().Gap(14).Padding(peek, 0, 0, 0)
				// MyGo resolves ScrollIntoView after measuring the new Markdown.
				// The previous frame's heights still describe the short preamble.
				if revealReport {
					nowBlock.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
				}
				nowBlock.Children(func() {
					for _, turn := range present {
						live(c.Key(turn.ID), t, cat, turn, props)
					}
					if props.Partial != "" {
						ui.Text(c.Key("partial"), props.Partial).FontSize(theme.Heading + 1).TextColor(t.Muted).LineHeight(1.5).
							Transition(kit.Enter)
					}
				})
				if b := nowBlock.Bounds(); b.H > 0 {
					st.nowH = b.H
				}
				// Room under the present, so that scrolled to the end the
				// present sits at the top and the past stays above.
				ui.Box(c.Key("room")).Height(max(0, st.viewH-st.nowH))
			})
		})
	})
}

// split cuts the turns into the past and the present exchange: the last
// thing the user said and Orb's answer to it, or, while the user is talking
// again, nothing (the partial transcript is the present).
func split(turns []domain.Turn, hearing bool) (history, present []domain.Turn) {
	if hearing {
		return turns, nil
	}
	start := len(turns)
	for i := len(turns) - 1; i >= 0; i-- {
		start = i
		if turns[i].Speaker == domain.SpeakerUser {
			break
		}
	}
	if len(turns) > 60 {
		if start < len(turns)-60 {
			start = len(turns) - 60
		}
		return turns[len(turns)-60 : start], turns[start:]
	}
	return turns[:start], turns[start:]
}

func presentKey(present []domain.Turn, partial string) string {
	if partial != "" {
		return "partial"
	}
	if len(present) == 0 {
		return ""
	}
	return string(present[0].ID)
}

func readingReport(turn domain.Turn) bool {
	return turn.Speaker == domain.SpeakerOrb && turn.ResultTaskID != "" && turn.Done && !turn.Interrupted && turn.Spoken == 0
}

// live is a turn of the present exchange.
func live(c *ui.Context, t theme.Tokens, cat copy.Catalog, turn domain.Turn, props Props) {
	ui.Column(c).FillWidth().Gap(12).Transition(kit.Enter).Children(func() {
		if turn.Speaker == domain.SpeakerUser {
			ui.Text(c, turn.Text).FontSize(theme.Heading + 1).TextColor(t.Muted).LineHeight(1.5).Selectable()
			return
		}
		if readingReport(turn) {
			kit.Markdown(c, t, turn.Text, theme.Heading, false, false)
		} else {
			subtitle(c, t, turn, theme.Lead+5)
		}
		chips(c, t, cat, turn, props)
	})
}

// recalled is an earlier turn, quieter, revealed by scrolling up.
func recalled(c *ui.Context, t theme.Tokens, cat copy.Catalog, turn domain.Turn, props Props) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if turn.Speaker == domain.SpeakerUser {
			ui.Text(c, turn.Text).FontSize(theme.Body + 1).TextColor(t.Faint).LineHeight(1.5).Selectable()
			return
		}
		ui.Text(c, spokenPart(turn)).FontSize(theme.Heading).TextColor(t.Muted).LineHeight(1.5).Selectable()
		chips(c, t, cat, turn, props)
	})
}

// subtitle shows Orb's reply as it is said: spoken words in ink, the rest
// faint, struck through if Orb was interrupted before saying them.
func subtitle(c *ui.Context, t theme.Tokens, turn domain.Turn, size float32) {
	spoken := clampSpoken(turn)
	said, rest := turn.Text[:spoken], turn.Text[spoken:]
	if turn.Text == "" && !turn.Done {
		ui.Box(c).Height(size * 1.5)
		return
	}
	spans := []ui.Span{{Text: said, Size: size, Color: t.Text}}
	if rest != "" {
		color := t.Faint
		if turn.Interrupted {
			color = t.Faint.Alpha(0.5)
		}
		spans = append(spans, ui.Span{Text: rest, Size: size, Color: color, Strikethrough: turn.Interrupted, DecorationColor: t.Faint.Alpha(0.5)})
	}
	ui.RichText(c, spans...).LineHeight(1.45).Selectable().Label(turn.Text)
}

func chips(c *ui.Context, t theme.Tokens, cat copy.Catalog, turn domain.Turn, props Props) {
	// What a reply talks about shows on Home's board, not as chips (ADR 027).
	var actions []domain.TurnAction
	for _, a := range turn.Actions {
		if a.Kind != domain.ActionReferenced {
			actions = append(actions, a)
		}
	}
	if !turn.Interrupted && len(actions) == 0 {
		return
	}
	ui.Row(c).Gap(6).Wrap().Children(func() {
		for i, a := range actions {
			a := a
			var on func()
			if a.Ref != "" && props.OnRef != nil {
				on = func() { props.OnRef(a.Kind, a.Ref) }
			}
			chip(c.Key(i), t, a, props, on)
		}
		if turn.Interrupted {
			ui.Text(c, cat.Text(copy.Interrupted)).FontSize(theme.Caption).TextColor(t.Faint).PaddingX(2)
		}
	})
}

// chip is what Orb did: the agent's mark when it acted through an agent,
// else an icon for the kind of action.
func chip(c *ui.Context, t theme.Tokens, a domain.TurnAction, props Props, on func()) {
	var e ui.Element
	if on != nil {
		e = ui.ButtonBase(c).Cursor(ui.CursorPointer).OnClick(on)
	} else {
		e = ui.Row(c)
	}
	e.Height(28).PaddingX(10).Gap(7).Radius(14).AlignItems(ui.Center).Background(t.FlatFace).Transition(kit.Enter)
	if on != nil && e.Hovered() {
		e.Background(t.FlatHover)
	}
	e.Children(func() {
		mark, ok := icons.Mark{}, false
		if props.Mark != nil && a.Ref != "" {
			mark, ok = props.Mark(a.Ref)
		}
		switch {
		case a.Pending:
			ui.Icon(c, icons.Ellipsis).Size(14, 14).TextColor(t.Muted)
		case a.Failed:
			ui.Icon(c, icons.CircleAlert).Size(14, 14).TextColor(t.Danger)
		case ok:
			mark.Element(c, 15, t.Text)
		default:
			ui.Icon(c, actionIcon(a)).Size(14, 14).TextColor(t.Muted)
		}
		ui.Text(c, a.Label).FontSize(theme.Caption + 0.5).TextColor(t.Text).SingleLine().Ellipsis("…").MaxWidth(180)
	})
}

func spokenPart(turn domain.Turn) string {
	n := clampSpoken(turn)
	if n == 0 && turn.Done {
		return turn.Text
	}
	return strings.TrimSpace(turn.Text[:n])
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

// Last returns the latest Orb reply, for the pill.
func Last(turns []domain.Turn) (domain.Turn, bool) {
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Speaker == domain.SpeakerOrb && strings.TrimSpace(turns[i].Text) != "" {
			return turns[i], true
		}
	}
	return domain.Turn{}, false
}
