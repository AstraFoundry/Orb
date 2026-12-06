package task

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNotificationLease(t *testing.T) {
	clock := newClock()
	store := &memStore{}
	manager := testManager(t, Config{
		Store: store, Now: clock.Now, ClaimTTL: time.Minute,
		Worker: func(_ context.Context, execution *Execution) (Result, error) {
			if execution.Task.Objective == "failed" {
				return Result{}, errors.New("the agent stopped")
			}
			return Result{Text: "ready"}, nil
		},
	})
	older, err := manager.Submit(context.Background(), "older", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "old"})
	if err != nil {
		t.Fatal(err)
	}
	current, err := manager.Submit(context.Background(), "current", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "new"})
	if err != nil {
		t.Fatal(err)
	}
	failed, err := manager.Submit(context.Background(), "failed", FromMonitor, SubmitOptions{Owner: "owner", ConversationID: "new"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		for _, id := range []ID{older.ID, current.ID, failed.ID} {
			task, _ := manager.Get(id)
			if !task.State.Terminal() {
				return false
			}
		}
		return true
	})

	if got := manager.ClaimNotifications(ClaimOptions{Owner: "owner", ConversationID: "new"}); len(got) != 0 {
		t.Fatal("claim without a claimant returned work")
	}
	claimed := manager.ClaimNotifications(ClaimOptions{Owner: "owner", ConversationID: "new", Claimant: "host-a"})
	if len(claimed) != 2 {
		t.Fatalf("claimed %d, want the current conversation only", len(claimed))
	}
	if again := manager.ClaimNotifications(ClaimOptions{Owner: "owner", ConversationID: "new", Claimant: "host-b"}); len(again) != 0 {
		t.Fatal("a second host claimed a live lease")
	}
	if !manager.RenewNotification(current.ID, claimed[0].Token) {
		t.Fatal("renew rejected the current lease")
	}
	if err := manager.AcknowledgeNotification(current.ID, "wrong"); err == nil {
		t.Fatal("stale token confirmed playback")
	}
	token := claimed[0].Token
	if claimed[0].Task.ID != current.ID {
		token = claimed[1].Token
	}
	var currentToken, failedToken string
	for _, item := range claimed {
		if item.Task.ID == current.ID {
			currentToken = item.Token
		} else {
			failedToken = item.Token
		}
	}
	if err := manager.MarkNotified(current.ID, currentToken); err != nil {
		t.Fatal(err)
	}
	heard, _ := manager.Get(current.ID)
	if !heard.Notified || heard.Heard {
		t.Fatalf("presentation was stored as heard: %+v", heard)
	}
	if err := manager.AcknowledgeNotification(current.ID, currentToken); err != nil {
		t.Fatal(err)
	}
	heard, _ = manager.Get(current.ID)
	if !heard.Heard {
		t.Fatal("playback receipt was not stored")
	}
	stored, ok := store.snapshot(current.ID)
	if !ok || !stored.Heard {
		t.Fatal("playback receipt was not checkpointed")
	}
	manager.ReleaseNotification(failed.ID, failedToken)
	clock.Advance(time.Minute)
	olderClaims := manager.ClaimNotifications(ClaimOptions{
		Owner: "owner", ConversationID: "new", Claimant: "host-b", IncludeOlder: true,
	})
	var sawOlder, sawFailed bool
	for _, item := range olderClaims {
		if item.Task.ID == older.ID {
			sawOlder = true
		}
		if item.Task.ID == failed.ID {
			sawFailed = true
		}
		if item.Task.ID == current.ID {
			t.Fatal("heard result was claimed again")
		}
	}
	if !sawOlder || !sawFailed {
		t.Fatalf("recovered claims = %+v", olderClaims)
	}
	_ = token
}
