package runtime

import (
	"context"
	"sync"
	"testing"

	"orb.local/core/task"
)

func idleManager(t *testing.T) *task.Runtime {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	manager, err := task.NewManager(context.Background(), task.Config{
		Worker: func(ctx context.Context, _ *task.Execution) (task.Result, error) {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return task.Result{Text: "done"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	return manager
}

func TestPrepareShutdownHoldsAnIdleDaemon(t *testing.T) {
	manager := idleManager(t)
	engine := &engine{tasks: manager}
	if !engine.prepareShutdown() {
		t.Fatal("idle daemon refused to shut down")
	}
	if _, err := manager.Submit(context.Background(), "too late", task.FromTyped, task.SubmitOptions{Owner: "local"}); err == nil {
		t.Fatal("admitted a task after an idle shutdown")
	}
	if engine.setLive(&voiceRun{}) {
		t.Fatal("opened a voice session after an idle shutdown")
	}
	if !engine.prepareShutdown() {
		t.Fatal("a second idle check reopened admission")
	}
}

func TestPrepareShutdownReopensWhenATaskIsLive(t *testing.T) {
	started := make(chan struct{})
	// Both submissions may start before cleanup. Signal the first one only.
	signalStarted := sync.OnceFunc(func() { close(started) })
	release := make(chan struct{})
	manager, err := task.NewManager(context.Background(), task.Config{
		Worker: func(ctx context.Context, _ *task.Execution) (task.Result, error) {
			signalStarted()
			select {
			case <-release:
			case <-ctx.Done():
			}
			return task.Result{Text: "done"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	if _, err := manager.Submit(context.Background(), "still working", task.FromVoice, task.SubmitOptions{Owner: "local"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-t.Context().Done():
		t.Fatal("worker did not start")
	}
	engine := &engine{tasks: manager}
	if engine.prepareShutdown() {
		t.Fatal("shut down while a task was running")
	}
	if _, err := manager.Submit(context.Background(), "after refusal", task.FromTyped, task.SubmitOptions{Owner: "other"}); err != nil {
		t.Fatal(err)
	}
	close(release)
}

func TestPrepareShutdownRefusesALiveVoiceSession(t *testing.T) {
	manager := idleManager(t)
	engine := &engine{tasks: manager, live: &voiceRun{}}
	if engine.prepareShutdown() {
		t.Fatal("shut down during a voice session")
	}
	if engine.held || engine.shutting {
		t.Fatal("admission stayed closed after a busy refusal")
	}
	if _, err := manager.Submit(context.Background(), "voice is live", task.FromTyped, task.SubmitOptions{Owner: "local"}); err != nil {
		t.Fatal(err)
	}
}
