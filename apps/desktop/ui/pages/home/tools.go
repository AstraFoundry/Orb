package home

import (
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Tools is what Home tells Orb (ADR 013): the messages it pushes beside the
// conversation and the goals on the stage. Home asks nothing of the user,
// so it offers no tools of its own; Orb opens things with go_to.
func Tools(store *runtime.Store) runtime.PageDecl {
	var pushed []map[string]any
	for i, fc := range store.PushedCards() {
		if i == 8 {
			break
		}
		item := map[string]any{"rank": fc.Rank}
		if fc.IsPost() {
			item["post"], item["headline"] = fc.Post.ID, fc.Post.Headline
		} else {
			item["headline"] = fc.Item.Title
		}
		pushed = append(pushed, item)
	}
	var goals []map[string]any
	for _, g := range store.Goals() {
		goals = append(goals, map[string]any{"goal": g.ID, "title": g.Title, "status": g.Status})
	}
	return runtime.PageDecl{
		Title:   store.Copy().Text(copy.AppName),
		Context: map[string]any{"page": "home", "pushed": pushed, "goals": goals},
	}
}
