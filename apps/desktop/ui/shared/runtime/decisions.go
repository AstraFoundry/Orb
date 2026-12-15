package runtime

import (
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
)

// Decision is one question Orb waits on the user for, wherever it was
// asked: a comment's ask on a goal or a post (ADR 014). The Feed's
// "Needs you" queue lists them all in one place (ADR 023), so nothing that
// waits on the user hides in one goal's comments.
type Decision struct {
	Target   SurfaceTarget
	Title    string // the goal's or post's headline
	GoalID   domain.GoalID
	ThreadID string
	Comment  domain.FeedComment
	Ask      domain.CommentAsk
	At       time.Time
}

// Key names the decision among the queue's rows.
func (d Decision) Key() string {
	return "decision:" + string(d.Target.Kind) + ":" + d.Target.ID + ":" + d.Ask.ID
}

// Decisions are the pending asks across goals and loaded posts, oldest
// first: the one asked longest ago is the one most in the way.
func (s *Store) Decisions() []Decision {
	var out []Decision
	seen := map[string]bool{}
	add := func(d SurfaceDetail, title string, goal domain.GoalID) {
		t := d.SurfaceTarget
		if title == "" {
			title = d.Headline
		}
		for _, th := range d.Comments.Threads {
			for _, c := range th.Comments {
				if c.Ask == nil || c.Ask.Answered != "" || c.Ask.Expired || c.Ask.ID == "" {
					continue
				}
				if seen[c.Ask.ID] {
					continue
				}
				seen[c.Ask.ID] = true
				out = append(out, Decision{Target: t, Title: title, GoalID: goal, ThreadID: th.ID,
					Comment: c.FeedComment, Ask: *c.Ask, At: c.CreatedAt})
			}
		}
	}
	if _, ok := s.Surfaces.(ActionProvider); ok {
		for _, d := range s.Actions.Pending {
			id := d.GoalID
			if d.Kind == surface.Goal {
				id = domain.GoalID(d.ID)
			}
			add(d, d.Headline, id)
		}
	} else {
		for _, g := range s.Goals() {
			add(s.Surface.Details[GoalTarget(g.ID)], g.Title, g.ID)
		}
		for _, p := range s.Surface.Posts {
			add(s.Surface.Details[p.SurfaceTarget], p.Headline, p.GoalID)
		}
	}
	slices.SortStableFunc(out, func(a, b Decision) int { return a.At.Compare(b.At) })
	return out
}

// Layer is where a post sits in the Feed (ADR 023): what waits on the user,
// what Orb reports, and what merely happened.
type Layer string

const (
	// LayerNow is what waits on the user: it interrupts and clears.
	LayerNow Layer = "now"
	// LayerBrief is what Orb reports: worth reading, never interrupting.
	LayerBrief Layer = "brief"
	// LayerActivity is what happened: searchable, never pushed.
	LayerActivity Layer = "activity"
)

// LayerOf places a post. A blocking post waits on the user; a quiet or
// muted one is activity unless the user pinned it; the rest is a brief.
func LayerOf(p SurfaceSummary, d SurfaceDetail) Layer {
	pinned := d.Delivery != nil && d.Delivery.Pinned
	muted := d.Delivery != nil && d.Delivery.Muted
	switch {
	case p.Rank == domain.FeedBlocking && !muted:
		return LayerNow
	case pinned:
		return LayerBrief
	case muted || p.Rank == domain.FeedQuiet:
		return LayerActivity
	}
	return LayerBrief
}

// PlainText is a detail's document and comments as one string, for search.
func (d SurfaceDetail) PlainText() string {
	var b strings.Builder
	for _, blk := range d.Document.Blocks {
		b.WriteString(blk.PlainText())
		b.WriteByte(' ')
	}
	for _, th := range d.Comments.Threads {
		for _, c := range th.Comments {
			b.WriteString(c.Text)
			b.WriteByte(' ')
		}
	}
	return b.String()
}
