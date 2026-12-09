package feed

import (
	"slices"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/goal"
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
	Comments  int               `json:"comments"`
	Pinned    bool              `json:"pinned"`
	Muted     bool              `json:"muted"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// Progress is how far a goal has come ("2 of 5 done"), Now what matters
	// in it right now; both in the user's language.
	Progress string `json:"progress,omitempty"`
	Now      string `json:"now,omitempty"`
	// Pace is the progress strip over a goal's task tree.
	Pace *ShellPace `json:"pace,omitempty"`
	// Tasks are a goal's branches as a tree, Requests what the user asked
	// that Orb folded into it.
	Tasks    []ShellTask    `json:"tasks,omitempty"`
	Requests []ShellRequest `json:"requests,omitempty"`
	// Posts are the Feed posts written about a goal, by priority; its
	// comments link to them.
	Posts []ShellPostLink `json:"posts,omitempty"`
}

// ShellPostLink names a post a goal links to.
type ShellPostLink struct {
	ID       string `json:"id"`
	Headline string `json:"headline"`
}

// ShellPace counts a goal's branches by where they stand (goal.Pace) and,
// while one runs, words how long the open ones may still take in the user's
// language, with what that rests on as LeftTip.
type ShellPace struct {
	Done    int    `json:"done"`
	Running int    `json:"running"`
	Waiting int    `json:"waiting"`
	Failed  int    `json:"failed"`
	Left    string `json:"left,omitempty"`
	LeftTip string `json:"leftTip,omitempty"`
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
	// Left is how long a running branch may still take, LeftTip what that
	// rests on; both empty when there is nothing to go on.
	Left    string `json:"left,omitempty"`
	LeftTip string `json:"leftTip,omitempty"`
	// ParentID and DependsOn place the branch on the goal's workflow
	// canvas: it flows from its parent and from every branch it waits for.
	ParentID  domain.GoalTaskID   `json:"parentId,omitempty"`
	DependsOn []domain.GoalTaskID `json:"dependsOn,omitempty"`
	// AgentID is the agent Orb assigned the branch to, SessionID the session
	// it works in; the canvas opens that session read-only.
	AgentID   domain.AgentID   `json:"agentId,omitempty"`
	SessionID domain.SessionID `json:"sessionId,omitempty"`
}

// ShellRequest is a user request Orb folded into a goal.
type ShellRequest struct {
	Text string    `json:"text"`
	At   time.Time `json:"at,omitzero"`
}

// ShellContext is what the shell needs to name the work evidence points at,
// for each session carrying a branch the goal and the branch, and the agents
// a goal's workflow canvas draws. The user watches those agents there and
// on their session pages; they still talk only to Orb.
type ShellContext struct {
	Branches map[domain.SessionID]ShellBranch `json:"branches"`
	Agents   map[domain.AgentID]ShellAgent    `json:"agents"`
}

// ShellAgent is an agent as the canvas draws it: its name and its LobeHub
// mark (trusted vendored SVG source; Color says it keeps its own colors).
type ShellAgent struct {
	Name  string `json:"name"`
	Mark  string `json:"mark,omitempty"`
	Color bool   `json:"color,omitempty"`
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
	posts := store.PrioritizedPosts()
	links := map[domain.GoalID][]ShellPostLink{}
	for _, p := range posts {
		if p.GoalID != "" {
			links[p.GoalID] = append(links[p.GoalID], ShellPostLink{ID: p.ID, Headline: p.Headline})
		}
	}
	now := time.Now()
	for _, g := range goals {
		titles[g.ID] = g
		row := ShellRow{
			Kind: surface.Goal, ID: string(g.ID), Headline: g.Title, Status: g.Status,
			Branch: g.Branch, Worktree: g.Worktree, UpdatedAt: g.UpdatedAt,
			Progress: goal.Progress(cat, g), Now: goal.Now(cat, g), Posts: links[g.ID],
		}
		pace := goal.PaceOf(g, now)
		if pace.Total() > 0 {
			row.Pace = &ShellPace{Done: pace.Done, Running: pace.Running, Waiting: pace.Waiting, Failed: pace.Failed,
				Left: goal.LeftText(cat, pace.Left), LeftTip: goal.LeftHint(cat, pace.Left)}
		}
		for _, r := range g.TaskRows() {
			t := r.Task
			left := pace.Branches[t.ID]
			row.Tasks = append(row.Tasks, ShellTask{ID: t.ID, Depth: r.Depth, Title: t.Title, Status: t.Status,
				Activity: t.Activity, Outcome: t.Outcome, Branch: t.Branch,
				Line: goal.Line(cat, r), Attempt: goal.Attempt(cat, t),
				Left: goal.LeftText(cat, left), LeftTip: goal.LeftHint(cat, left),
				ParentID: t.ParentID, DependsOn: t.DependsOn, AgentID: t.AgentID, SessionID: t.SessionID})
		}
		for _, q := range g.Requests {
			row.Requests = append(row.Requests, ShellRequest{Text: q.Text, At: q.At})
		}
		out.Goals = append(out.Goals, row)
	}
	for _, p := range posts {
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
	ctx := ShellContext{Branches: map[domain.SessionID]ShellBranch{}, Agents: map[domain.AgentID]ShellAgent{}}
	for _, g := range store.Goals() {
		for _, ss := range g.Sessions {
			ctx.Branches[ss.ID] = ShellBranch{GoalID: g.ID, Goal: g.Title}
		}
		for _, t := range g.Tasks {
			if t.SessionID != "" {
				ctx.Branches[t.SessionID] = ShellBranch{GoalID: g.ID, Goal: g.Title, Task: t.Title}
			}
			if t.AgentID != "" {
				ctx.Agents[t.AgentID] = shellAgent(store, t.AgentID)
			}
		}
		for _, ss := range g.Sessions {
			if ss.AgentID != "" {
				ctx.Agents[ss.AgentID] = shellAgent(store, ss.AgentID)
			}
		}
	}
	return ctx
}

func shellAgent(store *runtime.Store, id domain.AgentID) ShellAgent {
	a := ShellAgent{Name: agent.Name(store.State.Agents, id)}
	if svg, color, ok := icons.Source(string(id)); ok {
		a.Mark, a.Color = string(svg), color
	}
	return a
}

// ShellSession is a branch's agent session as its read-only page shows it:
// where it stands, its plan and its timeline, oldest entry first.
type ShellSession struct {
	ID       domain.SessionID     `json:"id"`
	AgentID  domain.AgentID       `json:"agentId,omitempty"`
	Title    string               `json:"title,omitempty"`
	Status   domain.SessionStatus `json:"status,omitempty"`
	Activity string               `json:"activity,omitempty"`
	Problem  string               `json:"problem,omitempty"`
	Cwd      string               `json:"cwd,omitempty"`
	Plan     []ShellPlanStep      `json:"plan,omitempty"`
	Entries  []ShellEntry         `json:"entries"`
}

// ShellPlanStep is one step of the agent's plan.
type ShellPlanStep struct {
	Text   string                `json:"text"`
	Status domain.PlanStepStatus `json:"status"`
}

// ShellEntry is one timeline entry.
type ShellEntry struct {
	Seq        int              `json:"seq"`
	At         time.Time        `json:"at,omitzero"`
	Kind       domain.EntryKind `json:"kind"`
	Text       string           `json:"text,omitempty"`
	By         string           `json:"by,omitempty"`
	Tool       *ShellTool       `json:"tool,omitempty"`
	Permission *ShellAsk        `json:"permission,omitempty"`
	Answer     string           `json:"answer,omitempty"`
}

// ShellTool is a tool call with the files it changed.
type ShellTool struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	Kind      string            `json:"kind,omitempty"`
	Status    domain.ToolStatus `json:"status,omitempty"`
	Locations []string          `json:"locations,omitempty"`
	Output    string            `json:"output,omitempty"`
	Diffs     []ShellDiff       `json:"diffs,omitempty"`
}

// ShellDiff is one file edit.
type ShellDiff struct {
	Path string `json:"path"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
}

