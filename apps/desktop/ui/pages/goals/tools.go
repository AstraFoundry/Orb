package goals

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// filterNames are the native page's Feed filters as Orb names them, in
// strip order.
var filterNames = []string{"all", "blocking", "deliverables", "watch", "ideas"}

// viewNames are the shell's views of the Feed (ADR 023): what waits on the
// user and Orb's briefs, what merely happened, and what was archived.
var viewNames = []string{"inbox", "activity", "archived"}

// Tools is what the Feed or the Goals page tells Orb (ADR 013): the list
// as the user sees it, the post or goal open with its choices, comments and
// branches, and what Orb may do there for the user.
func Tools(store *runtime.Store, st *State, props Props) runtime.PageDecl {
	return toolsAt(store, st, props, time.Now())
}

func toolsAt(store *runtime.Store, st *State, props Props, now time.Time) runtime.PageDecl {
	cat := store.Copy()
	open, filter := openTarget(store, st, props.Section)
	ctx := map[string]any{}
	d := runtime.PageDecl{}
	if props.Section == Goals {
		d.Title = cat.Text(copy.NavGoals)
		ctx["section"] = "goals"
		var items []map[string]any
		for _, g := range store.Goals() {
			item := map[string]any{"id": g.ID, "title": g.Title, "status": g.Status,
				"now": goal.Now(cat, g), "progress": goal.Progress(cat, g)}
			if left := goal.LeftText(cat, goal.PaceOf(g, now).Left); left != "" {
				item["left"] = left
			}
			items = append(items, item)
		}
		ctx["goals"] = limit(items, 15)
	} else {
		d.Title = cat.Text(copy.FeedTitle)
		ctx["section"] = "feed"
		var items []map[string]any
		if store.SurfaceView != nil {
			ctx["view"] = filter
			var waiting []map[string]any
			for _, q := range store.Decisions() {
				waiting = append(waiting, map[string]any{"in": q.Title, "question": q.Comment.Text, "kind": q.Target.Kind, "id": q.Target.ID})
			}
			ctx["needs_you"] = limit(waiting, 10)
			for _, p := range store.PrioritizedPosts() {
				dd, _ := store.Detail(p.SurfaceTarget)
				layer := runtime.LayerOf(p, dd)
				if (filter == "activity") != (layer == runtime.LayerActivity) {
					continue
				}
				items = append(items, map[string]any{"id": p.ID, "headline": p.Headline, "kind": p.PostKind, "layer": layer})
			}
		} else {
			ctx["filter"] = filter
			for _, p := range posts(store, filterIndex(filter)) {
				items = append(items, map[string]any{"id": p.ID, "headline": p.Headline, "kind": p.PostKind, "rank": p.Rank})
			}
		}
		ctx["posts"] = limit(items, 15)
	}
	if store.SurfaceView != nil && store.Shell.Query != "" {
		ctx["search"] = store.Shell.Query
	}
	if open.ID != "" {
		ctx["open"] = describe(store, open, now)
	}
	d.Context = ctx
	d.Actions = append(d.Actions, openAction(store, props))
	if store.SurfaceView != nil {
		d.Actions = append(d.Actions, searchAction(store))
	}
	if props.Section == Posts && store.SurfaceView != nil {
		d.Actions = append(d.Actions, runtime.PageAction{
			Tool: domain.PageTool{Name: "view", Risk: domain.PageRead,
				Description: "Show a view of the Feed, as the user's view menu does: inbox (what needs the user, then Orb's briefs), activity (everything that merely happened) or archived.",
				Parameters:  runtime.Schema([]string{"view"}, map[string]any{"view": runtime.Str("Which view to show.", viewNames...)})},
			Run: func(raw json.RawMessage) (string, error) {
				var a struct{ View string }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				if !slices.Contains(viewNames, a.View) {
					return "", fmt.Errorf("no view %q", a.View)
				}
				store.FilterSurface(a.View)
				return "Showing " + a.View + ".", nil
			},
		})
	} else if props.Section == Posts {
		d.Actions = append(d.Actions, runtime.PageAction{
			Tool: domain.PageTool{Name: "filter", Risk: domain.PageRead,
				Description: "Show the Feed through a filter, as the user's chips do.",
				Parameters:  runtime.Schema([]string{"filter"}, map[string]any{"filter": runtime.Str("Which posts to show.", filterNames...)})},
			Run: func(raw json.RawMessage) (string, error) {
				var a struct{ Filter string }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				if filterIndex(a.Filter) < 0 {
					return "", fmt.Errorf("no filter %q", a.Filter)
				}
				st.Filter = filterIndex(a.Filter)
				store.FilterSurface(a.Filter)
				return "Showing " + a.Filter + ".", nil
			},
		})
	}
	if open.ID == "" {
		return d
	}
	d.Actions = append(d.Actions, writeActions(store, open)...)
	return d
}

