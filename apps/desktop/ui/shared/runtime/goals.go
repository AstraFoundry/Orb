package runtime

import (
	"slices"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
)

// GoalSummary is a goal as the sidebar, the stage and the feed show it: an
// outcome Orb's superagent opened, with the branch tasks it split the work
// into. The user follows the goal and its branches and talks to Orb about
// them; the agents behind the branches stay Orb's business.
type GoalSummary struct {
	ID domain.GoalID
	// Key is unique among the goals shown.
	Key      string
	Title    string
	Status   domain.GoalStatus
	Branch   string
	Worktree string
	// Tasks are the goal's branch tasks in plan order, each branch's own
	// branches right under it.
	Tasks []domain.GoalTask
	// Requests are the user's requests Orb folded into the goal, oldest first.
	Requests []domain.GoalRequest
	// Sessions carry the branches out; they only feed unread state.
	Sessions []domain.Session
	// Posts are this goal's posts by priority.
	Posts []SurfaceSummary
	// Project is the project Orb filed the goal in (zero when unfiled),
	// Tags its topic tags (ADR 023).
	Project   ProjectInfo
	Tags      []string
	UpdatedAt time.Time
}

// TaskAttention orders branch tasks by how much they need the user: waiting
// on the user, failed, running, queued, waiting externally, done, cancelled.
func TaskAttention(s domain.GoalTaskStatus) int {
	switch s {
	case domain.GoalTaskNeedsYou:
		return 0
	case domain.GoalTaskFailed:
		return 1
	case domain.GoalTaskRunning:
		return 2
	case domain.GoalTaskQueued:
		return 3
	case domain.GoalTaskWaitingExternal:
		return 4
	case domain.GoalTaskDone:
		return 5
	}
	return 6
}

// Lead is the branch that most needs the user.
func (g GoalSummary) Lead() (domain.GoalTask, bool) {
	var lead domain.GoalTask
	found := false
	for _, t := range g.Tasks {
		if !found || TaskAttention(t.Status) < TaskAttention(lead.Status) ||
			TaskAttention(t.Status) == TaskAttention(lead.Status) && t.UpdatedAt.After(lead.UpdatedAt) {
			lead, found = t, true
		}
	}
	return lead, found
}

// Attention orders goals: 0 waits on the user, then failed, working, unread,
// settled, archived.
func (g GoalSummary) Attention() int {
	if g.Status == domain.GoalArchived {
		return 5
	}
	if lead, ok := g.Lead(); ok {
		switch TaskAttention(lead.Status) {
		case 0:
			return 0
		case 1:
			return 1
		case 2, 3, 4:
			return 2
		}
	} else if g.Status == domain.GoalNeedsYou {
		return 0
	} else if g.Status == domain.GoalActive || g.Status == domain.GoalWaitingExternal {
		return 2
	}
	if g.Unread() > 0 {
		return 3
	}
	return 4
}

// Unread counts results of the goal's branches the user has not seen.
func (g GoalSummary) Unread() int {
	n := 0
	for _, s := range g.Sessions {
		n += s.Unread
	}
	return n
}

// Waiting reports whether the goal waits on the user.
func (g GoalSummary) Waiting() bool { return g.Attention() == 0 }

// Working reports whether a branch of the goal runs right now.
func (g GoalSummary) Working() bool {
	for _, t := range g.Tasks {
		if t.Status == domain.GoalTaskRunning || t.Status == domain.GoalTaskQueued {
			return true
		}
	}
	return len(g.Tasks) == 0 && g.Status == domain.GoalActive
}

// Done counts the goal's settled-done branches.
func (g GoalSummary) Done() int {
	n := 0
	for _, t := range g.Tasks {
		if t.Status == domain.GoalTaskDone {
			n++
		}
	}
	return n
}

// TaskRow is a branch task with how deep it branches off the goal and,
// while it has not started, the branches it waits for.
type TaskRow struct {
	Task  domain.GoalTask
	Depth int
	// Waits are the titles of prerequisite branches still queued or running.
	Waits []string
	// Stuck are the titles of prerequisite branches that failed or were
	// cancelled: the branch cannot start until one is retried.
	Stuck []string
}

