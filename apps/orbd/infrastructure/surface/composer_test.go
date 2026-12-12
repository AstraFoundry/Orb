package surface

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/llm"
	contract "orb.local/core/surface"
	"orb.local/core/task"
)

func TestPostComposerTopicDeduplication(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	store := testStore(t, data, StoreOptions{})
	var indexed atomic.Int64
	var lastSnapshot uint64
	composer := &PostComposer{Store: store, OnIndexed: func(_ context.Context, detail Detail) error {
		if detail.TopicKey != "checks" {
			t.Errorf("incomplete indexed record: %+v", detail)
		}
		if detail.Comments.Snapshot < lastSnapshot {
			t.Errorf("out-of-order indexing: %d after %d", detail.Comments.Snapshot, lastSnapshot)
		}
		lastSnapshot = detail.Comments.Snapshot
		indexed.Add(1)
		return nil
	}}
	created, err := composer.Compose(ctx, ComposeEvent{
		ID: "task-1", TopicKey: "checks", GoalID: "goal-a", Headline: "Test results", Text: "Checks passed.",
	})
	if err != nil {
		t.Fatal(err)
	}
	headline, _ := created.Document.Block(created.Document.Outline()[0].ID)
	_, err = store.PatchDocument(created.Target, []contract.BlockPatch{
		{ID: headline.ID, Revision: headline.Revision(), XML: "<headline>Human title</headline>"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for _, id := range []string{"watch-1", "watch-1", "watch-2"} {
		workers.Go(func() {
			result, err := composer.Compose(ctx, ComposeEvent{
				ID: id, TopicKey: "checks", GoalID: "goal-a", Kind: domain.PostWatch,
				Rank: domain.FeedBlocking, Role: domain.CommentWatcher, Text: "CI changed.",
			})
			if err != nil || result.Target != created.Target {
				t.Errorf("compose follow-up: %+v %v", result, err)
			}
		})
	}
	workers.Wait()
	reopened := testStore(t, data, StoreOptions{})
	posts, err := reopened.List(contract.Post)
	if err != nil || len(posts) != 1 || posts[0].Headline != "Human title" || posts[0].Rank != domain.FeedBlocking {
		t.Fatalf("persisted posts: %+v %v", posts, err)
	}
	detail, err := reopened.Detail(created.Target)
	// The creating event is the body; only the two distinct follow-ups comment.
	if err != nil || len(detail.Comments.Threads) != 2 || detail.Comments.Snapshot != 2 ||
		detail.Comments.Threads[0].Comments[0].Role != domain.CommentWatcher ||
		detail.Comments.Threads[1].Comments[0].Role != domain.CommentWatcher {
		t.Fatalf("persisted deduplicated comments: %+v %v", detail, err)
	}
	if indexed.Load() != 4 {
		t.Fatalf("index upserts = %d", indexed.Load())
	}
}

func TestNewPostDoesNotRepeatBodyAsComment(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	store := testStore(t, data, StoreOptions{})
	composer := &PostComposer{Store: store}
	first := ComposeEvent{ID: "task:1", TopicKey: "task:1", Headline: "Fix shipped", Text: "Shipped the **upload** fix."}
	created, err := composer.Compose(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, block := range created.Document.Blocks {
		if block.Tag == "p" {
			body = block.PlainText()
		}
	}
	if body != first.Text {
		t.Fatalf("body = %q, want the event text", body)
	}
	if n := len(created.Comments.Threads); n != 0 {
		t.Fatalf("new post has %d comments repeating its body: %+v", n, created.Comments.Threads)
	}
	if _, err := composer.Compose(ctx, first); err != nil {
		t.Fatal(err)
	}
	reopened := testStore(t, data, StoreOptions{})
	retried, err := (&PostComposer{Store: reopened}).Compose(ctx, first)
	if err != nil || len(retried.Comments.Threads) != 0 {
		t.Fatalf("a retried creating event became a comment: %+v %v", retried.Comments.Threads, err)
	}
	again := ComposeEvent{ID: "task:1:rerun", TopicKey: "task:1", Text: first.Text}
	followed, err := (&PostComposer{Store: reopened}).Compose(ctx, again)
	if err != nil || len(followed.Comments.Threads) != 1 || followed.Comments.Threads[0].Comments[0].Text != first.Text {
		t.Fatalf("a later event with the same words did not append: %+v %v", followed.Comments.Threads, err)
	}
	if retried, err := (&PostComposer{Store: reopened}).Compose(ctx, again); err != nil || len(retried.Comments.Threads) != 1 {
		t.Fatalf("a retried follow-up appended twice: %+v %v", retried.Comments.Threads, err)
	}
}

func TestModelBodyKeepsEventEvidence(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{EvidenceExists: func(ref domain.EvidenceRef) bool { return ref.SessionID == "s-1" }})
	composer := &PostComposer{Store: store, Model: modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
		results := make(chan llm.Delta, 1)
		results <- llm.Delta{Text: "<post><headline>Fix shipped</headline><p>The upload retries now.</p></post>", Done: true}
		close(results)
		return results, nil
	})}
	ref := domain.EvidenceRef{GoalID: "goal-a", SessionID: "s-1", EntryStart: 2, EntryEnd: 5}
	detail, err := composer.Compose(context.Background(), ComposeEvent{
		ID: "task:9", TopicKey: "task:9", GoalID: "goal-a", Text: "Shipped the fix.", EvidenceRefs: []domain.EvidenceRef{ref},
	})
	if err != nil {
		t.Fatal(err)
	}
	refs := detail.Document.EvidenceRefs()
	if len(detail.Comments.Threads) != 0 || len(refs) != 1 || refs[0].SessionID != "s-1" || refs[0].EntryEnd != 5 {
		t.Fatalf("body evidence = %+v, comments = %+v", refs, detail.Comments.Threads)
	}
}

type modelFunc func(context.Context, llm.Request) (<-chan llm.Delta, error)

func (f modelFunc) Stream(ctx context.Context, request llm.Request) (<-chan llm.Delta, error) {
	return f(ctx, request)
}

func TestPostComposerRepairsOrFallsBack(t *testing.T) {
	for _, repaired := range []bool{true, false} {
		name := "fallback"
		if repaired {
			name = "repaired"
		}
		t.Run(name, func(t *testing.T) {
			calls := 0
			store := testStore(t, t.TempDir(), StoreOptions{})
			composer := &PostComposer{Store: store, Model: modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
				calls++
				output := `<post><headline>Unsupported evidence</headline><evidence session="fake" seq="1"/></post>`
				if calls == 2 {
					feedback := request.Messages[len(request.Messages)-1].Content
					if !strings.Contains(feedback, "Evidence does not exist") {
						t.Errorf("missing repair feedback: %s", feedback)
					}
					if repaired {
						output = "<post><headline>Repaired delivery</headline></post>"
					}
				}
				results := make(chan llm.Delta, 1)
				results <- llm.Delta{Text: output, Done: true}
				close(results)
				return results, nil
			})}
			detail, err := composer.Compose(context.Background(), ComposeEvent{
				ID: "1", TopicKey: "checks", Headline: "Deterministic delivery", Text: "Observed measurements.",
			})
			want := "Deterministic delivery"
			if repaired {
				want = "Repaired delivery"
			}
			if err != nil || detail.Headline != want || calls != 2 {
				t.Fatalf("compose = %+v, %v; model calls %d", detail, err, calls)
			}
		})
	}
}