// openTarget is the post or goal the page has open and the Feed's filter:
// the shell's, in the window, or the native page's.
func openTarget(store *runtime.Store, st *State, section Section) (runtime.SurfaceTarget, string) {
	if store.SurfaceView != nil {
		filter := store.Shell.Filter
		if filter == "" {
			filter = "inbox"
			if section == Goals {
				filter = "all"
			}
		}
		sel := store.Shell.Selected
		want := surface.Post
		if section == Goals {
			want = surface.Goal
		}
		if sel.Kind != want {
			sel = runtime.SurfaceTarget{}
		}
		return sel, filter
	}
	return selection(store, st, section), filterNames[max(0, min(st.Filter, len(filterNames)-1))]
}

// searchAction lets Orb search the section for the user, as typing in its
// search field does, so "find last week's ACP approval" works by voice.
func searchAction(store *runtime.Store) runtime.PageAction {
	return runtime.PageAction{
		Tool: domain.PageTool{Name: "search", Risk: domain.PageRead,
			Description: "Search the page's list for the user and show the matches. Free words match any text; narrow with project:<name>, tag:<tag>, is:<needs-you|blocked|running|done|failed|archived|pinned|decision|activity> and kind:<goal|deliverable|brief|watch|idea|decision>. An empty query clears the search.",
			Parameters:  runtime.Schema([]string{"query"}, map[string]any{"query": runtime.Str("The search, as the user would type it.")})},
		Run: func(raw json.RawMessage) (string, error) {
			var a struct{ Query string }
			if err := runtime.Args(raw, &a); err != nil {
				return "", err
			}
			keys := Search(store, a.Query)
			store.SearchSurface(a.Query)
			if strings.TrimSpace(a.Query) == "" {
				return "Search cleared.", nil
			}
			return fmt.Sprintf("%d matches: %s", len(keys), strings.Join(limitKeys(keys, 10), ", ")), nil
		},
	}
}

func limitKeys(keys []string, n int) []string {
	if len(keys) > n {
		return keys[:n]
	}
	return keys
}

func filterIndex(name string) int {
	for i, f := range filterNames {
		if f == name {
			return i
		}
	}
	return -1
}

func limit(items []map[string]any, n int) []map[string]any {
	if len(items) > n {
		return items[:n]
	}
	return items
}

