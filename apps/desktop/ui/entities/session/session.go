// Package session presents sessions on mounted agents: their status words,
// marks and ordering.
package session

import (
	"sort"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/theme"
)

// Status returns the word and the mark color of a status. The mark carries
// color; the word stays ink.
func Status(t theme.Tokens, s domain.SessionStatus) (copy.Key, ui.Color) {
	switch s {
	case domain.SessionStarting:
		return copy.SessionStarting, t.Faint
	case domain.SessionWorking:
		return copy.SessionWorking, t.Text
	case domain.SessionWaiting:
		return copy.SessionWaiting, t.Warning
	case domain.SessionIdle:
		return copy.SessionIdle, t.Success
	case domain.SessionFailed:
		return copy.SessionFailed, t.Danger
	}
	return copy.SessionClosed, t.Faint
}

// rank orders sessions by how much they need the user: waiting first, then
// failed, working, done-unread, done, closed.
func rank(s domain.Session) int {
	switch {
	case s.Status == domain.SessionWaiting:
		return 0
	case s.Status == domain.SessionFailed && s.Unread > 0:
		return 1
	case s.Status == domain.SessionWorking || s.Status == domain.SessionStarting:
		return 2
	case s.Unread > 0:
		return 3
	case s.Status == domain.SessionClosed:
		return 5
	}
	return 4
}

// ByAttention sorts a copy of sessions by attention, then recency.
func ByAttention(in []domain.Session) []domain.Session {
	out := append([]domain.Session(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i]), rank(out[j])
		if ri != rj {
			return ri < rj
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// Mark draws a session's status as a small figure: a ring that turns while
// working, a warning dot while waiting, a filled dot when done and unread.
func Mark(c *ui.Context, t theme.Tokens, s domain.Session) ui.Element {
	box := ui.Box(c).Size(14, 14)
	working := s.Status == domain.SessionWorking || s.Status == domain.SessionStarting
	return box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		switch {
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
		case s.Status == domain.SessionWaiting:
			p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, t.Warning, 4)
		case s.Status == domain.SessionFailed:
			p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, t.Danger, 4)
		case s.Unread > 0:
			p.Fill(ui.Rect{X: cx - 3.5, Y: cy - 3.5, W: 7, H: 7}, t.Success, 3.5)
		default:
			var ring ui.Path
			ring.Circle(cx, cy, 3.5)
			p.StrokePath(&ring, 1.2, t.Faint)
		}
	})
}

// Activity is one plain line on what a session is doing or did: the
// question it waits on, its failure, the step it is on, or its outcome.
func Activity(s domain.Session) string { return kit.Plain(activity(s)) }

func activity(s domain.Session) string {
	switch s.Status {
	case domain.SessionWaiting:
		if s.Pending != nil {
			return s.Pending.Title
		}
	case domain.SessionFailed:
		return s.Problem
	case domain.SessionWorking, domain.SessionStarting:
		if s.Activity != "" {
			return s.Activity
		}
		for _, p := range s.Plan {
			if p.Status == domain.PlanInProgress {
				return p.Text
			}
		}
		if s.Summary != "" {
			return s.Summary
		}
	case domain.SessionIdle:
		return s.Summary
	}
	return ""
}