// TaskRows lists the goal's branches as a tree: each branch, then its own
// branches indented under it.
func (g GoalSummary) TaskRows() []TaskRow {
	known := map[domain.GoalTaskID]bool{}
	for _, t := range g.Tasks {
		known[t.ID] = true
	}
	children := map[domain.GoalTaskID][]domain.GoalTask{}
	var roots []domain.GoalTask
	for _, t := range g.Tasks {
		if t.ParentID != "" && known[t.ParentID] && t.ParentID != t.ID {
			children[t.ParentID] = append(children[t.ParentID], t)
		} else {
			roots = append(roots, t)
		}
	}
	var rows []TaskRow
	seen := map[domain.GoalTaskID]bool{}
	var walk func(t domain.GoalTask, depth int)
	walk = func(t domain.GoalTask, depth int) {
		if seen[t.ID] {
			return
		}
		seen[t.ID] = true
		row := TaskRow{Task: t, Depth: depth}
		if t.Status == domain.GoalTaskQueued {
			row.Waits, row.Stuck = g.blockers(t)
		}
		rows = append(rows, row)
		for _, child := range children[t.ID] {
			walk(child, depth+1)
		}
	}
	for _, t := range roots {
		walk(t, 0)
	}
	return rows
}

// blockers splits t's unfinished prerequisites into those still on their
// way and those that failed or were cancelled.
func (g GoalSummary) blockers(t domain.GoalTask) (waits, stuck []string) {
	for _, id := range t.DependsOn {
		dep, ok := g.Task(id)
		if !ok {
			continue
		}
		switch {
		case dep.Status == domain.GoalTaskDone:
		case dep.Status == domain.GoalTaskFailed || dep.Status == domain.GoalTaskCancelled:
			stuck = append(stuck, dep.Title)
		default:
			waits = append(waits, dep.Title)
		}
	}
	return waits, stuck
}

// Task finds a branch of the goal.
func (g GoalSummary) Task(id domain.GoalTaskID) (domain.GoalTask, bool) {
	for _, t := range g.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return domain.GoalTask{}, false
}

// Attention orders a session by how much it needs the user: waiting first,
// then failed, working, unread, settled, closed.
func Attention(s domain.Session) int {
	switch {
	case s.Status == domain.SessionWaiting:
		return 0
	case s.Status == domain.SessionFailed && s.Unread > 0:
		return 1
	case s.Status == domain.SessionWorking || s.Status == domain.SessionStarting || s.Status == domain.SessionWaitingExternal:
		return 2
	case s.Unread > 0:
		return 3
	case s.Status == domain.SessionClosed:
		return 5
	}
	return 4
}

