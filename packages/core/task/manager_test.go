package task

import (
	"context"
	"errors"
	"sync"
	"testing"

	"orb.local/core/gateway"
)

func TestAdmissionIsBoundedPerOwner(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var running []string
	manager := testManager(t, Config{
		MaxActive: 2, MaxPerOwner: 1,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			mu.Lock()
			running = append(running, execution.Task.Owner)
			mu.Unlock()
			select {
			case <-release:
			case <-ctx.Done():
			}
			return Result{Text: execution.Task.Objective}, nil
		},
	})
	owners := []string{"a", "a", "b"}
	objectives := []string{"work-a", "work-a-again", "work-b"}
	for i, owner := range owners {
		if _, err := manager.Submit(context.Background(), objectives[i], FromVoice, SubmitOptions{Owner: owner}); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(running) == 2
	})
	mu.Lock()
	if running[0] == running[1] {
		t.Fatalf("one owner occupied both slots: %v", running)
	}
	mu.Unlock()
	queued := 0
	for _, task := range manager.List() {
		if task.State == Queued {
			queued++
		}
	}
	if queued != 1 {
		t.Fatalf("queued = %d", queued)
	}
	close(release)
	waitUntil(t, func() bool {
		for _, task := range manager.List() {
			if !task.State.Terminal() {
				return false
			}
		}
		return true
	})
}

func TestDelegationYieldsAdmission(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex", Name: "Codex", Capabilities: gateway.Capabilities{WorkUpdates: true}}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	secondStarted := make(chan struct{})
	manager := testManager(t, Config{
		Gateway: registry, MaxActive: 1, MaxPerOwner: 1,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			if execution.Task.Objective == "second" {
				close(secondStarted)
				return Result{Text: "second"}, nil
			}
			port.publish(gateway.Event{TaskID: string(execution.Task.ID), Agent: "codex", SessionID: "sess", Kind: gateway.EvSession})
			port.publish(gateway.Event{TaskID: string(execution.Task.ID), Agent: "codex", SessionID: "sess", Kind: gateway.EvDelegated})
			select {
			case <-secondStarted:
			case <-ctx.Done():
				return Result{}, ctx.Err()
			}
			execution.Finalize()
			return Result{Text: "first"}, nil
		},
	})
	first, err := manager.Submit(context.Background(), "first", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Submit(context.Background(), "second", FromTyped, SubmitOptions{Owner: "owner"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, ok := manager.Get(first.ID)
		return ok && task.State == Completed && task.Result == "first"
	})
	got, _ := manager.Get(first.ID)
	if len(got.Agents) != 1 || got.Agents[0] != "codex" || got.Sessions[0] != "sess" {
		t.Fatalf("targets = %+v", got)
	}
}

func TestPlanAndThoughtActivity(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	saw := make(chan struct{})
	manager := testManager(t, Config{
		Gateway: registry,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			id := string(execution.Task.ID)
			base := gateway.Event{TaskID: id, Agent: "codex", SessionID: "sess"}
			base.Kind = gateway.EvSession
			port.publish(base)
			base.Kind = gateway.EvTool
			base.ToolTitle = "Editing main.go"
			port.publish(base)
			<-saw
			base.Kind = gateway.EvThought
			base.ToolTitle = ""
			port.publish(base)
			base.Kind = gateway.EvPlan
			base.Plan = []gateway.PlanStep{{Text: "done step", Status: "completed"}, {Text: "Write the test", Status: "in_progress"}}
			port.publish(base)
			return Result{Text: "ok"}, nil
		},
	})
	submitted, err := manager.Submit(context.Background(), "edit", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(submitted.ID)
		return task.Activity == "Editing main.go"
	})
	close(saw)
	waitUntil(t, func() bool {
		task, _ := manager.Get(submitted.ID)
		return task.State == Completed && task.Activity == "Write the test"
	})
}

