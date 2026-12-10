package task

import (
	"context"
	"testing"
)

func TestHoldAdmissionBlocksNewWorkAndSeesLiveTasks(t *testing.T) {
	release := make(chan struct{})
	manager := testManager(t, Config{
		Worker: func(ctx context.Context, _ *Execution) (Result, error) {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return Result{Text: "done"}, nil
		},
	})
	if live := manager.HoldAdmission(); live {
		t.Fatal("empty runtime reported live work")
	}
	if _, err := manager.Submit(context.Background(), "during shutdown", FromTyped, SubmitOptions{Owner: "local"}); err == nil {
		t.Fatal("admitted a task while admission was held")
	}
	manager.ReleaseAdmission()
	if _, err := manager.Submit(context.Background(), "after release", FromTyped, SubmitOptions{Owner: "local"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, ok := manager.Get(manager.List()[0].ID)
		return ok && task.State == Running
	})
	if live := manager.HoldAdmission(); !live {
		t.Fatal("running task was invisible")
	}
	if _, err := manager.Submit(context.Background(), "still live", FromTyped, SubmitOptions{Owner: "other"}); err == nil {
		t.Fatal("admitted a task while a live task held admission")
	}
	manager.ReleaseAdmission()
	close(release)
	waitUntil(t, func() bool {
		for _, task := range manager.List() {
			if !task.State.Terminal() {
				return false
			}
		}
		return len(manager.List()) == 1
	})
	if live := manager.HoldAdmission(); live {
		t.Fatal("finished task still counted as live")
	}
}
