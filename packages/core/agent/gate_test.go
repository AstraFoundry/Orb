package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/agent"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/task"
)

func TestSameTitleAcrossTasksSubmitsOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "retries landed", Artifacts: []string{"/tmp/retry.diff"}}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		switch {
		case strings.Contains(objective, "FIRST"):
			if round == 1 {
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					attachCall(opened.ID),
					call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
				}, Done: true}), nil
			}
			return completion(llm.Delta{Text: "Retries are in.", Done: true}), nil
		default:
			if round == 1 {
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					attachCall(opened.ID),
					call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
				}, Done: true}), nil
			}
			last := messages[len(messages)-1].Content
			if !strings.Contains(last, `"replayed":true`) || !strings.Contains(last, "retries landed") {
				t.Fatalf("second task was not a replay: %s", last)
			}
			return completion(llm.Delta{Text: "That branch already finished.", Done: true}), nil
		}
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "FIRST add retries to the payment client", task.Completed)
	submitAndWait(t, ctx, manager, "SECOND add retries to the payment client", task.Completed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
}

func TestRewordedInstructionOnDoneBranchReplays(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "retries landed"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		if strings.Contains(objective, "FIRST") {
			if round == 1 {
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					attachCall(opened.ID),
					call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
				}, Done: true}), nil
			}
			return completion(llm.Delta{Text: "Done.", Done: true}), nil
		}
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "make sure the tests pass", opened.ID, "Retries", "", nil, false)),
			}, Done: true}), nil
		}
		last := messages[len(messages)-1].Content
		if !strings.Contains(last, `"replayed":true`) || !strings.Contains(last, "task_id") {
			t.Fatalf("reworded dispatch was not replayed: %s", last)
		}
		return completion(llm.Delta{Text: "It already finished. I would need task_id to continue it.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "FIRST add retries", task.Completed)
	submitAndWait(t, ctx, manager, "SECOND is the retry change done", task.Completed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
}

func TestTaskIDWithNewInstructionSubmitsAgain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	var branchID string
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "step done"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		if strings.Contains(objective, "FIRST") {
			if round == 1 {
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					attachCall(opened.ID),
					call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
				}, Done: true}), nil
			}
			branchID = toolTaskID(messages)
			if branchID == "" {
				t.Fatalf("missing branch id in %s", joinTools(messages))
			}
			return completion(llm.Delta{Text: "Done.", Done: true}), nil
		}
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "cover the timeout path", opened.ID, "Retries", branchID, nil, false)),
			}, Done: true}), nil
		}
		return completion(llm.Delta{Text: "The timeout path is covered.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "FIRST add retries", task.Completed)
	submitAndWait(t, ctx, manager, "SECOND continue the retries branch", task.Completed)
	if submits.Load() != 2 {
		t.Fatalf("submits = %d, want 2", submits.Load())
	}
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Attempt != 2 || stored.Tasks[0].Status != domain.GoalTaskDone {
		t.Fatalf("branch %+v %v", stored.Tasks, err)
	}
}

func TestRunningBranchFromAnotherTaskAttaches(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	left := countingPort("left", &submits, func(ctx context.Context, _ gateway.Work) (gateway.Outcome, error) {
		select {
		case <-entered:
		default:
			close(entered)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return gateway.Outcome{}, ctx.Err()
		}
		return gateway.Outcome{StopReason: "end_turn", Text: "still working"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		if strings.Contains(objective, "SECOND") {
			if round == 1 {
				select {
				case <-entered:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					attachCall(opened.ID),
					call("d2", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
				}, Done: true}), nil
			}
			last := messages[len(messages)-1].Content
			if !strings.Contains(last, "already running") {
				t.Fatalf("second task did not attach: %s", last)
			}
			return completion(llm.Delta{Text: "It is already running.", Done: true}), nil
		}
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
			}, Done: true}), nil
		}
		return completion(llm.Delta{Text: "Finished.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 2, left)
	defer manager.Close()
	first, err := manager.Submit(ctx, "FIRST add retries", task.FromTyped, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.Submit(ctx, "SECOND add retries", task.FromTyped, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, ctx, manager, second.ID, task.Completed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
	close(release)
	waitState(t, ctx, manager, first.ID, task.Completed)
}

func TestBatchRunsDependentAfterParallelBlockers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{ID: "research", GoalID: opened.ID, Title: "Research", Status: domain.GoalTaskQueued}); err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{ID: "implement", GoalID: opened.ID, Title: "Implement", Status: domain.GoalTaskQueued}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	type span struct {
		instruction string
		start, end  time.Time
	}
	var spans []span
	var concurrent atomic.Int32
	bothStarted := make(chan struct{})
	work := func(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
		start := time.Now()
		if w.BranchID == "" || w.NewSessionID == "" || w.SessionID != "" {
			t.Errorf("expected a fresh reserved branch session, got %+v", w)
		}
		stored, err := book.Get(ctx, "owner", opened.ID)
		if err != nil {
			return gateway.Outcome{}, err
		}
		for _, branch := range stored.Tasks {
			if string(branch.ID) == w.BranchID && string(branch.SessionID) != w.NewSessionID {
				t.Errorf("branch %s was dispatched before saving its session", branch.ID)
			}
		}
		if w.Instruction != "verify the tests" {
			if concurrent.Add(1) == 2 {
				close(bothStarted)
			}
			select {
			case <-bothStarted:
			case <-ctx.Done():
				return gateway.Outcome{}, ctx.Err()
			}
		}
		mu.Lock()
		spans = append(spans, span{instruction: w.Instruction, start: start, end: time.Now()})
		mu.Unlock()
		return gateway.Outcome{StopReason: "end_turn", Text: w.Instruction + " done"}, nil
	}
	left := &mounted{id: "left", work: work}
	model := scriptGoal(t, func(round int, _ string, messages []llm.Message) (<-chan llm.Delta, error) {
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("a", branchArgs("left", "research the client", opened.ID, "Research", "research", nil, false)),
				call("b", branchArgs("left", "implement retries", opened.ID, "Implement", "implement", nil, false)),
				call("c", branchArgs("left", "verify the tests", opened.ID, "Verify", "", []string{"research", "implement"}, false)),
			}, Done: true}), nil
		}
		joined := joinTools(messages)
		if !strings.Contains(joined, "verify the tests done") {
			t.Fatalf("verify did not finish in this run: %s", joined)
		}
		return completion(llm.Delta{Text: "Research, implementation, and verification are done.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Plan the payment work", task.Completed)
	if len(spans) != 3 {
		t.Fatalf("submits %+v", spans)
	}
	var verify span
	ends := map[string]time.Time{}
	for _, item := range spans {
		ends[item.instruction] = item.end
		if item.instruction == "verify the tests" {
			verify = item
		}
	}
	if verify.start.IsZero() || verify.start.Before(ends["research the client"]) || verify.start.Before(ends["implement retries"]) {
		t.Fatalf("verify did not wait for both blockers: %+v", spans)
	}
}

