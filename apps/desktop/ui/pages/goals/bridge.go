package goals

import (
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/runtime"
)

// ShellFeed is what the web shell's list shows: posts by priority and goals
// by attention.
type ShellFeed struct {
	Stale bool       `json:"stale"`
	Posts []ShellRow `json:"posts"`
	Goals []ShellRow `json:"goals"`
	// Archived are the posts and goals the user archived, most recent
	// first, for the Archived view of each section.
	Archived []ShellRow `json:"archived"`
	// Decisions are every question waiting on the user, oldest first: the
	// head of the Feed's "Needs you" (ADR 023).
	Decisions []ShellDecision `json:"decisions"`
	// Projects are the projects goals are filed in, with their icons; rows
	// name them by ID. Tags are the tags in use.
	Projects []ShellProject `json:"projects"`
	Tags     []string       `json:"tags"`
}

// ShellProject is a project as the shell groups and marks by it.
type ShellProject struct {
	ID    domain.ProjectID `json:"id"`
	Name  string           `json:"name"`
	Icon  string           `json:"icon,omitempty"`
	Glyph string           `json:"glyph,omitempty"`
	Color string           `json:"color,omitempty"`
}

// ShellDecision is one question in the "Needs you" queue: where it was
// asked, what it asks, the literal command or detail, and the choices with
// Orb's recommendation.
type ShellDecision struct {
	Key         string                `json:"key"`
	Kind        surface.Kind          `json:"kind"`
	ID          string                `json:"id"`
	AskID       string                `json:"askId"`
	ThreadID    string                `json:"threadId"`
	Title       string                `json:"title"`
	GoalID      domain.GoalID         `json:"goalId,omitempty"`
	ProjectID   domain.ProjectID      `json:"projectId,omitempty"`
	Question    string                `json:"question"`
	Detail      string                `json:"detail,omitempty"`
	Who         string                `json:"who"`
	Options     []domain.CommentReply `json:"options"`
	Recommended string                `json:"recommended,omitempty"`
	At          time.Time             `json:"at"`
}

// ShellRow is one row of the shell's list, a post or a goal.
type ShellRow struct {
	Source   string `json:"source,omitempty"`
	Parent   string `json:"parent,omitempty"`
	Order    int    `json:"order"`
	State    string `json:"state,omitempty"`
	Revision int64  `json:"revision,omitempty"`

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
	// Layer is where a post sits in the Feed: now, brief or activity.
	Layer runtime.Layer `json:"layer,omitempty"`
	// ProjectID and Tags are how the goal, or the post's goal, is filed.
	ProjectID domain.ProjectID `json:"projectId,omitempty"`
	Tags      []string         `json:"tags,omitempty"`
	Pinned    bool             `json:"pinned"`
	Muted     bool             `json:"muted"`
	Archived  bool             `json:"archived,omitempty"`
	UpdatedAt time.Time        `json:"updatedAt"`
	// Progress is how far a goal has come ("2 of 5 done"), Now what matters
	// in it right now; both in the user's language.
	Progress string `json:"progress,omitempty"`
	Now      string `json:"now,omitempty"`
	// Pace is the progress strip over a goal's task tree.
	Pace *ShellPace `json:"pace,omitempty"`
	// Tasks are a goal's branches as a tree. FollowUps are what the user
	// added to it after it opened (goal.FollowUps); they read as the user's
	// comments.
	Tasks     []ShellTask    `json:"tasks,omitempty"`
	FollowUps []ShellRequest `json:"followUps,omitempty"`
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

// ShellRequest is a follow-up the user added to a goal. SourceKind and
// SourceID name the post or goal whose comment carried it; both are empty
// for a conversation with Orb.
type ShellRequest struct {
	Text       string    `json:"text"`
	At         time.Time `json:"at,omitzero"`
	SourceKind string    `json:"sourceKind,omitempty"`
	SourceID   string    `json:"sourceId,omitempty"`
}

// ShellContext is what the shell needs to name the work evidence points at,
// for each session carrying a branch the goal and the branch, and the agents
// a goal's workflow canvas draws. The user watches those agents there and
// on their session pages; they still talk only to Orb.
type ShellSchedule struct {
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
	Last    time.Time `json:"last,omitzero"`
	Next    time.Time `json:"next,omitzero"`
	Outcome string    `json:"outcome,omitempty"`
}
type ShellContext struct {
	Schedules map[domain.TriggerID]ShellSchedule `json:"schedules,omitempty"`
	Branches  map[domain.SessionID]ShellBranch   `json:"branches"`
	Agents    map[domain.AgentID]ShellAgent      `json:"agents"`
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
	out := ShellFeed{Stale: store.GoalsStatus.Stale, Posts: []ShellRow{}, Goals: []ShellRow{}}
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
		row := shellGoal(cat, g, links[g.ID], now)
		if detail, ok := store.Detail(runtime.GoalTarget(g.ID)); ok && detail.Board != nil {
			b := detail.Board
			row.Source, row.Parent, row.Order, row.State, row.Revision = b.Source, string(b.Parent), b.Order, b.State, b.Revision
			row.Headline = b.Title
		}
		out.Goals = append(out.Goals, row)
	}
	for _, p := range posts {
		out.Posts = append(out.Posts, shellPost(store, p, titles))
	}
	out.Decisions = []ShellDecision{}
	for _, d := range store.Decisions() {
		out.Decisions = append(out.Decisions, shellDecision(store, d, titles))
	}
	out.Projects = []ShellProject{}
	for _, p := range store.Surface.Projects.Projects {
		out.Projects = append(out.Projects, ShellProject{ID: p.ID, Name: p.Name, Icon: p.Icon, Glyph: p.Glyph, Color: p.Color})
	}
	out.Tags = slices.Clone(store.Surface.Projects.Tags)
	if out.Tags == nil {
		out.Tags = []string{}
	}
	out.Archived = []ShellRow{}
	archivedGoals := map[domain.GoalID]runtime.GoalSummary{}
	for _, g := range store.ArchivedGoals() {
		archivedGoals[g.ID] = g
	}
	for _, sum := range store.Archived() {
		var row ShellRow
		if sum.Kind == surface.Goal {
			row = shellGoal(cat, archivedGoals[domain.GoalID(sum.ID)], nil, now)
		} else {
			row = shellPost(store, sum, titles)
		}
		row.Archived = true
		out.Archived = append(out.Archived, row)
	}
	return out
}

