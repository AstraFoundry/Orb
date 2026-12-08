package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/task"
)

func TestPlanningLeaseShowsTheFirstRunsBranches(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book, opened := openPayment(t, ctx)
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "retries landed"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, messages []llm.Message) (<-chan llm.Delta, error) {
		own := "Write the client"
		if strings.Contains(objective, "SECOND") {
			own = "Add retry logic"
		}
		switch round {
		case 1:
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{attachCall(opened.ID)}, Done: true}), nil
		case 2:
			title := listedBranchTitle(messages)
			if title == "" {
				title = own
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				call("d", branchArgs("left", "do the work", opened.ID, title, "", nil, false)),
			}, Done: true}), nil
		default:
			return completion(llm.Delta{Text: "Done.", Done: true}), nil
		}
	})
	manager := startGated(t, ctx, model, book, 2, left)
	defer manager.Close()
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	for _, objective := range []string{"FIRST plan the payment client", "SECOND plan the payment client"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- runToDone(ctx, manager, objective)
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	if submits.Load() != 1 {
		t.Fatalf("submits = %d, want 1", submits.Load())
	}
}

func TestPlanningLeaseDoesNotDeadlockOnOppositeGoalOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	alpha, err := book.Open(ctx, "owner", "Alpha", "First outcome.", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	beta, err := book.Open(ctx, "owner", "Beta", "Second outcome.", "beta")
	if err != nil {
		t.Fatal(err)
	}
	var submits atomic.Int32
	left := countingPort("left", &submits, func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "ok"}, nil
	})
	model := scriptGoal(t, func(round int, objective string, _ []llm.Message) (<-chan llm.Delta, error) {
		if round > 1 {
			return completion(llm.Delta{Text: "Done.", Done: true}), nil
		}
		first, second := alpha.ID, beta.ID
		if strings.Contains(objective, "FIRST") {
			first, second = beta.ID, alpha.ID
		}
		return completion(llm.Delta{ToolCalls: []llm.ToolCall{
			attachTo("a", first),
			attachTo("b", second),
		}, Done: true}), nil
	})
	manager := startGated(t, ctx, model, book, 2, left)
	defer manager.Close()
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	for _, objective := range []string{"FIRST attach both goals", "SECOND attach both goals"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- runToDone(ctx, manager, objective)
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	if submits.Load() != 0 {
		t.Fatalf("submits = %d, want 0", submits.Load())
	}
}

func attachTo(id string, goalID domain.GoalID) llm.ToolCall {
	raw, _ := json.Marshal(map[string]string{"goal_id": string(goalID)})
	return llm.ToolCall{ID: id, Name: "attach_goal", Arguments: string(raw)}
}

func listedBranchTitle(messages []llm.Message) string {
	for _, message := range messages {
		if message.Role != "tool" {
			continue
		}
		var payload struct {
			Branches []struct {
				Title string `json:"title"`
			} `json:"branches"`
		}
		if json.Unmarshal([]byte(message.Content), &payload) != nil {
			continue
		}
		for _, branch := range payload.Branches {
			if branch.Title != "" {
				return branch.Title
			}
		}
	}
	return ""
}

func runToDone(ctx context.Context, manager *task.Runtime, objective string) error {
	accepted, err := manager.Submit(ctx, objective, task.FromTyped, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		return err
	}
	for {
		got, _ := manager.Get(accepted.ID)
		switch got.State {
		case task.Completed:
			return nil
		case task.Failed, task.Cancelled:
			return fmt.Errorf("%s: %s %s", objective, got.State, got.Error)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", objective, ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}