func TestFailedDependencyWaitsWithoutSubmit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{ID: "research", GoalID: opened.ID, Title: "Research", Status: domain.GoalTaskQueued}); err != nil {
		t.Fatal(err)
	}
	var submits atomic.Int32
	left := countingPort("left", &submits, func(_ context.Context, w gateway.Work) (gateway.Outcome, error) {
		if strings.Contains(w.Instruction, "research") {
			return gateway.Outcome{StopReason: "refusal", Text: "no"}, nil
		}
		return gateway.Outcome{StopReason: "end_turn", Text: "verified"}, nil
	})
	model := scriptGoal(t, func(round int, _ string, messages []llm.Message) (<-chan llm.Delta, error) {
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("a", branchArgs("left", "research the client", opened.ID, "Research", "research", nil, false)),
				call("c", branchArgs("left", "verify the tests", opened.ID, "Verify", "", []string{"research"}, false)),
			}, Done: true}), nil
		}
		joined := joinTools(messages)
		if !strings.Contains(joined, `"waiting_on"`) || !strings.Contains(joined, "research") {
			t.Fatalf("verify was not held: %s", joined)
		}
		return completion(llm.Delta{Text: "Verification is waiting on the failed research.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Research then verify", task.Failed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1 (verify must not run)", submits.Load())
	}
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, branch := range stored.Tasks {
		if branch.Title == "Verify" && branch.Status != domain.GoalTaskQueued {
			t.Fatalf("verify %+v", branch)
		}
	}
}

