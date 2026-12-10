package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

// openedGoals stands in for the goal book: the goal the task opened.
type openedGoals struct{ tasks *task.Runtime }

func (o openedGoals) ListActive(context.Context, string) ([]domain.Goal, error) {
	list := o.tasks.List()
	if len(list) == 0 {
		return nil, nil
	}
	return []domain.Goal{
		{ID: "gHOME", Title: "Home goal", Requests: []domain.GoalRequest{{TaskID: string(list[0].ID)}}},
		{ID: "gNEW", Title: "Study [ACP] outage", Requests: []domain.GoalRequest{{TaskID: string(list[0].ID)}}},
	}, nil
}

func TestCommentIsAnsweredInItsThreadWithGoalLinks(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := surface.Target{Kind: contract.Post, ID: "post-acp"}
	post := `<post topic="acp"><headline>ACP</headline><why>Offline.</why></post>`
	if _, err := store.CreateDocument(target, []byte(post)); err != nil {
		t.Fatal(err)
	}
	human, err := store.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: "Open a goal like this one."}, contract.AddCommentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var seen task.Task
	manager, err := task.NewManager(t.Context(), task.Config{
		Worker: func(_ context.Context, ex *task.Execution) (task.Result, error) {
			seen = ex.Task
			return task.Result{Text: "Created it."}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	handler := surfaceReplyHandler(manager, store, openedGoals{manager})
	ctx := surface.WithReply(t.Context(), surface.ReplyInfo{CommentID: human.ID})
	if err := handler(ctx, target, "Open a goal like this one.", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		detail, err := store.Detail(target)
		if err != nil {
			t.Fatal(err)
		}
		for _, thread := range detail.Comments.Threads {
			for _, c := range thread.Comments {
				if c.ParentID != human.ID || c.Role != domain.CommentExecutor {
					continue
				}
				want := "Created it.\n\n[Home goal](orb://goal/gHOME) [Study (ACP) outage](orb://goal/gNEW)"
				if c.Text != want {
					t.Fatalf("reply = %q, want %q", c.Text, want)
				}
				if seen.Request != "Open a goal like this one." || seen.ConversationID != "post:post-acp" {
					t.Fatalf("task request = %q in %q", seen.Request, seen.ConversationID)
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the comment was not answered in its thread")
}

func TestReplyKeepsGoalLinksTheAgentWrote(t *testing.T) {
	links := []string{"[New](orb://goal/gNEW)"}
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := surface.Target{Kind: contract.Post, ID: "post-x"}
	if _, err := store.CreateDocument(target, []byte(`<post topic="x"><headline>X</headline><why>Y.</why></post>`)); err != nil {
		t.Fatal(err)
	}
	receipt := task.Task{ID: "t1", State: task.Completed, Result: "Created [the study](orb://goal/gNEW)."}
	postReply(store, target, surface.ReplyInfo{}, receipt, links)
	detail, err := store.Detail(target)
	if err != nil {
		t.Fatal(err)
	}
	got := detail.Comments.Threads[0].Comments[0].Text
	if strings.Count(got, "orb://goal/gNEW") != 1 {
		t.Fatalf("reply = %q, want the link once", got)
	}
}

func TestBlankCommentIsRefused(t *testing.T) {
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := surface.Target{Kind: contract.Post, ID: "post-y"}
	if _, err := store.CreateDocument(target, []byte(`<post topic="y"><headline>Y</headline><why>Z.</why></post>`)); err != nil {
		t.Fatal(err)
	}
	_, err = store.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: "  \n "}, contract.AddCommentOptions{})
	if !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}
