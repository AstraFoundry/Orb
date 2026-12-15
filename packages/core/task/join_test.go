package task

import (
	"context"
	"sync"
	"testing"

	"orb.local/core/gateway"
)

func TestJoinIdenticalInFlightRequests(t *testing.T) {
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

	type got struct {
		task Task
		err  error
	}
	out := make(chan got, 2)
	var wg sync.WaitGroup
	conversations := []string{"alpha", "beta"}
	wg.Add(len(conversations))
	for _, conversation := range conversations {
		go func() {
			defer wg.Done()
			task, err := manager.Submit(context.Background(), "  Add   RETRIES ", FromVoice, SubmitOptions{Owner: "owner", ConversationID: conversation})
			out <- got{task, err}
		}()
	}
	wg.Wait()
	close(out)
	var first, second Task
	var joined int
	for item := range out {
		if item.err != nil {
			t.Fatal(item.err)
		}
		if item.task.Joined {
			joined++
			second = item.task
		} else {
			first = item.task
		}
	}
	if joined != 1 || first.ID == "" || second.ID != first.ID {
		t.Fatalf("join = %+v / %+v (%d joined)", first, second, joined)
	}
	if stored, ok := manager.Get(first.ID); !ok || stored.Joined || len(manager.List()) != 1 {
		t.Fatalf("stored %+v list %d", stored, len(manager.List()))
	}
	audiences, _ := manager.Get(first.ID)
	if len(audiences.Audiences) != 2 {
		t.Fatalf("audiences = %v", audiences.Audiences)
	}

	again, err := manager.Submit(context.Background(), "add retries", FromTyped, SubmitOptions{Owner: "owner", ConversationID: "gamma"})
	if err != nil || !again.Joined || again.ID != first.ID {
		t.Fatalf("case fold join = %+v %v", again, err)
	}
	other, err := manager.Submit(context.Background(), "add logging", FromTyped, SubmitOptions{Owner: "owner"})
	if err != nil || other.Joined || other.ID == first.ID {
		t.Fatalf("different text = %+v %v", other, err)
	}
	elsewhere, err := manager.Submit(context.Background(), "add retries", FromVoice, SubmitOptions{Owner: "other"})
	if err != nil || elsewhere.Joined || elsewhere.ID == first.ID {
		t.Fatalf("different owner = %+v %v", elsewhere, err)
	}

	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	pinnedManager := testManager(t, Config{
		Gateway: registry,
		Worker: func(ctx context.Context, _ *Execution) (Result, error) {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return Result{Text: "done"}, nil
		},
	})
	open, err := pinnedManager.Submit(context.Background(), "add retries", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := pinnedManager.Submit(context.Background(), "add retries", FromVoice, SubmitOptions{Owner: "owner", Agent: "codex"})
	if err != nil || pinned.Joined || pinned.ID == open.ID {
		t.Fatalf("pinned = %+v %v", pinned, err)
	}
	held := make(chan struct{})
	heldPort := &fakePort{desc: gateway.Descriptor{ID: "codex"}, submit: func(ctx context.Context, _ gateway.Work) (gateway.Outcome, error) {
		select {
		case <-held:
		case <-ctx.Done():
		}
		return gateway.Outcome{SessionID: "sess", StopReason: "end_turn", Text: "ok"}, nil
	}}
	heldRegistry, err := gateway.NewRegistry(heldPort)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = heldRegistry.Close() })
	heldManager := testManager(t, Config{Gateway: heldRegistry, Worker: func(context.Context, *Execution) (Result, error) {
		return Result{Text: "done"}, nil
	}})
	heldPinned, err := heldManager.Submit(context.Background(), "add retries", FromVoice, SubmitOptions{Owner: "owner", Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := heldManager.Submit(context.Background(), "add retries", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil || plain.Joined || plain.ID == heldPinned.ID {
		t.Fatalf("unpinned joined a pinned task: %+v %v", plain, err)
	}
	close(held)

	close(release)
	waitUntil(t, func() bool {
		task, _ := manager.Get(first.ID)
		return task.State == Completed
	})
	fresh, err := manager.Submit(context.Background(), "add retries", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil || fresh.Joined || fresh.ID == first.ID {
		t.Fatalf("terminal task was joined: %+v %v", fresh, err)
	}
}

func TestJoinRespectsRequiredWorker(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	manager := testManager(t, Config{Worker: func(ctx context.Context, _ *Execution) (Result, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return Result{Text: "Done"}, nil
	}})
	var named ID
	for _, worker := range []string{"", "any", "one", "two", "ONE"} {
		got, err := manager.Submit(t.Context(), "Review this", FromTyped, SubmitOptions{Owner: "local", RequiredWorker: worker})
		if err != nil {
			t.Fatal(err)
		}
		if worker == "one" {
			named = got.ID
		}
		if got.Joined != (worker == "ONE") || got.Joined && got.ID != named {
			t.Fatalf("worker %q joined wrong task", worker)
		}
	}
}