func TestRerunSubmitsAgain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "tests passed"}, nil
	})
	var branchID string
	model := scriptGoal(t, func(round int, _ string, messages []llm.Message) (<-chan llm.Delta, error) {
		switch round {
		case 1:
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "run the tests", opened.ID, "Tests", "", nil, false)),
			}, Done: true}), nil
		case 2:
			branchID = toolTaskID(messages)
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				call("d2", branchArgs("left", "run the tests", opened.ID, "Tests", branchID, nil, true)),
			}, Done: true}), nil
		default:
			return completion(llm.Delta{Text: "I ran the tests again.", Done: true}), nil
		}
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "run the tests again", task.Completed)
	if submits.Load() != 2 {
		t.Fatalf("submits = %d, want 2", submits.Load())
	}
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Attempt != 2 {
		t.Fatalf("branch %+v %v", stored.Tasks, err)
	}
}

func TestStaleRunningBranchRestarts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	key := goal.DispatchKey("left", "add retries")
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		ID: "pay", GoalID: opened.ID, Title: "Retries", Status: domain.GoalTaskRunning,
		Attempt: 1, Receipt: "dead-task", DispatchKey: key, AgentID: "left",
	}); err != nil {
		t.Fatal(err)
	}
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "retries landed"}, nil
	})
	model := scriptGoal(t, func(round int, _ string, _ []llm.Message) (<-chan llm.Delta, error) {
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "add retries", opened.ID, "Retries", "pay", nil, false)),
			}, Done: true}), nil
		}
		return completion(llm.Delta{Text: "Restarted the interrupted branch.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "add retries again", task.Completed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Attempt != 2 || stored.Tasks[0].Status != domain.GoalTaskDone {
		t.Fatalf("branch %+v %v", stored.Tasks, err)
	}
}

func TestCancellationLeavesNoBranchRunning(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	entered := make(chan struct{})
	left := &mounted{id: "left", work: func(ctx context.Context, _ gateway.Work) (gateway.Outcome, error) {
		close(entered)
		<-ctx.Done()
		return gateway.Outcome{}, ctx.Err()
	}}
	model := scriptGoal(t, func(round int, _ string, _ []llm.Message) (<-chan llm.Delta, error) {
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
			}, Done: true}), nil
		}
		return completion(llm.Delta{Text: "should not synthesize", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	accepted, err := manager.Submit(ctx, "add retries", task.FromTyped, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := manager.Cancel(ctx, accepted.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, ctx, manager, accepted.ID, task.Cancelled)
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil || len(stored.Tasks) != 1 {
		t.Fatalf("goal %+v %v", stored, err)
	}
	if stored.Tasks[0].Status == domain.GoalTaskRunning || stored.Tasks[0].Status == domain.GoalTaskQueued {
		t.Fatalf("branch stuck %+v", stored.Tasks[0])
	}
	if stored.Tasks[0].Status != domain.GoalTaskCancelled {
		t.Fatalf("branch %+v", stored.Tasks[0])
	}
}

func TestReusedGoalReplaysSameBranchTitle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	var submits atomic.Int32
	var goalID string
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "retries landed"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		if strings.Contains(objective, "FIRST") {
			switch round {
			case 1:
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{{
					ID: "o", Name: "open_goal", Arguments: `{"title":"Payment retries","brief":"Make the client reliable."}`,
				}}, Done: true}), nil
			case 2:
				goalID = openedGoalID(messages)
				if goalID == "" {
					t.Fatalf("open result missing: %s", joinTools(messages))
				}
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					call("d", branchArgs("left", "add retries", domain.GoalID(goalID), "Retries", "", nil, false)),
				}, Done: true}), nil
			default:
				return completion(llm.Delta{Text: "Retries are in.", Done: true}), nil
			}
		}
		switch round {
		case 1:
			if !strings.Contains(messages[1].Content, "Payment retries") || !strings.Contains(messages[1].Content, `"status":"completed"`) {
				t.Fatalf("snapshot hid the completed goal: %s", messages[1].Content)
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{{
				ID: "o", Name: "open_goal", Arguments: `{"title":"  payment   RETRIES ","brief":"Same outcome."}`,
			}}, Done: true}), nil
		case 2:
			last := joinTools(messages)
			if !strings.Contains(last, `"existing":true`) || !strings.Contains(last, goalID) {
				t.Fatalf("open did not reuse: %s", last)
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				call("d", branchArgs("left", "add retries", domain.GoalID(goalID), "Retries", "", nil, false)),
			}, Done: true}), nil
		default:
			last := messages[len(messages)-1].Content
			if !strings.Contains(last, `"replayed":true`) || !strings.Contains(last, "retries landed") {
				t.Fatalf("reused branch was not replayed: %s", last)
			}
			return completion(llm.Delta{Text: "That branch already finished.", Done: true}), nil
		}
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "FIRST add retries to the payment client", task.Completed)
	submitAndWait(t, ctx, manager, "SECOND add retries to the payment client", task.Completed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
	active, err := book.ListActive(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	recent, err := book.ListRecent(ctx, "owner", time.Now().Add(-24*time.Hour))
	if err != nil || len(active) != 0 || len(recent) != 1 || string(recent[0].ID) != goalID || recent[0].Status != domain.GoalCompleted {
		t.Fatalf("active %+v recent %+v %v", active, recent, err)
	}
}

func TestDependsOnTitleResolves(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		ID: "research", GoalID: opened.ID, Title: "Research the API",
		Status: domain.GoalTaskRunning, Receipt: "live", Attempt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "should not run"}, nil
	})
	model := scriptGoal(t, func(round int, _ string, messages []llm.Message) (<-chan llm.Delta, error) {
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d", branchArgs("left", "implement the client", opened.ID, "Implement", "", []string{"research the api"}, false)),
			}, Done: true}), nil
		}
		joined := joinTools(messages)
		if !strings.Contains(joined, `"waiting_on":["research"]`) {
			t.Fatalf("dependency title was not resolved: %s", joined)
		}
		return completion(llm.Delta{Text: "Waiting on research.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Implement the client", task.Completed)
	if submits.Load() != 0 {
		t.Fatalf("submits = %d, want 0", submits.Load())
	}
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil {
		t.Fatal(err)
	}
	var impl domain.GoalTask
	for _, task := range stored.Tasks {
		if task.Title == "Implement" {
			impl = task
		}
	}
	if impl.Status != domain.GoalTaskQueued || len(impl.DependsOn) != 1 || impl.DependsOn[0] != "research" {
		t.Fatalf("branch %+v", impl)
	}
}