// describe is the open post or goal for Orb: what it says, the choices it
// waits on, the latest comments and, for a goal, its branches.
func describe(store *runtime.Store, t runtime.SurfaceTarget, now time.Time) map[string]any {
	out := map[string]any{"kind": t.Kind, "id": t.ID}
	d, ok := store.Detail(t)
	if ok {
		out["headline"] = d.Headline
		if b := d.Board; b != nil {
			out["revision"], out["criteria"], out["next"], out["lifecycle"] = b.Revision, b.Criteria, b.Next, b.State
			var cards []map[string]any
			for _, card := range b.Cards {
				if !card.Removed {
					cards = append(cards, map[string]any{"id": card.ID, "lane": card.Lane, "title": card.Title, "next": card.Note})
				}
			}
			out["cards"] = limit(cards, 30)
		}
		if why := d.Why(); why != "" {
			out["why"] = why
		}
		if d.PostKind != "" {
			out["postKind"], out["rank"] = d.PostKind, d.Rank
		}
		if d.Delivery != nil {
			out["pinned"], out["muted"] = d.Delivery.Pinned, d.Delivery.Muted
		}
		if asks := asksOf(d); len(asks) > 0 {
			out["asks"] = asks
		}
		var threads []map[string]any
		for _, th := range d.Comments.Threads {
			if len(th.Comments) == 0 {
				continue
			}
			root := th.Comments[0]
			threads = append(threads, map[string]any{"thread": th.ID, "card": th.CardID, "by": string(root.Role), "text": clip(root.Text, 120), "replies": len(th.Comments) - 1})
		}
		if n := len(threads); n > 5 {
			threads = threads[n-5:]
		}
		if len(threads) > 0 {
			out["comments"] = threads
		}
	}
	if t.Kind == surface.Goal {
		if g, ok := store.Goal(domain.GoalID(t.ID)); ok {
			cat := store.Copy()
			pace := goal.PaceOf(g, now)
			out["title"], out["status"] = g.Title, g.Status
			if left := goal.LeftText(cat, pace.Left); left != "" {
				out["left"] = left
			}
			var branches []map[string]any
			for _, r := range g.TaskRows() {
				b := map[string]any{"title": r.Task.Title, "status": r.Task.Status, "depth": r.Depth}
				if r.Task.AgentID != "" {
					b["agent"] = agent.Name(store.State.Agents, r.Task.AgentID)
				}
				if left := goal.LeftText(cat, pace.Branches[r.Task.ID]); left != "" {
					b["left"] = left
				}
				if r.Task.Activity != "" {
					b["doing"] = r.Task.Activity
				}
				if r.Task.Outcome != "" {
					b["outcome"] = clip(r.Task.Outcome, 120)
				}
				branches = append(branches, b)
			}
			out["branches"] = branches
		}
	}
	return out
}