// ShellAsk is a permission the agent asked for.
type ShellAsk struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail,omitempty"`
	Options []string `json:"options,omitempty"`
}

// SessionInfo reads a session's state from the store. Call it on the main
// thread; ok is false when no goal's branch runs in that session.
func SessionInfo(store *runtime.Store, id domain.SessionID) (ShellSession, bool) {
	known := false
	for _, g := range store.Goals() {
		for _, t := range g.Tasks {
			if t.SessionID == id {
				known = true
			}
		}
		if slices.ContainsFunc(g.Sessions, func(s domain.Session) bool { return s.ID == id }) {
			known = true
		}
	}
	if !known {
		return ShellSession{}, false
	}
	out := ShellSession{ID: id, Entries: []ShellEntry{}}
	for _, s := range store.State.Sessions {
		if s.ID != id {
			continue
		}
		out.AgentID, out.Title, out.Status, out.Activity, out.Problem, out.Cwd = s.AgentID, s.Title, s.Status, s.Activity, s.Problem, s.Cwd
		for _, p := range s.Plan {
			out.Plan = append(out.Plan, ShellPlanStep{Text: p.Text, Status: p.Status})
		}
	}
	return out, true
}

// WithTimeline fills the session's entries. It calls the daemon, so call it
// off the main thread.
func (s ShellSession) WithTimeline(entries []domain.Entry) ShellSession {
	s.Entries = make([]ShellEntry, 0, len(entries))
	for _, e := range entries {
		out := ShellEntry{Seq: e.Seq, At: e.At, Kind: e.Kind, Text: e.Text, By: e.By, Answer: e.Answer}
		if t := e.Tool; t != nil {
			tool := &ShellTool{ID: t.ID, Title: t.Title, Kind: t.Kind, Status: t.Status, Locations: t.Locations, Output: t.Output}
			for _, d := range t.Diffs {
				tool.Diffs = append(tool.Diffs, ShellDiff{Path: d.Path, Old: d.OldText, New: d.NewText})
			}
			out.Tool = tool
		}
		if p := e.Permission; p != nil {
			ask := &ShellAsk{Title: p.Title, Detail: p.Detail}
			for _, o := range p.Options {
				ask.Options = append(ask.Options, o.Name)
			}
			out.Permission = ask
		}
		s.Entries = append(s.Entries, out)
	}
	return s
}