// Goals returns the goals Orb's superagent opened, most urgent first.
// Sessions no goal claims are Orb's own work in progress and are not shown.
// Archived goals are left out; ArchivedGoals has them.
func (s *Store) Goals() []GoalSummary {
	sessions := s.sessionsByID()
	posts := s.PrioritizedPosts()
	var goals []GoalSummary
	for _, sum := range s.Surface.Goals {
		if sum.Status == domain.GoalArchived {
			continue
		}
		goals = append(goals, s.goalOf(sum, sessions, posts))
	}
	slices.SortStableFunc(goals, func(a, b GoalSummary) int {
		if ra, rb := a.Attention(), b.Attention(); ra != rb {
			return ra - rb
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return goals
}

// ArchivedGoals returns the goals the user archived, most recent first.
func (s *Store) ArchivedGoals() []GoalSummary {
	sessions := s.sessionsByID()
	var goals []GoalSummary
	for _, sum := range s.Surface.Archived {
		if sum.Kind == surface.Goal {
			goals = append(goals, s.goalOf(sum, sessions, nil))
		}
	}
	return goals
}

// Archived returns the posts and goals the user archived, most recent first.
func (s *Store) Archived() []SurfaceSummary { return slices.Clone(s.Surface.Archived) }

func (s *Store) sessionsByID() map[domain.SessionID]domain.Session {
	sessions := map[domain.SessionID]domain.Session{}
	for _, ss := range s.State.Sessions {
		sessions[ss.ID] = ss
	}
	return sessions
}

// goalOf builds a goal from its summary and detail, its branches' sessions
// and the posts written about it.
func (s *Store) goalOf(sum SurfaceSummary, sessions map[domain.SessionID]domain.Session, posts []SurfaceSummary) GoalSummary {
	g := GoalSummary{ID: domain.GoalID(sum.ID), Key: "goal:" + sum.ID, Title: sum.Headline, Status: sum.Status, UpdatedAt: sum.UpdatedAt}
	if g.Title == "" {
		g.Title = sum.ID
	}
	var ids []domain.SessionID
	if d, ok := s.Surface.Details[sum.SurfaceTarget]; ok {
		if d.Worktree != nil {
			g.Branch, g.Worktree = d.Worktree.Branch, d.Worktree.Path
		}
		if d.Tasks != nil {
			g.Tasks = slices.Clone(d.Tasks.Tasks)
			g.Requests = slices.Clone(d.Tasks.Requests)
		}
		if d.Sessions != nil {
			ids = d.Sessions.SessionIDs
		}
	}
	for _, t := range g.Tasks {
		if t.SessionID != "" && !slices.Contains(ids, t.SessionID) {
			ids = append(ids, t.SessionID)
		}
	}
	for _, id := range ids {
		if ss, ok := sessions[id]; ok {
			g.Sessions = append(g.Sessions, ss)
		}
	}
	if g.Tasks == nil {
		// An orbd without branch tasks: each session stands for one.
		g.Tasks = tasksFromSessions(g.ID, g.Sessions)
	}
	if len(g.Tasks) > 0 && g.Status != domain.GoalArchived {
		g.Status = domain.GoalStatusOf(g.Tasks)
	}
	for _, t := range g.Tasks {
		if t.UpdatedAt.After(g.UpdatedAt) {
			g.UpdatedAt = t.UpdatedAt
		}
	}
	for _, p := range posts {
		if p.GoalID == g.ID {
			g.Posts = append(g.Posts, p)
		}
	}
	if f, ok := s.Surface.Projects.Goals[g.ID]; ok {
		g.Project, _ = s.Surface.Projects.Project(f.Project)
		g.Tags = slices.Clone(f.Tags)
	}
	return g
}

// Goal finds a shown goal by ID.
func (s *Store) Goal(id domain.GoalID) (GoalSummary, bool) {
	for _, g := range s.Goals() {
		if g.ID == id {
			return g, true
		}
	}
	return GoalSummary{}, false
}

// GoalOfSession finds the goal whose branch a session carries out.
func (s *Store) GoalOfSession(id domain.SessionID) (GoalSummary, domain.GoalTask, bool) {
	for _, g := range s.Goals() {
		// An agent's session can carry several branches in turn; the one
		// it carries now is the latest.
		var found domain.GoalTask
		for _, t := range g.Tasks {
			if t.SessionID == id && (found.ID == "" || t.UpdatedAt.After(found.UpdatedAt)) {
				found = t
			}
		}
		if found.ID != "" {
			return g, found, true
		}
		for _, ss := range g.Sessions {
			if ss.ID == id {
				return g, domain.GoalTask{}, true
			}
		}
	}
	return GoalSummary{}, domain.GoalTask{}, false
}

func tasksFromSessions(goal domain.GoalID, sessions []domain.Session) []domain.GoalTask {
	var tasks []domain.GoalTask
	for _, ss := range sessions {
		tasks = append(tasks, domain.GoalTask{
			ID: domain.GoalTaskID(ss.ID), GoalID: goal, Title: ss.Title, Status: taskStatus(ss.Status),
			Activity: ss.Activity, AgentID: ss.AgentID, SessionID: ss.ID, Branch: ss.WorktreeBranch,
			CreatedAt: ss.CreatedAt, UpdatedAt: ss.UpdatedAt,
		})
	}
	slices.SortStableFunc(tasks, func(a, b domain.GoalTask) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return tasks
}

func taskStatus(s domain.SessionStatus) domain.GoalTaskStatus {
	switch s {
	case domain.SessionStarting:
		return domain.GoalTaskQueued
	case domain.SessionWorking:
		return domain.GoalTaskRunning
	case domain.SessionWaiting:
		return domain.GoalTaskNeedsYou
	case domain.SessionWaitingExternal:
		return domain.GoalTaskWaitingExternal
	case domain.SessionFailed:
		return domain.GoalTaskFailed
	}
	return domain.GoalTaskDone
}

// FeedCard is one message Home pushes: a post, or a feed item no post
// covers yet. It only tells; every decision is answered in the Feed.
type FeedCard struct {
	Post SurfaceSummary  // set for a post (Post.ID != "")
	Item domain.FeedItem // set for an uncovered feed item (Item.ID != "")
	Rank domain.FeedRank
	At   time.Time
}

// FeedCards merges posts and feed items: an item a post mirrors (by topic,
// trigger, or a session of the post's goal) folds into that post, raising
// it to blocking when it waits on the user; the rest stand alone. Blocking first, then worth a
// look, then quiet; muted posts stay out.
func (s *Store) FeedCards() []FeedCard {
	posts := s.PrioritizedPosts()
	goalSessions := map[domain.GoalID][]domain.SessionID{}
	for _, g := range s.Goals() {
		for _, ss := range g.Sessions {
			goalSessions[g.ID] = append(goalSessions[g.ID], ss.ID)
		}
	}
	var cards []FeedCard
	index := map[string]int{}
	for _, p := range posts {
		if d, ok := s.Surface.Details[p.SurfaceTarget]; ok && d.Delivery != nil && d.Delivery.Muted {
			continue
		}
		index[p.ID] = len(cards)
		cards = append(cards, FeedCard{Post: p, Rank: p.Rank, At: p.UpdatedAt})
	}
	covering := func(it domain.FeedItem) (int, bool) {
		for _, p := range posts {
			if p.TopicKey == "feed:"+string(it.ID) || (it.TriggerID != "" && p.TopicKey == "trigger:"+string(it.TriggerID)) {
				i, ok := index[p.ID]
				return i, ok
			}
		}
		if it.SessionID == "" {
			return 0, false
		}
		for _, p := range posts {
			if p.GoalID != "" && slices.Contains(goalSessions[p.GoalID], it.SessionID) {
				i, ok := index[p.ID]
				return i, ok
			}
		}
		return 0, false
	}
	for _, it := range s.State.Feed {
		if i, ok := covering(it); ok {
			if it.Kind == domain.FeedNeedsYou {
				cards[i].Rank = domain.FeedBlocking
			}
			continue
		}
		cards = append(cards, FeedCard{Item: it, Rank: itemRank(it), At: it.CreatedAt})
	}
	slices.SortStableFunc(cards, func(a, b FeedCard) int {
		if ra, rb := RankOrder(a.Rank), RankOrder(b.Rank); ra != rb {
			return ra - rb
		}
		return b.At.Compare(a.At)
	})
	return cards
}

// PushedCards are the cards Home pushes beside the conversation: what waits
// on the user and what is worth a look. Quiet cards stay in the Feed's
// Activity and are never pushed (ADR 023).
func (s *Store) PushedCards() []FeedCard {
	var out []FeedCard
	for _, c := range s.FeedCards() {
		if c.Rank != domain.FeedQuiet {
			out = append(out, c)
		}
	}
	return out
}

func itemRank(it domain.FeedItem) domain.FeedRank {
	switch it.Kind {
	case domain.FeedNeedsYou:
		return domain.FeedBlocking
	case domain.FeedBrief, domain.FeedLearned:
		return domain.FeedQuiet
	}
	return domain.FeedSpeak
}

// FeedBadge counts what waits on the user in the Feed's "Needs you": the
// blocking cards and the decisions asked in goals' comments, which the
// queue lists too (ADR 023). A post's own ask already makes it blocking.
func (s *Store) FeedBadge() int {
	n := 0
	asking := map[domain.GoalID]bool{}
	for _, d := range s.Decisions() {
		if d.Target.Kind == surface.Goal {
			asking[d.GoalID] = true
			n++
		}
	}
	for _, c := range s.FeedCards() {
		// A post blocking on its goal's question is that question.
		if c.Rank == domain.FeedBlocking && !(c.IsPost() && asking[c.Post.GoalID]) {
			n++
		}
	}
	return n
}

// GoalsBadge counts the goals that wait on the user.
func (s *Store) GoalsBadge() int {
	n := 0
	for _, g := range s.Goals() {
		if g.Waiting() {
			n++
		}
	}
	return n
}

// IsPost reports whether the card is a post.
func (c FeedCard) IsPost() bool { return c.Post.ID != "" && c.Post.Kind == surface.Post }