func TestCancelQueuedAndRunning(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex", Capabilities: gateway.Capabilities{WorkUpdates: true}}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	entered := make(chan struct{})
	manager := testManager(t, Config{
		Gateway: registry, MaxActive: 1,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			if execution.Options.Agent != "" {
				_, err := execution.Dispatch(ctx, execution.Options.Agent, gateway.Work{Instruction: execution.Task.Objective})
				return Result{}, err
			}
			close(entered)
			<-ctx.Done()
			return Result{}, ctx.Err()
		},
	})
	port.submit = func(ctx context.Context, work gateway.Work) (gateway.Outcome, error) {
		port.publish(gateway.Event{TaskID: work.TaskID, Agent: "codex", SessionID: "sess", Kind: gateway.EvSession})
		<-ctx.Done()
		return gateway.Outcome{StopReason: "cancelled"}, ctx.Err()
	}
	running, err := manager.Submit(context.Background(), "hold", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	queued, err := manager.Submit(context.Background(), "later", FromClient, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := manager.Submit(context.Background(), "pin", FromVoice, SubmitOptions{Owner: "other", Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Cancel(context.Background(), queued.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := manager.Get(queued.ID)
	if got.State != Cancelled {
		t.Fatalf("queued cancel = %s", got.State)
	}
	if err := manager.Cancel(context.Background(), running.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(pinned.ID)
		return task.State == Running
	})
	if err := manager.Cancel(context.Background(), pinned.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(pinned.ID)
		port.mu.Lock()
		cancels := port.cancels
		port.mu.Unlock()
		return task.State == Cancelled && cancels == 1
	})
}

func TestPinnedDispatchAcceptsOnlyFinalResults(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	port.submit = func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{SessionID: "sess", StopReason: "refusal", Text: "no"}, nil
	}
	manager := testManager(t, Config{Gateway: registry})
	refused, err := manager.Submit(context.Background(), "no", FromVoice, SubmitOptions{Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(refused.ID)
		return task.State == Failed && task.Error == "The agent could not complete this task."
	})

	port.submit = func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{SessionID: "sess", StopReason: "end_turn", Text: "pong", Artifacts: []string{"https://example.com/a", "/tmp/out.txt"}}, nil
	}
	done, err := manager.Submit(context.Background(), "yes", FromVoice, SubmitOptions{Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(done.ID)
		return task.State == Completed
	})
	got, _ := manager.Get(done.ID)
	if got.Result != "pong" || len(got.Artifacts) != 2 || got.Artifacts[0].Kind != "link" || got.Artifacts[1].Kind != "file" {
		t.Fatalf("result = %+v", got)
	}
	if _, err := manager.Submit(context.Background(), "missing", FromVoice, SubmitOptions{Agent: "absent"}); err == nil {
		t.Fatal("missing agent was accepted")
	}
	if _, err := manager.Submit(context.Background(), "  ", FromVoice, SubmitOptions{}); err == nil {
		t.Fatal("empty objective was accepted")
	}
}

func TestUpdateSteersOrAnswers(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex", Capabilities: gateway.Capabilities{WorkUpdates: true}}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	ready := make(chan struct{})
	manager := testManager(t, Config{
		Gateway: registry,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			port.publish(gateway.Event{TaskID: string(execution.Task.ID), Agent: "codex", SessionID: "sess", Kind: gateway.EvSession})
			port.publish(gateway.Event{
				TaskID: string(execution.Task.ID), Agent: "codex", SessionID: "sess", Kind: gateway.EvInput,
				RequestID: "ask", Text: "Which file?",
			})
			close(ready)
			<-ctx.Done()
			return Result{}, ctx.Err()
		},
	})
	submitted, err := manager.Submit(context.Background(), "edit", FromTyped, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	waitUntil(t, func() bool {
		task, _ := manager.Get(submitted.ID)
		return task.Input != nil
	})
	if err := manager.Update(context.Background(), submitted.ID, "main.go"); err != nil {
		t.Fatal(err)
	}
	if len(port.inputs) != 1 || port.inputs[0] != "main.go" {
		t.Fatalf("inputs = %v", port.inputs)
	}
	if err := manager.Update(context.Background(), ID("missing"), "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing update = %v", err)
	}
}

