package feed

import (
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/goal"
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
	Comments  int               `json:"comments"`
	Pinned    bool              `json:"pinned"`
	Muted     bool              `json:"muted"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// Progress is how far a goal has come ("2 of 5 done"), Now what matters
	// in it right now; both in the user's language.
	Progress string `json:"progress,omitempty"`
	Now      string `json:"now,omitempty"`
	// Tasks are a goal's branches as a tree, Requests what the user asked
	// that Orb folded into it.
	Tasks    []ShellTask    `json:"tasks,omitempty"`
	Requests []ShellRequest `json:"requests,omitempty"`
}

// ShellTask is one branch of a goal, with how deep it branches off.
type ShellTask struct {
	ID       domain.GoalTaskID     `json:"id"`
	Depth    int                   `json:"depth"`
	Title    string                `json:"title"`
	Status   domain.GoalTaskStatus `json:"status"`
	Activity string                `json:"activity,omitempty"`
	Outcome  string                `json:"outcome,omitempty"`
	Branch   string                `json:"branch,omitempty"`
	// Line is the one line under the branch, in the user's language: why it
	// has not started, what it came to, or what it is doing.
	Line string `json:"line,omitempty"`
	// Attempt names a retried branch's try ("Try 2"); empty on the first.
	Attempt string `json:"attempt,omitempty"`
}

// ShellRequest is a user request Orb folded into a goal.
type ShellRequest struct {
	Text string    `json:"text"`
	At   time.Time `json:"at,omitzero"`
}

// ShellContext is what the shell needs to name the work evidence points at:
// for each session carrying a branch, the goal and the branch. Sessions are
// Orb's bookkeeping; the shell never shows them or their agents.
type ShellContext struct {
	Branches map[domain.SessionID]ShellBranch `json:"branches"`
}

// ShellBranch names the goal and branch a session carries out.
type ShellBranch struct {
	GoalID domain.GoalID `json:"goalId"`
	Goal   string        `json:"goal"`
	Task   string        `json:"task,omitempty"`
}

// FeedOf builds the shell's list from the store. Call it on the main thread.
func FeedOf(store *runtime.Store) ShellFeed {
	cat := store.Copy()
	goals := store.Goals()
	titles := map[domain.GoalID]runtime.GoalSummary{}
	out := ShellFeed{Posts: []ShellRow{}, Goals: []ShellRow{}}
	for _, g := range goals {
		titles[g.ID] = g
		row := ShellRow{
			Kind: surface.Goal, ID: string(g.ID), Headline: g.Title, Status: g.Status,
			Branch: g.Branch, Worktree: g.Worktree, UpdatedAt: g.UpdatedAt,
			Progress: goal.Progress(cat, g), Now: goal.Now(cat, g),
		}
		for _, r := range g.TaskRows() {
			t := r.Task
			row.Tasks = append(row.Tasks, ShellTask{ID: t.ID, Depth: r.Depth, Title: t.Title, Status: t.Status,
				Activity: t.Activity, Outcome: t.Outcome, Branch: t.Branch,
				Line: goal.Line(cat, r), Attempt: goal.Attempt(cat, t)})
		}
		for _, q := range g.Requests {
			row.Requests = append(row.Requests, ShellRequest{Text: q.Text, At: q.At})
		}
		out.Goals = append(out.Goals, row)
	}
	for _, p := range store.PrioritizedPosts() {
		d, _ := store.Detail(p.SurfaceTarget)
		row := ShellRow{
			Kind: p.Kind, ID: p.ID, Headline: p.Headline, Why: d.Why(), PostKind: p.PostKind, Rank: p.Rank,
			GoalID: p.GoalID, Comments: d.CommentCount(), UpdatedAt: p.UpdatedAt,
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
		out.Posts = append(out.Posts, row)
	}
	return out
}

// ContextOf builds the shell's context from the store. Call it on the main
// thread.
func ContextOf(store *runtime.Store) ShellContext {
	ctx := ShellContext{Branches: map[domain.SessionID]ShellBranch{}}
	for _, g := range store.Goals() {
		for _, ss := range g.Sessions {
			ctx.Branches[ss.ID] = ShellBranch{GoalID: g.ID, Goal: g.Title}
		}
		for _, t := range g.Tasks {
			if t.SessionID != "" {
				ctx.Branches[t.SessionID] = ShellBranch{GoalID: g.ID, Goal: g.Title, Task: t.Title}
			}
		}
	}
	return ctx
}
