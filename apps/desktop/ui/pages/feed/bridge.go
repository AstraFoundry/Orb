package feed

import (
	"encoding/base64"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/entities/session"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/runtime"
)

// ShellFeed is what the web shell's list shows: posts by priority and goals
// by attention.
type ShellFeed struct {
	Posts []ShellRow `json:"posts"`
	Goals []ShellRow `json:"goals"`
}

// ShellRow is one row of the shell's list, a post or a goal.
type ShellRow struct {
	Kind      surface.Kind      `json:"kind"`
	ID        string            `json:"id"`
	Headline  string            `json:"headline"`
	Why       string            `json:"why,omitempty"`
	PostKind  domain.PostKind   `json:"postKind,omitempty"`
	Rank      domain.FeedRank   `json:"rank,omitempty"`
	Status    domain.GoalStatus `json:"status,omitempty"`
	GoalID    domain.GoalID     `json:"goalId,omitempty"`
	GoalTitle string            `json:"goalTitle,omitempty"`
	Branch    string            `json:"branch,omitempty"`
	Worktree  string            `json:"worktree,omitempty"`
	Agents    []domain.AgentID  `json:"agents"`
	Comments  int               `json:"comments"`
	Pinned    bool              `json:"pinned"`
	Muted     bool              `json:"muted"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// Progress is a goal's one line on where each agent stands.
	Progress string         `json:"progress,omitempty"`
	Sessions []ShellSession `json:"sessions,omitempty"`
	// Derived goals come from sessions alone and have no document; their
	// ID is the goal's key.
	Derived bool `json:"derived,omitempty"`
}

// ShellSession is a session working toward a goal.
type ShellSession struct {
	ID       domain.SessionID     `json:"id"`
	Title    string               `json:"title"`
	Agent    domain.AgentID       `json:"agent"`
	Status   domain.SessionStatus `json:"status"`
	Activity string               `json:"activity,omitempty"`
	Unread   int                  `json:"unread"`
}

// ShellContext is what the shell needs to name sessions and agents: every
// session, the agents, the agents a comment can @mention, and agent marks
// as data URLs.
type ShellContext struct {
	Sessions []ShellSession       `json:"sessions"`
	Agents   []ShellAgent         `json:"agents"`
	Mentions []ShellAgent         `json:"mentions"`
	Marks    map[string]ShellMark `json:"marks"`
}

// ShellAgent is an agent's ID and product name.
type ShellAgent struct {
	ID   domain.AgentID `json:"id"`
	Name string         `json:"name"`
}

// ShellMark is an agent's mark; marks without Color are tinted with the ink.
type ShellMark struct {
	Src   string `json:"src"`
	Color bool   `json:"color"`
}

// FeedOf builds the shell's list from the store. Call it on the main thread.
func FeedOf(store *runtime.Store) ShellFeed {
	cat := store.Copy()
	goals, _ := store.GoalGroups()
	titles := map[domain.GoalID]runtime.GoalSummary{}
	out := ShellFeed{Posts: []ShellRow{}, Goals: []ShellRow{}}
	for _, g := range goals {
		if g.ID != "" {
			titles[g.ID] = g
		}
		row := ShellRow{
			Kind: surface.Goal, ID: string(g.ID), Headline: g.Title, Status: g.Status,
			Branch: g.Branch, Worktree: g.Worktree, Agents: g.Agents, UpdatedAt: g.UpdatedAt,
			Progress: goal.Progress(cat, store.State.Agents, g),
		}
		if g.ID == "" {
			row.ID, row.Derived = g.Key, true
		}
		for _, ss := range g.Sessions {
			row.Sessions = append(row.Sessions, shellSession(ss))
		}
		out.Goals = append(out.Goals, row)
	}
	for _, p := range store.PrioritizedPosts() {
		d, _ := store.Detail(p.SurfaceTarget)
		row := ShellRow{
			Kind: p.Kind, ID: p.ID, Headline: p.Headline, Why: d.Why(), PostKind: p.PostKind, Rank: p.Rank,
			GoalID: p.GoalID, Agents: store.PostAgents(p), Comments: d.CommentCount(), UpdatedAt: p.UpdatedAt,
		}
		if row.Why == "" {
			if ts := d.Takeaways(); len(ts) > 0 {
				row.Why = ts[0]
			}
		}
		if g, ok := titles[p.GoalID]; ok {
			row.GoalTitle, row.Branch, row.Worktree = g.Title, g.Branch, g.Worktree
		}
		if d.Delivery != nil {
			row.Pinned, row.Muted = d.Delivery.Pinned, d.Delivery.Muted
		}
		if row.Agents == nil {
			row.Agents = []domain.AgentID{}
		}
		out.Posts = append(out.Posts, row)
	}
	return out
}

func shellSession(ss domain.Session) ShellSession {
	return ShellSession{ID: ss.ID, Title: ss.Title, Agent: ss.AgentID, Status: ss.Status, Activity: session.Activity(ss), Unread: ss.Unread}
}

// ContextOf builds the shell's context from the store. Call it on the main
// thread.
func ContextOf(store *runtime.Store) ShellContext {
	ctx := ShellContext{Sessions: []ShellSession{}, Agents: []ShellAgent{}, Mentions: []ShellAgent{}, Marks: map[string]ShellMark{}}
	addMark := func(id domain.AgentID) {
		if _, ok := ctx.Marks[string(id)]; ok || id == "" {
			return
		}
		if svg, color, ok := icons.Source(string(id)); ok {
			ctx.Marks[string(id)] = ShellMark{Src: "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svg), Color: color}
		}
	}
	for _, ss := range store.State.Sessions {
		ctx.Sessions = append(ctx.Sessions, shellSession(ss))
		addMark(ss.AgentID)
	}
	for _, a := range store.State.Agents {
		ctx.Agents = append(ctx.Agents, ShellAgent{ID: a.ID, Name: agent.Name(store.State.Agents, a.ID)})
		addMark(a.ID)
	}
	for _, id := range mentionable {
		ctx.Mentions = append(ctx.Mentions, ShellAgent{ID: id, Name: agent.Name(store.State.Agents, id)})
		addMark(id)
	}
	for _, p := range store.Surface.Posts {
		for _, id := range store.PostAgents(p) {
			addMark(id)
		}
	}
	return ctx
}