// shellGoal is a goal's row: its progress, pace, branch tree and requests.
func shellGoal(cat copy.Catalog, g runtime.GoalSummary, posts []ShellPostLink, now time.Time) ShellRow {
	row := ShellRow{
		Kind: surface.Goal, ID: string(g.ID), Headline: g.Title, Status: g.Status,
		Branch: g.Branch, Worktree: g.Worktree, UpdatedAt: g.UpdatedAt,
		Progress: goal.Progress(cat, g), Now: goal.Now(cat, g), Posts: posts,
		ProjectID: g.Project.ID, Tags: g.Tags,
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
	for _, q := range goal.FollowUps(g.ID, g.Requests) {
		kind, id := goal.FollowUpSource(q)
		row.FollowUps = append(row.FollowUps, ShellRequest{Text: q.Text, At: q.At, SourceKind: kind, SourceID: id})
	}
	return row
}

// shellPost is a post's row; titles are the shown goals by ID.
func shellPost(store *runtime.Store, p runtime.SurfaceSummary, titles map[domain.GoalID]runtime.GoalSummary) ShellRow {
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
		row.ProjectID, row.Tags = g.Project.ID, g.Tags
	}
	if d.Delivery != nil {
		row.Pinned, row.Muted = d.Delivery.Pinned, d.Delivery.Muted
	}
	row.Layer = runtime.LayerOf(p, d)
	// A live card's latest update says what changed since its body.
	if c, ok := latestUpdate(d); ok && c.CreatedAt.After(p.UpdatedAt.Add(-time.Second)) {
		row.Why = firstLine(c.Text)
	}
	return row
}

// latestUpdate is the newest comment Orb added to a post, the latest state
// of a live card.
func latestUpdate(d runtime.SurfaceDetail) (surface.Comment, bool) {
	var last surface.Comment
	for _, th := range d.Comments.Threads {
		for _, c := range th.Comments {
			if c.Role != domain.CommentHuman && c.Ask == nil && c.CreatedAt.After(last.CreatedAt) {
				last = c
			}
		}
	}
	return last, last.ID != ""
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}

// shellDecision is one question of the queue, named by its goal or post.
func shellDecision(store *runtime.Store, d runtime.Decision, titles map[domain.GoalID]runtime.GoalSummary) ShellDecision {
	out := ShellDecision{
		Key: d.Key(), Kind: d.Target.Kind, ID: d.Target.ID, AskID: d.Ask.ID, ThreadID: d.ThreadID,
		Title: d.Title, GoalID: d.GoalID, Question: d.Comment.Text, Detail: d.Ask.Detail, Who: author(store, store.Copy(), d.Comment),
		Options: d.Ask.Options, Recommended: d.Ask.Recommended, At: d.At,
	}
	if g, ok := titles[d.GoalID]; ok {
		out.ProjectID = g.Project.ID
	}
	if out.Options == nil {
		out.Options = []domain.CommentReply{}
	}
	return out
}

// ContextOf builds the shell's context from the store. Call it on the main
// thread.
func ContextOf(store *runtime.Store) ShellContext {
	ctx := ShellContext{Schedules: map[domain.TriggerID]ShellSchedule{}, Branches: map[domain.SessionID]ShellBranch{}, Agents: map[domain.AgentID]ShellAgent{}}
	for _, g := range store.Goals() {
		if d, ok := store.Detail(runtime.GoalTarget(g.ID)); ok && d.Board != nil {
			for _, tr := range store.State.Triggers {
				if slices.Contains(d.Board.TriggerIDs, tr.ID) {
					ctx.Schedules[tr.ID] = ShellSchedule{tr.Name, tr.Enabled, tr.LastFired, tr.NextFire, tr.LastOutcome}
				}
			}
		}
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
