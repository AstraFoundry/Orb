package runtime

import (
	"context"
	"sync"
	"testing"
	"time"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

func TestJoinedCommentReceivesTheResult(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := surface.Target{Kind: contract.Post, ID: "post-pay"}
	post := `<post goal="goal-pay" topic="pay"><headline>Retry</headline><why>The flake is in the retry.</why></post>`
	if _, err := store.CreateDocument(target, []byte(post)); err != nil {
		t.Fatal(err)
	}
	human, err := store.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: "Please check."}, contract.AddCommentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var once sync.Once
	started := make(chan struct{})
	manager, err := task.NewManager(t.Context(), task.Config{
		Worker: func(ctx context.Context, _ *task.Execution) (task.Result, error) {
			once.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return task.Result{}, ctx.Err()
			}
			return task.Result{Text: "Shipped the fix."}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	handler := surfaceReplyHandler(manager, store, nil, nil)
	ctx := surface.WithReply(t.Context(), surface.ReplyInfo{CommentID: human.ID, Delegate: true})
	if err := handler(ctx, target, "Please check.", ""); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := handler(ctx, target, "Please check.", ""); err != nil {
		t.Fatal(err)
	}
	if len(manager.List()) != 1 {
		t.Fatalf("tasks = %d, want the joined receipt", len(manager.List()))
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		detail, err := store.Detail(target)
		if err != nil {
			t.Fatal(err)
		}
		for _, thread := range detail.Comments.Threads {
			for _, comment := range thread.Comments {
				if comment.ParentID == human.ID && comment.Role == domain.CommentExecutor && comment.Text == "Shipped the fix." {
					return
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("joined comment did not receive the result")
}
