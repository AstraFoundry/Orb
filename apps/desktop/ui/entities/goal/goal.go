// Package goal presents goals, the unit of work the user asked for: their
// status words and marks, the agents working toward them, and one line on
// how each agent stands.
package goal

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Status returns the word and the mark color of a goal's status.
func Status(t theme.Tokens, s domain.GoalStatus) (copy.Key, ui.Color) {
	switch s {
	case domain.GoalNeedsYou:
		return copy.GoalNeedsYou, t.Warning
	case domain.GoalWaitingExternal:
		return copy.GoalWaitingExternal, t.Info
	case domain.GoalCompleted:
		return copy.GoalCompleted, t.Success
	case domain.GoalArchived:
		return copy.GoalArchived, t.Faint
	}
	return copy.GoalActive, t.Text
}

// Mark draws a goal's status as session marks do: a turning ring while an
// agent works, a warning dot while it waits on the user, a filled dot when
// done and unread, a quiet ring otherwise.
func Mark(c *ui.Context, t theme.Tokens, g runtime.GoalSummary) ui.Element {
	working := g.Working()
	waiting := g.Waiting()
	unread := g.Unread() > 0
	return ui.Box(c).Size(14, 14).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		switch {
		case waiting:
			p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, t.Warning, 4)
		case working:
			p.AnimationFrameRate(30)
			turn := float32(p.Now().UnixMilli()%1200) / 1200
			if c.Preferences().ReduceMotion {
				turn = 0
			}
			var ring ui.Path
			ring.Circle(cx, cy, 4.5)
			p.StrokePath(&ring, 1.5, t.Border)
			var arc ui.Path
			arc.Circle(cx, cy, 4.5)
			p.Transform(ui.Rotation(turn*360), cx, cy, func() {
				p.StrokePath(arc.Trim(0, 0.3), 1.5, t.Text)
			})
		case g.Status == domain.GoalWaitingExternal:
			var ring ui.Path
			ring.Circle(cx, cy, 4)
			p.StrokePath(&ring, 1.5, t.Info)
		case unread || g.Status == domain.GoalCompleted:
			p.Fill(ui.Rect{X: cx - 3.5, Y: cy - 3.5, W: 7, H: 7}, t.Success, 3.5)
		default:
			var ring ui.Path
			ring.Circle(cx, cy, 3.5)
			p.StrokePath(&ring, 1.2, t.Faint)
		}
	})
}

// Agents draws the marks of the agents working toward a goal side by side,
// at most three.
func Agents(c *ui.Context, t theme.Tokens, ids []domain.AgentID, size float32) ui.Element {
	return ui.Row(c).Gap(3).AlignItems(ui.Center).AccessHidden(true).Children(func() {
		for i, id := range ids {
			if i == 3 {
				break
			}
			mark(id).Element(c, size, t.Muted)
		}
	})
}

func mark(id domain.AgentID) icons.Mark {
	if m, ok := icons.For(string(id)); ok {
		return m
	}
	return icons.Mark{SVG: icons.Terminal}
}

// Tooltip names the agents working toward a goal and the branch they share.
func Tooltip(agents []domain.Agent, g runtime.GoalSummary) string {
	parts := []string{}
	if names := Names(agents, g.Agents); names != "" {
		parts = append(parts, names)
	}
	if g.Branch != "" {
		parts = append(parts, g.Branch)
	}
	return strings.Join(parts, " · ")
}

// Names joins the agents' product names.
func Names(agents []domain.Agent, ids []domain.AgentID) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, name(agents, id))
	}
	return strings.Join(names, ", ")
}

// Progress is one line on how each agent stands, most urgent first:
// "Codex Needs you · Cursor Done".
func Progress(cat copy.Catalog, agents []domain.Agent, g runtime.GoalSummary) string {
	parts := make([]string, 0, len(g.Sessions))
	seen := map[domain.AgentID]bool{}
	for _, s := range g.Sessions {
		if seen[s.AgentID] {
			continue
		}
		seen[s.AgentID] = true
		parts = append(parts, name(agents, s.AgentID)+" "+cat.Text(sessionWord(s.Status)))
	}
	return strings.Join(parts, " · ")
}

func name(agents []domain.Agent, id domain.AgentID) string {
	for _, a := range agents {
		if a.ID == id && a.Name != "" {
			return a.Name
		}
	}
	return string(id)
}

func sessionWord(s domain.SessionStatus) copy.Key {
	switch s {
	case domain.SessionStarting:
		return copy.SessionStarting
	case domain.SessionWorking:
		return copy.SessionWorking
	case domain.SessionWaiting:
		return copy.SessionWaiting
	case domain.SessionWaitingExternal:
		return copy.GoalWaitingExternal
	case domain.SessionIdle:
		return copy.SessionIdle
	case domain.SessionFailed:
		return copy.SessionFailed
	}
	return copy.SessionClosed
}

// Path is where a goal opens: its lead post in the feed, else the session
// that most needs the user.
func Path(g runtime.GoalSummary) string {
	if lead, ok := g.Lead(); ok && lead.Status == domain.SessionWaiting && len(g.Posts) == 0 {
		return "/session/" + string(lead.ID)
	}
	if len(g.Posts) > 0 {
		return "/feed/" + g.Posts[0].ID
	}
	if g.ID != "" {
		return "/feed/goal/" + string(g.ID)
	}
	if lead, ok := g.Lead(); ok {
		return "/session/" + string(lead.ID)
	}
	return "/feed"
}