func TestShutdownKeepsFinishedWorkAndLeavesTheRest(t *testing.T) {
	store := &memStore{}
	clock := newClock()
	entered := make(chan struct{})
	var once sync.Once
	manager, err := NewManager(context.Background(), Config{
		Store: store, Now: clock.Now, MaxActive: 2, MaxPerOwner: 2,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			if execution.Task.Objective == "saved" {
				once.Do(func() { close(entered) })
				<-ctx.Done()
				return Result{Text: "saved"}, nil
			}
			if execution.Task.Objective == "delegated" {
				execution.Attach("codex", "sess")
				execution.Delegate()
			}
			<-ctx.Done()
			return Result{}, ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := manager.Submit(context.Background(), "saved", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	delegated, err := manager.Submit(context.Background(), "delegated", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	queued, err := manager.Submit(context.Background(), "queued", FromVoice, SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	waitUntil(t, func() bool {
		task, _ := manager.Get(delegated.ID)
		// Delegation is published before the scheduler runs. Wait for the
		// replacement worker to start before testing its shutdown receipt.
		next, _ := manager.Get(queued.ID)
		return task.State == Delegated && len(task.Sessions) == 1 && next.State == Running
	})
	manager.Close()

	if task, ok := store.snapshot(saved.ID); !ok || task.State != Completed || task.Result != "saved" {
		t.Fatalf("finished receipt = %+v", task)
	}
	if task, _ := store.snapshot(delegated.ID); task.State != Delegated {
		t.Fatalf("delegated receipt = %+v", task)
	}
	// Delegation yielded its slot, so the next receipt started and then the
	// shutdown interrupt left it running for recovery.
	if task, _ := store.snapshot(queued.ID); task.State != Running {
		t.Fatalf("yielded task = %+v", task)
	}

	if err := store.SaveTask(context.Background(), Task{
		ID: "still-queued", Objective: "wait", State: Queued, Owner: "owner",
		CreatedAt: clock.Now(), UpdatedAt: clock.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	var reattached int
	restored, err := NewManager(context.Background(), Config{
		Store: store, Now: clock.Now,
		Reattach: func(context.Context, Task) (Worker, error) {
			reattached++
			return func(context.Context, *Execution) (Result, error) {
				return Result{Text: "resumed"}, nil
			}, nil
		},
		Worker: func(context.Context, *Execution) (Result, error) {
			t.Error("recovered work was replayed")
			return Result{}, errors.New("replayed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	waitUntil(t, func() bool {
		task, _ := restored.Get(delegated.ID)
		return task.State == Completed && task.Result == "resumed"
	})
	if reattached != 1 {
		t.Fatalf("reattach calls = %d", reattached)
	}
	for _, id := range []ID{saved.ID, queued.ID, "still-queued"} {
		task, _ := restored.Get(id)
		if id == saved.ID && task.State != Completed {
			t.Fatalf("saved was not kept: %+v", task)
		}
		if id != saved.ID && (task.State != Failed || task.Error != "Orb restarted before this task could be recovered.") {
			t.Fatalf("unfinished recovery = %+v", task)
		}
	}

	cancelling := Task{ID: "old", Objective: "stop", State: Cancelling, Owner: "owner", CreatedAt: clock.Now(), UpdatedAt: clock.Now()}
	if err := store.SaveTask(context.Background(), cancelling); err != nil {
		t.Fatal(err)
	}
	again, err := NewManager(context.Background(), Config{Store: store, Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	task, ok := again.Get("old")
	if !ok || task.State != Cancelled {
		t.Fatalf("cancelling recovery = %+v", task)
	}
}

func TestOnWorkSeesTheSubmittedInstruction(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex", Availability: gateway.Ready}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	var mu sync.Mutex
	var agent, instruction string
	manager := testManager(t, Config{
		Gateway: registry,
		OnWork: func(id string, work gateway.Work) {
			mu.Lock()
			agent, instruction = id, work.Instruction
			mu.Unlock()
		},
	})
	if _, err := manager.Submit(context.Background(), "Fix the retry", FromTyped, SubmitOptions{Owner: "local", Agent: "codex"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		for _, task := range manager.List() {
			if task.State.Terminal() {
				return true
			}
		}
		return false
	})
	mu.Lock()
	defer mu.Unlock()
	if agent != "codex" || instruction != "Fix the retry" {
		t.Fatalf("on work agent=%s instruction=%q", agent, instruction)
	}
}
