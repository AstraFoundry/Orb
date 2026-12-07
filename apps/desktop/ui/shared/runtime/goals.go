package runtime

import (
	"regexp"
	"slices"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
)

// GoalSummary is a goal as the sidebar, the stage and the feed show it: what
// the user asked for, with the sessions of every agent working toward it.
type GoalSummary struct {
	// ID is the orbd goal; empty for a goal derived from sessions alone.
	ID domain.GoalID
	// Key is unique among the goals shown.
	Key      string
	Title    string
	Status   domain.GoalStatus
	Branch   string
	Worktree string
	// Sessions are sorted by attention: the lead session first.
	Sessions []domain.Session
	// Agents are distinct, the lead session's agent first.
	Agents []domain.AgentID
	// Posts are this goal's posts by priority.
	Posts     []SurfaceSummary
	UpdatedAt time.Time
}

// Lead is the session that most needs the user.
func (g GoalSummary) Lead() (domain.Session, bool) {
	if len(g.Sessions) == 0 {
		return domain.Session{}, false
	}
	return g.Sessions[0], true
}

// Attention orders goals as sessions are: 0 waits on the user, then failed,
// working, unread, settled.
func (g GoalSummary) Attention() int {
	a := 4
	switch g.Status {
	case domain.GoalNeedsYou:
		a = 0
	case domain.GoalActive, domain.GoalWaitingExternal:
		a = 2
	case domain.GoalArchived:
		a = 5
	}
	if lead, ok := g.Lead(); ok {
		a = min(a, Attention(lead))
	}
	return a
}

// Unread counts unread entries across the goal's sessions.
func (g GoalSummary) Unread() int {
	n := 0
	for _, s := range g.Sessions {
		n += s.Unread
	}
	return n
}

// Waiting reports whether the goal waits on the user.
func (g GoalSummary) Waiting() bool { return g.Attention() == 0 }