type taskSource func(func(task.Event)) func()

func TestDecisionAskOnEmptyBody(t *testing.T) {
	event, ok := proactiveNotice(domain.FeedItem{
		ID: "feed-1", Kind: domain.FeedNeedsYou, Title: "Allow the write", TriggerID: "t-1",
		Actions: []domain.FeedAction{
			{ID: "deny", Label: "Deny"},
			{ID: "allow", Label: "Allow", Kind: domain.FeedApprove, Primary: true},
		},
	})
	if !ok || event.TopicKey != "feed:feed-1" || event.Text != "Allow the write" || event.Rank != domain.FeedBlocking {
		t.Fatalf("notice = %+v ok=%v", event, ok)
	}
	if event.Ask == nil || event.Ask.ID != DecisionAskID || event.Ask.Recommend != "allow" || len(event.Ask.Options) != 2 ||
		event.Ask.Options[0].Value != "deny" || event.Ask.Options[1].Label != "Allow" {
		t.Fatalf("ask = %+v", event.Ask)
	}
	store := testStore(t, t.TempDir(), StoreOptions{})
	detail, err := (&PostComposer{Store: store}).Compose(context.Background(), event)
	if err != nil {
		t.Fatal(err)
	}
	ask, found := detail.Document.Block(DecisionAskID)
	if !found || ask.Attrs["recommend"] != "allow" || len(ask.Children) != 2 ||
		ask.Children[0].Attrs["value"] != "deny" || ask.Children[0].PlainText() != "Deny" ||
		ask.Children[1].Attrs["value"] != "allow" {
		t.Fatalf("document ask = %+v found=%v", ask, found)
	}
}

