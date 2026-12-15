package goals

import (
	"strings"

	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/features/search"
	"orb.local/desktop/ui/shared/runtime"
)

// Search returns the keys ("post:<id>", "goal:<id>", "decision:…") of the
// rows a query matches, in list order (ADR 023). Call it on the main thread.
func Search(store *runtime.Store, query string) []string {
	return search.Filter(query, searchItems(store))
}

func searchItems(store *runtime.Store) []search.Item {
	projects := store.Surface.Projects
	projectName := func(id domain.ProjectID) string {
		p, _ := projects.Project(id)
		return p.Name
	}
	var items []search.Item
	goals := map[domain.GoalID]runtime.GoalSummary{}
	addGoal := func(g runtime.GoalSummary, archived bool) {
		goals[g.ID] = g
		var text strings.Builder
		text.WriteString(g.Title + " " + g.Branch + " ")
		for _, t := range g.Tasks {
			text.WriteString(t.Title + " " + t.Outcome + " " + t.Activity + " ")
		}
		for _, q := range g.Requests {
			text.WriteString(q.Text + " ")
		}
		if d, ok := store.Detail(runtime.GoalTarget(g.ID)); ok {
			text.WriteString(d.PlainText())
		}
		items = append(items, search.Item{Key: "goal:" + string(g.ID), Text: text.String(),
			Project: g.Project.Name, Tags: g.Tags, States: goalStates(g, archived), Kind: "goal"})
	}
	for _, g := range store.Goals() {
		addGoal(g, false)
	}
	for _, g := range store.ArchivedGoals() {
		addGoal(g, true)
	}
	addPost := func(p runtime.SurfaceSummary, archived bool) {
		d, _ := store.Detail(p.SurfaceTarget)
		g := goals[p.GoalID]
		states := []string{string(runtime.LayerOf(p, d))}
		if p.Rank == domain.FeedBlocking {
			states = append(states, "blocked", "needs-you")
		}
		if d.Delivery != nil && d.Delivery.Pinned {
			states = append(states, "pinned")
		}
		if d.Delivery != nil && d.Delivery.Muted {
			states = append(states, "muted")
		}
		if archived {
			states = append(states, "archived")
		}
		items = append(items, search.Item{Key: "post:" + p.ID, Text: p.Headline + " " + g.Title + " " + d.PlainText(),
			Project: projectName(g.Project.ID), Tags: g.Tags, States: states, Kind: string(p.PostKind)})
	}
	for _, p := range store.PrioritizedPosts() {
		addPost(p, false)
	}
	for _, a := range store.Archived() {
		if a.Kind == surface.Post {
			addPost(a, true)
		}
	}
	for _, d := range store.Decisions() {
		g := goals[d.GoalID]
		items = append(items, search.Item{Key: d.Key(), Text: d.Title + " " + d.Comment.Text + " " + d.Ask.Detail,
			Project: g.Project.Name, Tags: g.Tags, States: []string{"decision", "blocked", "needs-you", "now"}, Kind: "decision"})
	}
	return items
}

// goalStates are the is: words a goal answers to.
func goalStates(g runtime.GoalSummary, archived bool) []string {
	var out []string
	switch g.Status {
	case domain.GoalNeedsYou:
		out = append(out, "needs-you", "blocked")
	case domain.GoalWaitingExternal:
		out = append(out, "waiting")
	case domain.GoalCompleted:
		out = append(out, "done")
	default:
		out = append(out, "active")
	}
	for _, t := range g.Tasks {
		switch t.Status {
		case domain.GoalTaskRunning:
			out = append(out, "running")
		case domain.GoalTaskFailed:
			out = append(out, "failed")
		}
	}
	if archived {
		out = append(out, "archived")
	}
	return out
}