func TestGoalIDGivenAsBranchIDResolves(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	var branchID string
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "retries landed"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		if strings.Contains(objective, "FIRST") {
			if round == 1 {
				return completion(llm.Delta{ToolCalls: []llm.ToolCall{
					attachCall(opened.ID),
					call("d", branchArgs("left", "add retries", opened.ID, "Retries", "", nil, false)),
				}, Done: true}), nil
			}
			branchID = toolTaskID(messages)
			if branchID == "" {
				t.Fatalf("missing branch id in %s", joinTools(messages))
			}
			return completion(llm.Delta{Text: "Done.", Done: true}), nil
		}
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				attachCall(opened.ID),
				call("d2", branchArgs("left", "add retries", domain.GoalID(branchID), "Retries", "", nil, false)),
			}, Done: true}), nil
		}
		last := messages[len(messages)-1].Content
		if !strings.Contains(last, `"replayed":true`) || !strings.Contains(last, `"goal_id":"`+string(opened.ID)+`"`) {
			t.Fatalf("branch id was not resolved: %s", last)
		}
		return completion(llm.Delta{Text: "That branch already finished.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "FIRST add retries", task.Completed)
	submitAndWait(t, ctx, manager, "SECOND add retries", task.Completed)
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
}

func TestBranchIDDoesNotResolveUntilTheGoalIsOpened(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		ID: "branch-known", GoalID: opened.ID, Title: "Retries", Status: domain.GoalTaskDone, Outcome: "landed",
	}); err != nil {
		t.Fatal(err)
	}
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "should not run"}, nil
	})
	model := scriptGoal(t, func(round int, _ string, messages []llm.Message) (<-chan llm.Delta, error) {
		if round == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				call("d", branchArgs("left", "add retries", "branch-known", "Retries", "", nil, false)),
			}, Done: true}), nil
		}
		last := messages[len(messages)-1].Content
		if !strings.Contains(last, "Open or attach a goal first.") {
			t.Fatalf("branch id resolved without an opened goal: %s", last)
		}
		return completion(llm.Delta{Text: "I need the goal first.", Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 1, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Add retries", task.Completed)
	if submits.Load() != 0 {
		t.Fatalf("submits = %d, want 0", submits.Load())
	}
}

func openPayment(t *testing.T, ctx context.Context) (*goal.Memory, domain.Goal) {
	t.Helper()
	book := goal.NewMemory()
	opened, err := book.Open(ctx, "owner", "Payment", "Make the client reliable.", "add retries")
	if err != nil {
		t.Fatal(err)
	}
	return book, opened
}

func countingPort(id string, submits *atomic.Int32, work func(context.Context, gateway.Work) (gateway.Outcome, error)) *mounted {
	return &mounted{id: id, work: func(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
		submits.Add(1)
		return work(ctx, w)
	}}
}

func scriptGoal(t *testing.T, next func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error)) llm.Model {
	t.Helper()
	var mu sync.Mutex
	rounds := map[string]int{}
	return modelFunc(func(ctx context.Context, request llm.Request) (<-chan llm.Delta, error) {
		if !strings.Contains(request.Messages[0].Content, "replays its stored result") || !strings.Contains(request.Messages[0].Content, "rerun") || !strings.Contains(request.Messages[0].Content, "check active and recent goals") {
			t.Errorf("instructions missing the dispatch gate hint: %s", request.Messages[0].Content)
		}
		raw, _ := json.Marshal(request.Tools)
		if !strings.Contains(string(raw), "Redo a finished branch only when the user asked to redo it.") {
			t.Errorf("dispatch schema missing rerun: %s", raw)
		}
		objective := requestObjective(request.Messages)
		mu.Lock()
		rounds[objective]++
		round := rounds[objective]
		mu.Unlock()
		return next(round, objective, request.Messages)
	})
}