func TestModelAskIsReplaced(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	composer := &PostComposer{Store: store, Model: modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
		output := `<post><headline>Model wrote this</headline><p>A longer note.</p><ask id="other" recommend="no"><option value="no">No</option></ask></post>`
		results := make(chan llm.Delta, 1)
		results <- llm.Delta{Text: output, Done: true}
		close(results)
		return results, nil
	})}
	detail, err := composer.Compose(context.Background(), ComposeEvent{
		ID: "1", TopicKey: "feed:feed-9", Headline: "Arm the check", Text: "Look at CI.",
		Kind: domain.PostIdea, Rank: domain.FeedQuiet,
		Ask: &ComposeAsk{ID: DecisionAskID, Recommend: "arm", Options: []AskOption{
			{Value: "arm", Label: "Arm"}, {Value: "skip", Label: "Not now"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if detail.Headline != "Model wrote this" {
		t.Fatalf("headline = %q", detail.Headline)
	}
	if _, found := detail.Document.Block("other"); found {
		t.Fatal("model ask was kept")
	}
	ask, found := detail.Document.Block(DecisionAskID)
	if !found || ask.Attrs["recommend"] != "arm" || len(ask.Children) != 2 || ask.Children[1].Attrs["value"] != "skip" {
		t.Fatalf("ask = %+v", ask)
	}
}

func TestSuggestionNoticeCarriesAsk(t *testing.T) {
	event, ok := proactiveNotice(domain.FeedItem{
		ID: "feed-2", Kind: domain.FeedSuggestion, Title: "Check CI", Body: "Each morning.",
		Actions: []domain.FeedAction{{ID: "arm", Label: "Arm", Kind: domain.FeedAccept, Primary: true}},
	})
	if !ok || event.Kind != domain.PostIdea || event.Ask == nil || event.Ask.Recommend != "arm" {
		t.Fatalf("notice = %+v ok=%v", event, ok)
	}
}

func (s taskSource) Subscribe(callback func(task.Event)) func() { return s(callback) }

func TestPostComposerSubscribesToSources(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store := testStore(t, t.TempDir(), StoreOptions{})
	var indexed []Detail
	var stopped int
	composer := &PostComposer{
		Store:          store,
		RouteTask:      func(_ task.Event, event *ComposeEvent) { event.TopicKey = "checks" },
		RouteProactive: func(_ domain.FeedItem, event *ComposeEvent) { event.TopicKey = "checks" },
		OnIndexed: func(_ context.Context, detail Detail) error {
			indexed = append(indexed, detail)
			if len(indexed) == 2 {
				cancel()
			}
			return nil
		},
	}
	tasks := taskSource(func(observe func(task.Event)) func() {
		observe(task.Event{Kind: "result", Task: task.Task{ID: "task-1", State: task.Completed, Result: "Checks passed."}})
		return func() { stopped++ }
	})
	proactive := func(observe func(domain.FeedItem)) func() {
		observe(domain.FeedItem{ID: "feed-1", Kind: domain.FeedWatch, Body: "CI changed."})
		return func() { stopped++ }
	}
	if err := composer.Run(ctx, tasks, proactive); err != nil || len(indexed) != 2 ||
		indexed[0].Target != indexed[1].Target || indexed[0].Comments.Snapshot != 0 || indexed[1].Comments.Snapshot != 1 || stopped != 2 {
		t.Fatalf("subscription results: %+v, stopped=%d, error=%v", indexed, stopped, err)
	}
}

func TestNoteVisualsPreserveOriginal(t *testing.T) {
	for _, draft := range []string{`<table id="note-view"><tr><td>A</td><td>5</td></tr></table>`, "NONE", `<steps id="note-view"><step title="bad"><ask id="unexpected"/></step></steps>`} {
		store := testStore(t, t.TempDir(), StoreOptions{})
		calls := 0
		c := &PostComposer{Store: store, Visuals: make(chan Target, 1), Model: modelFunc(func(ctx context.Context, r llm.Request) (<-chan llm.Delta, error) {
			calls++
			results := make(chan llm.Delta, 1)
			results <- llm.Delta{Text: draft, Done: true}
			close(results)
			return results, nil
		})}
		event := ComposeEvent{ID: "note", TopicKey: "note", Headline: "Compare", Text: "A costs 5. B costs 10."}
		d, err := c.Compose(t.Context(), event)
		if err != nil || calls != 0 {
			t.Fatalf("blocking composition: %v", err)
		}
		if _, err = c.Compose(t.Context(), event); err != nil {
			t.Fatal(err)
		}
		close(c.Visuals)
		c.RunVisuals(t.Context())
		after, err := store.Detail(d.Target)
		if err != nil || calls != 1 || after.Document.Blocks[1].Text != event.Text {
			t.Fatalf("note changed: %v", err)
		}
		_, ok := after.Document.Block("note-view")
		if ok != strings.HasPrefix(draft, "<table") {
			t.Fatalf("unexpected result for %s", draft)
		}
	}
}
