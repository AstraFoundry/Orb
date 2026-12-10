package home

import (
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/widgets/board"
)

// Tools is what Home tells Orb (ADR 013): the board beside the conversation
// (ADR 027) and the goals on the stage. Home asks nothing of the user,
// so it offers no tools of its own; Orb opens things with go_to.
func Tools(store *runtime.Store) runtime.PageDecl {
	// The board beside the conversation: what Orb's latest reply talks
	// about, or the work running now (ADR 027).
	var shown []map[string]any
	mode, items := board.Content(store)
	for _, it := range items {
		if it.Post.ID != "" {
			shown = append(shown, map[string]any{"post": it.Post.ID, "headline": it.Post.Headline})
		} else {
			shown = append(shown, map[string]any{"goal": it.Goal.ID, "title": it.Goal.Title, "status": it.Goal.Status})
		}
	}
	boardMode := map[board.Mode]string{board.None: "", board.Mentioned: "mentioned", board.Running: "running"}[mode]
	var goals []map[string]any
	for _, g := range store.Goals() {
		goals = append(goals, map[string]any{"goal": g.ID, "title": g.Title, "status": g.Status})
	}
	return runtime.PageDecl{
		Title:   store.Copy().Text(copy.AppName),
		Context: map[string]any{"page": "home", "board": boardMode, "board_items": shown, "goals": goals},
	}
}