// Working reports whether an agent works toward the goal right now.
func (g GoalSummary) Working() bool {
	for _, s := range g.Sessions {
		if s.Status == domain.SessionWorking || s.Status == domain.SessionStarting {
			return true
		}
	}
	return false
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

func byAttention(in []domain.Session) []domain.Session {
	out := slices.Clone(in)
	slices.SortStableFunc(out, func(a, b domain.Session) int {
		if ra, rb := Attention(a), Attention(b); ra != rb {
			return ra - rb
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return out
}

// GoalGroups returns the goals to show, most urgent first, and the open
// sessions that belong to none. Without orbd goals yet, sessions that share
// a worktree form one goal and the others a goal each.
func (s *Store) GoalGroups() (goals []GoalSummary, orphans []domain.Session) {
	var open []domain.Session
	for _, ss := range s.State.Sessions {
		if ss.Status != domain.SessionClosed {
			open = append(open, ss)
		}
	}
	open = byAttention(open)
	if len(s.Surface.Goals) == 0 {
		goals = deriveGoals(open)
	} else {
		goals, orphans = s.surfaceGoals(open)
	}
	slices.SortStableFunc(goals, func(a, b GoalSummary) int {
		if ra, rb := a.Attention(), b.Attention(); ra != rb {
			return ra - rb
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return goals, orphans
}

func (s *Store) surfaceGoals(open []domain.Session) ([]GoalSummary, []domain.Session) {
	byID := map[domain.SessionID]domain.Session{}
	for _, ss := range open {
		byID[ss.ID] = ss
	}
	posts := s.PrioritizedPosts()
	used := map[domain.SessionID]bool{}
	var goals []GoalSummary
	for _, sum := range s.Surface.Goals {
		if sum.Status == domain.GoalArchived {
			continue
		}
		g := GoalSummary{ID: domain.GoalID(sum.ID), Key: "goal:" + sum.ID, Title: sum.Headline, Status: sum.Status, UpdatedAt: sum.UpdatedAt}
		if g.Title == "" {
			g.Title = sum.ID
		}
		if d, ok := s.Surface.Details[sum.SurfaceTarget]; ok {
			if d.Worktree != nil {
				g.Branch, g.Worktree = d.Worktree.Branch, d.Worktree.Path
			}
			if d.Sessions != nil {
				for _, id := range d.Sessions.SessionIDs {
					if ss, ok := byID[id]; ok && !used[id] {
						used[id] = true
						g.Sessions = append(g.Sessions, ss)
					}
				}
			}
		}
		for _, p := range posts {
			if p.GoalID == g.ID {
				g.Posts = append(g.Posts, p)
			}
		}
		goals = append(goals, finish(g))
	}
	var orphans []domain.Session
	for _, ss := range open {
		if !used[ss.ID] {
			orphans = append(orphans, ss)
		}
	}
	return goals, orphans
}

func deriveGoals(open []domain.Session) []GoalSummary {
	var goals []GoalSummary
	index := map[string]int{}
	for _, ss := range open {
		key := "session:" + string(ss.ID)
		if ss.WorktreePath != "" {
			key = "worktree:" + ss.WorktreePath
		}
		i, ok := index[key]
		if !ok {
			i = len(goals)
			index[key] = i
			goals = append(goals, GoalSummary{Key: key, Title: ss.Title, Branch: ss.WorktreeBranch, Worktree: ss.WorktreePath})
		}
		goals[i].Sessions = append(goals[i].Sessions, ss)
	}
	for i := range goals {
		goals[i] = finish(goals[i])
		goals[i].Status = derivedStatus(goals[i])
	}
	return goals
}

// finish sorts a goal's sessions and fills in its agents and activity.
func finish(g GoalSummary) GoalSummary {
	g.Sessions = byAttention(g.Sessions)
	for _, ss := range g.Sessions {
		if !slices.Contains(g.Agents, ss.AgentID) {
			g.Agents = append(g.Agents, ss.AgentID)
		}
		if ss.UpdatedAt.After(g.UpdatedAt) {
			g.UpdatedAt = ss.UpdatedAt
		}
	}
	return g
}

func derivedStatus(g GoalSummary) domain.GoalStatus {
	lead, _ := g.Lead()
	switch {
	case lead.Status == domain.SessionWaiting || lead.Status == domain.SessionFailed:
		return domain.GoalNeedsYou
	case lead.Status == domain.SessionWaitingExternal:
		return domain.GoalWaitingExternal
	case g.Working():
		return domain.GoalActive
	}
	return domain.GoalCompleted
}

// FeedCard is one card of the feed preview: a post, with the actions of the
// feed items it stands for, or a feed item no post covers yet.
type FeedCard struct {
	Post    SurfaceSummary  // set for a post (Post.ID != "")
	Item    domain.FeedItem // set for an uncovered feed item (Item.ID != "")
	Rank    domain.FeedRank
	Actions []FeedCardAction
	At      time.Time
}

// FeedCardAction is a feed item's action offered on a card.
type FeedCardAction struct {
	Item   domain.FeedID
	Action domain.FeedAction
	// Urgent actions wait on the user (a permission).
	Urgent bool
}

// FeedCards merges posts and feed items: an item a post mirrors (by topic,
// trigger, or a session of the post's goal) folds into that post, bringing
// its decisions along; the rest stand alone. Blocking first, then worth a
// look, then quiet; muted posts stay out.
func (s *Store) FeedCards() []FeedCard {
	posts := s.PrioritizedPosts()
	goalSessions := map[domain.GoalID][]domain.SessionID{}
	for _, g := range s.Surface.Goals {
		if d, ok := s.Surface.Details[g.SurfaceTarget]; ok && d.Sessions != nil {
			goalSessions[domain.GoalID(g.ID)] = d.Sessions.SessionIDs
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
		decision := it.Kind == domain.FeedNeedsYou || it.Kind == domain.FeedSuggestion
		if i, ok := covering(it); ok {
			if decision {
				for _, a := range it.Actions {
					cards[i].Actions = append(cards[i].Actions, FeedCardAction{Item: it.ID, Action: a, Urgent: it.Kind == domain.FeedNeedsYou})
				}
			}
			if it.Kind == domain.FeedNeedsYou {
				cards[i].Rank = domain.FeedBlocking
			}
			continue
		}
		card := FeedCard{Item: it, Rank: itemRank(it), At: it.CreatedAt}
		for _, a := range it.Actions {
			card.Actions = append(card.Actions, FeedCardAction{Item: it.ID, Action: a, Urgent: it.Kind == domain.FeedNeedsYou})
		}
		cards = append(cards, card)
	}
	slices.SortStableFunc(cards, func(a, b FeedCard) int {
		if ra, rb := RankOrder(a.Rank), RankOrder(b.Rank); ra != rb {
			return ra - rb
		}
		return b.At.Compare(a.At)
	})
	return cards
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

// FeedBadge counts what blocks on the user in the feed.
func (s *Store) FeedBadge() int {
	n := 0
	for _, c := range s.FeedCards() {
		if c.Rank == domain.FeedBlocking {
			n++
		}
	}
	return n
}

// PostAgents are the agents behind a post: those working toward its goal,
// then those who commented.
func (s *Store) PostAgents(p SurfaceSummary) []domain.AgentID {
	var out []domain.AgentID
	add := func(id domain.AgentID) {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if g, ok := s.Surface.Details[GoalTarget(p.GoalID)]; ok && p.GoalID != "" && g.Sessions != nil {
		for _, id := range g.Sessions.SessionIDs {
			for _, ss := range s.State.Sessions {
				if ss.ID == id {
					add(ss.AgentID)
				}
			}
		}
	}
	if d, ok := s.Surface.Details[p.SurfaceTarget]; ok {
		for _, id := range d.Agents() {
			add(id)
		}
	}
	return out
}

// ReviewRequest is the user's review request with a reviewer @mentioned,
// since orbd hands a comment only to the agent it mentions. A request that
// names an agent is kept; otherwise the first ready agent not behind the
// post reviews it, or any ready agent when all are.
func (s *Store) ReviewRequest(t SurfaceTarget, text string) string {
	if Mention(text) != "" {
		return text
	}
	var behind []domain.AgentID
	if t.Kind == surface.Post {
		for _, p := range s.Surface.Posts {
			if p.SurfaceTarget == t {
				behind = s.PostAgents(p)
			}
		}
	} else if d, ok := s.Surface.Details[t]; ok && d.Sessions != nil {
		for _, ss := range s.State.Sessions {
			if slices.Contains(d.Sessions.SessionIDs, ss.ID) {
				behind = append(behind, ss.AgentID)
			}
		}
	}
	var fallback domain.AgentID
	for _, a := range s.State.Agents {
		if a.Availability != domain.AgentReady || !a.Enabled {
			continue
		}
		if !slices.Contains(behind, a.ID) {
			return "@" + string(a.ID) + " " + text
		}
		if fallback == "" {
			fallback = a.ID
		}
	}
	if fallback == "" {
		return text
	}
	return "@" + string(fallback) + " " + text
}

// Mention returns the first agent text @mentions, as orbd reads it.
func Mention(text string) domain.AgentID {
	if m := mentionPattern.FindStringSubmatch(text); m != nil {
		return domain.AgentID(m[1])
	}
	return ""
}

var mentionPattern = regexp.MustCompile(`(?:^|[[:space:]])@([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})\b`)

// IsPost reports whether the card is a post.
func (c FeedCard) IsPost() bool { return c.Post.ID != "" && c.Post.Kind == surface.Post }