// asksOf lists the document's asks: the question, its options and the
// answer given, if any.
func asksOf(d runtime.SurfaceDetail) []map[string]any {
	var out []map[string]any
	var walk func([]surface.Block)
	walk = func(blocks []surface.Block) {
		for _, b := range blocks {
			if b.Tag == "ask" {
				var options []map[string]string
				for _, o := range b.Children {
					if o.Tag == "option" {
						options = append(options, map[string]string{"value": o.Attrs["value"], "label": strings.TrimSpace(collapse(o.Text))})
					}
				}
				ask := map[string]any{"ask": b.ID, "options": options}
				if q := strings.TrimSpace(collapse(b.Text)); q != "" {
					ask["question"] = q
				}
				if r := b.Attrs["recommend"]; r != "" {
					ask["recommended"] = r
				}
				if a, ok := d.Answers[b.ID]; ok && a.Value != "" {
					ask["answered"] = a.Value
				}
				out = append(out, ask)
				continue
			}
			walk(b.Children)
		}
	}
	walk(d.Document.Blocks)
	return out
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// openAction opens a post or goal by id, as a click on its row does.
func openAction(store *runtime.Store, props Props) runtime.PageAction {
	what := "post"
	if props.Section == Goals {
		what = "goal"
	}
	return runtime.PageAction{
		Tool: domain.PageTool{Name: "open", Risk: domain.PageRead,
			Description: "Open a " + what + " of the list by its id.",
			Parameters:  runtime.Schema([]string{"id"}, map[string]any{"id": runtime.Str("The " + what + "'s id from the list.")})},
		Run: func(raw json.RawMessage) (string, error) {
			var a struct{ ID string }
			if err := runtime.Args(raw, &a); err != nil {
				return "", err
			}
			if props.Section == Goals {
				g, ok := store.Goal(domain.GoalID(a.ID))
				if !ok {
					return "", fmt.Errorf("no goal %q", a.ID)
				}
				props.Navigate(goal.Path(g))
				return "Opened " + g.Title + ".", nil
			}
			d, ok := store.Detail(runtime.PostTarget(a.ID))
			if !ok {
				return "", fmt.Errorf("no post %q", a.ID)
			}
			props.Navigate("/feed/" + a.ID)
			return "Opened " + d.Headline + ".", nil
		},
	}
}

// writeActions act on the open post or goal for the user: answer one of
// its asks, reply, ask for a review, pin or mute.
func writeActions(store *runtime.Store, t runtime.SurfaceTarget) []runtime.PageAction {
	refresh := func(err error) error {
		store.RefreshSurfaces()
		return err
	}
	provider := func() (runtime.SurfaceProvider, error) {
		if store.Surfaces == nil {
			return nil, fmt.Errorf("the feed is not connected")
		}
		return store.Surfaces, nil
	}
	actions := []runtime.PageAction{
		{
			Tool: domain.PageTool{Name: "answer_ask", Risk: domain.PageWrite,
				Description: "Answer one of the open item's asks with one of its options, as the user's tap does. Only when the user said which.",
				Parameters: runtime.Schema([]string{"ask", "option"}, map[string]any{
					"ask": runtime.Str("The ask's id."), "option": runtime.Str("The option's value.")})},
			Work: func(raw json.RawMessage) (string, error) {
				var a struct{ Ask, Option string }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				p, err := provider()
				if err != nil {
					return "", err
				}
				if err := refresh(p.PostAnswer(t.Kind, t.ID, a.Ask, a.Option)); err != nil {
					return "", err
				}
				return "Answered " + a.Option + ".", nil
			},
		},
		{
			Tool: domain.PageTool{Name: "reply", Risk: domain.PageWrite,
				Description: "Post the user's reply to Orb on the open item, new or in a thread. Use the user's words.",
				Parameters: runtime.Schema([]string{"text"}, map[string]any{
					"text": runtime.Str("What the user wants to say."), "thread": runtime.Str("A thread id to answer, if any."), "card": runtime.Str("For a new discussion only, an open board card ID.")})},
			Work: func(raw json.RawMessage) (string, error) {
				var a struct{ Text, Thread, Card string }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				if strings.TrimSpace(a.Text) == "" {
					return "", fmt.Errorf("the reply is empty")
				}
				p, err := provider()
				if err != nil {
					return "", err
				}
				if a.Card != "" {
					if t.Kind != surface.Goal || a.Thread != "" {
						return "", surface.ErrInvalid
					}
					if err := refresh(store.Discuss(t, runtime.Discussion{CardID: a.Card, Text: a.Text})); err != nil {
						return "", err
					}
					return "Replied.", nil
				}
				if err := refresh(p.PostComment(t.Kind, t.ID, strings.TrimSpace(a.Text), a.Thread, "", "")); err != nil {
					return "", err
				}
				return "Replied.", nil
			},
		},
		{
			Tool: domain.PageTool{Name: "ask_review", Risk: domain.PageWrite,
				Description: "Have the open item reviewed against its evidence, when the user asks for a review.",
				Parameters:  runtime.Schema(nil, map[string]any{"text": runtime.Str("What to check, if the user said.")})},
			Work: func(raw json.RawMessage) (string, error) {
				var a struct{ Text string }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				p, err := provider()
				if err != nil {
					return "", err
				}
				if err := refresh(p.AskReview(t.Kind, t.ID, "", strings.TrimSpace(a.Text))); err != nil {
					return "", err
				}
				return "Review asked.", nil
			},
		},
	}
	if t.Kind != surface.Post {
		return actions
	}
	d, _ := store.Detail(t)
	pinned := d.Delivery != nil && d.Delivery.Pinned
	muted := d.Delivery != nil && d.Delivery.Muted
	boolean := map[string]any{"on": map[string]any{"type": "boolean", "description": "true to turn it on, false to turn it off."}}
	return append(actions,
		runtime.PageAction{
			Tool: domain.PageTool{Name: "pin", Risk: domain.PageWrite, Description: "Pin or unpin the open post.",
				Parameters: runtime.Schema([]string{"on"}, boolean)},
			Work: func(raw json.RawMessage) (string, error) {
				var a struct{ On bool }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				p, err := provider()
				if err != nil {
					return "", err
				}
				return "Done.", refresh(p.SetDelivery(t.ID, a.On, muted))
			},
		},
		runtime.PageAction{
			Tool: domain.PageTool{Name: "mute", Risk: domain.PageWrite, Description: "Mute or unmute the open post.",
				Parameters: runtime.Schema([]string{"on"}, boolean)},
			Work: func(raw json.RawMessage) (string, error) {
				var a struct{ On bool }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				p, err := provider()
				if err != nil {
					return "", err
				}
				return "Done.", refresh(p.SetDelivery(t.ID, pinned, a.On))
			},
		},
	)
}