func startGated(t *testing.T, ctx context.Context, model llm.Model, book goal.Book, slots int, ports ...gateway.Port) *task.Runtime {
	t.Helper()
	registry, err := gateway.NewRegistry(ports...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { registry.Close() })
	main, err := agent.New(agent.Config{Gateway: registry, Model: model, Goals: book})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := task.NewManager(ctx, task.Config{
		Gateway: registry, Worker: main.Run, MaxActive: slots, MaxPerOwner: slots, Store: taskStore{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func attachCall(id domain.GoalID) llm.ToolCall {
	return llm.ToolCall{ID: "attach", Name: "attach_goal", Arguments: `{"goal_id":"` + string(id) + `"}`}
}

func branchArgs(agentID, instruction string, goalID domain.GoalID, title, taskID string, deps []string, rerun bool) string {
	branch := map[string]any{"title": title}
	if taskID != "" {
		branch["task_id"] = taskID
	}
	if deps != nil {
		branch["depends_on"] = deps
	}
	if rerun {
		branch["rerun"] = true
	}
	raw, _ := json.Marshal(map[string]any{
		"agent": agentID, "instruction": instruction, "goal_id": string(goalID), "branch": branch,
	})
	return string(raw)
}

func requestObjective(messages []llm.Message) string {
	if len(messages) < 2 {
		return ""
	}
	var snap struct {
		Objective string `json:"objective"`
	}
	if json.Unmarshal([]byte(messages[1].Content), &snap) != nil {
		return messages[1].Content
	}
	return snap.Objective
}

func openedGoalID(messages []llm.Message) string {
	for _, message := range messages {
		var payload struct {
			GoalID string `json:"goal_id"`
			Error  string `json:"error"`
		}
		if message.Role == "tool" && json.Unmarshal([]byte(message.Content), &payload) == nil && payload.GoalID != "" && payload.Error == "" {
			return payload.GoalID
		}
	}
	return ""
}

func toolTaskID(messages []llm.Message) string {
	for _, message := range messages {
		var payload struct {
			TaskID string `json:"task_id"`
			Error  string `json:"error"`
		}
		if message.Role == "tool" && json.Unmarshal([]byte(message.Content), &payload) == nil && payload.TaskID != "" && payload.Error == "" {
			return payload.TaskID
		}
	}
	return ""
}

func joinTools(messages []llm.Message) string {
	var b strings.Builder
	for _, message := range messages {
		if message.Role == "tool" {
			b.WriteString(message.Content)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
