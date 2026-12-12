package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/agent"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/surface"
	"orb.local/core/task"
)

func TestDispatchWithoutAnOpenedGoalIsRejected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	opened, err := book.Open(ctx, "owner", "Existing outcome", "Already in progress.", "earlier request")
	if err != nil {
		t.Fatal(err)
	}
	dispatched := false
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		dispatched = true
		return gateway.Outcome{StopReason: "end_turn", Text: "should not run"}, nil
	}}
	step := 0
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		step++
		if step == 1 {
			names := toolNames(request.Tools)
			for _, name := range []string{"open_goal", "attach_goal", "merge_goals", "dispatch_agent"} {
				if !strings.Contains(names, name) {
					t.Errorf("tools %s missing %s", names, name)
				}
			}
			raw, _ := json.Marshal(request.Tools)
			if !strings.Contains(string(raw), `"goal_id"`) || !strings.Contains(string(raw), `"branch"`) {
				t.Fatalf("dispatch schema: %s", raw)
			}
			prompt := request.Messages[1].Content
			if !strings.Contains(prompt, `"active_goals"`) || !strings.Contains(prompt, opened.Title) || !strings.Contains(prompt, "earlier request") {
				t.Fatalf("snapshot: %s", prompt)
			}
			if !strings.Contains(request.Messages[0].Content, "You own goals") || !strings.Contains(request.Messages[0].Content, "check active and recent goals") {
				t.Errorf("instructions omit goal ownership: %s", request.Messages[0].Content)
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("d", `{"agent":"left","instruction":"Do it","goal_id":"`+string(opened.ID)+`","branch":{"title":"Do it"}}`)}, Done: true}), nil
		}
		last := request.Messages[len(request.Messages)-1].Content
		if !strings.Contains(last, "Open or attach a goal first.") {
			t.Fatalf("tool error: %s", last)
		}
		return completion(llm.Delta{Text: "I need a goal before I can send that work.", Done: true}), nil
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	id := submitAndWait(t, ctx, manager, "Do the thing", task.Completed)
	if dispatched {
		t.Fatal("dispatch ran without an opened goal")
	}
	if got, _ := manager.Get(id); got.Result != "I need a goal before I can send that work." {
		t.Fatalf("result %+v", got)
	}
}

func TestOpenGoalThenDispatchRecordsTheBranch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	var sawWork gateway.Work
	left := &mounted{id: "left", models: []string{"fast", "deep"}, work: func(_ context.Context, w gateway.Work) (gateway.Outcome, error) {
		sawWork = w
		return gateway.Outcome{StopReason: "end_turn", Text: "Branch finished cleanly.", Artifacts: []string{"/tmp/diff.patch"}}, nil
	}}
	step := 0
	var goalID string
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		step++
		switch step {
		case 1:
			if !strings.Contains(request.Messages[0].Content, surface.Layer0RoutingPrompt()) {
				t.Fatal("missing visual routing")
			}
			if !strings.Contains(request.Messages[1].Content, `"models":["fast","deep"]`) {
				t.Fatalf("Main Agent context did not include mounted models: %s", request.Messages[1].Content)
			}
			// Dispatch is listed before open. Goal tools in the batch run first.
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				call("d", `{"agent":"left","instruction":"Fix the retry","goal_id":"pending","branch":{"title":"Fix retry"}}`),
				{ID: "o", Name: "open_goal", Arguments: `{"title":"Stop the flake","brief":"The payment retry flakes under load."}`},
			}, Done: true}), nil
		case 2:
			for _, message := range request.Messages {
				var payload struct {
					GoalID string `json:"goal_id"`
					Error  string `json:"error"`
				}
				if message.Role == "tool" && json.Unmarshal([]byte(message.Content), &payload) == nil && payload.GoalID != "" && payload.Error == "" {
					goalID = payload.GoalID
				}
			}
			if goalID == "" {
				t.Fatalf("open_goal result missing from %+v", request.Messages)
			}
			// The first dispatch used a placeholder id and must have been rejected.
			if !strings.Contains(request.Messages[len(request.Messages)-2].Content, "Open or attach a goal first.") &&
				!strings.Contains(request.Messages[3].Content, "Open or attach a goal first.") {
				joined := ""
				for _, message := range request.Messages {
					joined += message.Content + "\n"
				}
				if !strings.Contains(joined, "Open or attach a goal first.") {
					t.Fatalf("placeholder dispatch was accepted: %s", joined)
				}
			}
			args := `{"agent":"left","model":"deep","instruction":"Fix the retry","goal_id":"` + goalID + `","branch":{"title":"Fix retry"}}`
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("d2", args)}, Done: true}), nil
		default:
			if report := request.Messages[len(request.Messages)-1].Content; !strings.Contains(report, "Branch finished cleanly.") ||
				!strings.Contains(report, `"model":"deep"`) {
				t.Fatalf("report: %s", request.Messages[len(request.Messages)-1].Content)
			}
			return completion(llm.Delta{Text: "The retry is stable.", Done: true}), nil
		}
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Stop the flaky payment retry", task.Completed)
	if sawWork.GoalID != goalID || sawWork.Instruction != "Fix the retry" || sawWork.Model != "deep" {
		t.Fatalf("work %+v", sawWork)
	}
	got, err := book.Get(ctx, "owner", domain.GoalID(goalID))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.GoalCompleted || len(got.Tasks) != 1 {
		t.Fatalf("goal %+v", got)
	}
	branch := got.Tasks[0]
	if branch.Status != domain.GoalTaskDone || branch.AgentID != "left" || branch.Model != "deep" || sawWork.NewSessionID == "" ||
		branch.ID != domain.GoalTaskID(sawWork.BranchID) || branch.SessionID != domain.SessionID(sawWork.NewSessionID) ||
		!strings.Contains(branch.Outcome, "Branch finished cleanly.") || len(branch.Artifacts) != 1 ||
		len(got.Requests) != 1 || got.Requests[0].Text != "Stop the flaky payment retry" {
		t.Fatalf("branch %+v requests %+v", branch, got.Requests)
	}
}

func TestFailedDispatchMarksTheBranchFailed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "refusal", Text: "partial"}, nil
	}}
	step := 0
	var goalID string
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		step++
		switch step {
		case 1:
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{{
				ID: "o", Name: "open_goal", Arguments: `{"title":"Try the change","brief":"See if the agent can do it."}`,
			}}, Done: true}), nil
		case 2:
			for _, message := range request.Messages {
				var payload struct {
					GoalID string `json:"goal_id"`
				}
				if json.Unmarshal([]byte(message.Content), &payload) == nil && payload.GoalID != "" {
					goalID = payload.GoalID
				}
			}
			args := `{"agent":"left","instruction":"Try","goal_id":"` + goalID + `","branch":{"title":"Try the change"}}`
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("d", args)}, Done: true}), nil
		default:
			last := request.Messages[len(request.Messages)-1].Content
			if !strings.Contains(last, "did not produce a final result") {
				t.Fatalf("failure report: %s", last)
			}
			return completion(llm.Delta{Text: "That attempt failed.", Done: true}), nil
		}
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	id := submitAndWait(t, ctx, manager, "Try the change", task.Failed)
	if got, _ := manager.Get(id); got.Result != "" || got.Error == "" {
		t.Fatalf("receipt %+v", got)
	}
	stored, err := book.Get(ctx, "owner", domain.GoalID(goalID))
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Tasks) != 1 || stored.Tasks[0].Status != domain.GoalTaskFailed ||
		stored.Tasks[0].Outcome != "The agent did not produce a final result." || stored.Status != domain.GoalNeedsYou {
		t.Fatalf("branch %+v status %s", stored.Tasks, stored.Status)
	}
}

func TestAttachAndMergeGoals(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	keep, err := book.Open(ctx, "owner", "Release", "Ship the release.", "cut it")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{GoalID: keep.ID, ID: "branch-keep", Title: "Tag", Status: domain.GoalTaskRunning}); err != nil {
		t.Fatal(err)
	}
	drop, err := book.Open(ctx, "owner", "Release notes", "Same release.", "write notes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{GoalID: drop.ID, ID: "branch-drop", Title: "Notes", Status: domain.GoalTaskDone, Outcome: "notes"}); err != nil {
		t.Fatal(err)
	}
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		t.Error("attach and merge dispatched an agent")
		return gateway.Outcome{}, nil
	}}
	step := 0
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		step++
		if step > 1 {
			last := request.Messages[len(request.Messages)-1].Content
			if !strings.Contains(last, `"attached":true`) && !strings.Contains(last, string(keep.ID)) {
				t.Fatalf("merge result: %s", last)
			}
			return completion(llm.Delta{Text: "Both requests are on the release.", Done: true}), nil
		}
		return completion(llm.Delta{ToolCalls: []llm.ToolCall{
			{ID: "a", Name: "attach_goal", Arguments: `{"goal_id":"` + string(keep.ID) + `"}`},
			{ID: "m", Name: "merge_goals", Arguments: `{"into":"` + string(keep.ID) + `","from":["` + string(drop.ID) + `"]}`},
		}, Done: true}), nil
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Add the notes to the release", task.Completed)
	merged, err := book.Get(ctx, "owner", keep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.Tasks) != 2 || len(merged.Requests) < 2 {
		t.Fatalf("merged %+v", merged)
	}
	found := false
	for _, req := range merged.Requests {
		if req.Text == "Add the notes to the release" {
			found = true
		}
	}
	if !found {
		t.Fatalf("requests %+v", merged.Requests)
	}
	archived, err := book.Get(ctx, "owner", drop.ID)
	if err != nil || archived.Status != domain.GoalArchived || len(archived.Tasks) != 0 {
		t.Fatalf("source %+v %v", archived, err)
	}
}

func TestAnswerWithoutDispatchOpensNoGoal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	model := modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
		return completion(llm.Delta{Text: "It is 17:00.", Done: true}), nil
	})
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		t.Error("a direct answer dispatched an agent")
		return gateway.Outcome{}, nil
	}}
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "What time is it?", task.Completed)
	active, err := book.ListActive(ctx, "owner")
	if err != nil || len(active) != 0 {
		t.Fatalf("goals %+v %v", active, err)
	}
}

func TestSnapshotListsACompletedGoal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	done, err := book.Open(ctx, "owner", "Payment retries", "Make the client reliable.", "add retries")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		ID: "branch-0", GoalID: done.ID, Title: "Research", Status: domain.GoalTaskDone, Outcome: "notes",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		ID: "branch-1", GoalID: done.ID, Title: "Retries", Status: domain.GoalTaskDone,
		Outcome: "retries landed", DependsOn: []domain.GoalTaskID{"branch-0"}, Attempt: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := book.Open(ctx, "owner", "Still going", "Work in flight.", "keep going"); err != nil {
		t.Fatal(err)
	}
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		t.Error("listing a goal dispatched an agent")
		return gateway.Outcome{}, nil
	}}
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		var snap struct {
			Goals []struct {
				Title    string `json:"title"`
				Status   string `json:"status"`
				Branches []struct {
					ID        string   `json:"id"`
					Title     string   `json:"title"`
					Status    string   `json:"status"`
					Outcome   string   `json:"outcome"`
					DependsOn []string `json:"depends_on"`
					Attempt   int      `json:"attempt"`
				} `json:"branches"`
			} `json:"active_goals"`
		}
		if err := json.Unmarshal([]byte(request.Messages[1].Content), &snap); err != nil {
			t.Fatal(err)
		}
		var foundCompleted, foundActive bool
		for _, g := range snap.Goals {
			switch g.Title {
			case "Still going":
				foundActive = g.Status == "active"
			case "Payment retries":
				foundCompleted = g.Status == "completed" && len(g.Branches) == 2 &&
					g.Branches[1].ID == "branch-1" && g.Branches[1].Title == "Retries" &&
					g.Branches[1].Status == "done" && g.Branches[1].Outcome == "retries landed" &&
					g.Branches[1].Attempt == 2 && len(g.Branches[1].DependsOn) == 1 &&
					g.Branches[1].DependsOn[0] == "branch-0"
			}
		}
		if !foundCompleted || !foundActive {
			t.Fatalf("snapshot %+v", snap.Goals)
		}
		return completion(llm.Delta{Text: "Retries already landed.", Done: true}), nil
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Did the retries land?", task.Completed)
}

func TestSnapshotCapsRecentGoals(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	active, err := book.Open(ctx, "owner", "Still going", "Work in flight.", "keep going")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		GoalID: active.ID, Title: "Keep", Status: domain.GoalTaskRunning,
	}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"One", "Two", "Three", "Four", "Five"} {
		g, err := book.Open(ctx, "owner", title, "Finished.", "please")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
			GoalID: g.ID, Title: "Branch", Status: domain.GoalTaskDone, Outcome: "done",
		}); err != nil {
			t.Fatal(err)
		}
	}
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		t.Error("listing goals dispatched an agent")
		return gateway.Outcome{}, nil
	}}
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		var snap struct {
			Goals []struct {
				Status string `json:"status"`
			} `json:"active_goals"`
		}
		if err := json.Unmarshal([]byte(request.Messages[1].Content), &snap); err != nil {
			t.Fatal(err)
		}
		var completed, inPlay int
		for _, g := range snap.Goals {
			if g.Status == "completed" {
				completed++
			} else {
				inPlay++
			}
		}
		if inPlay != 1 || completed != 4 || len(snap.Goals) != 5 {
			t.Fatalf("goals %+v", snap.Goals)
		}
		return completion(llm.Delta{Text: "Four recent goals are listed.", Done: true}), nil
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "What finished?", task.Completed)
}

func TestOpenGoalReusesAnActiveGoal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	opened, err := book.Open(ctx, "owner", "Payment retries", "Make the client reliable.", "add retries")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "owner", domain.GoalTask{
		GoalID: opened.ID, Title: "Retries", Status: domain.GoalTaskRunning,
	}); err != nil {
		t.Fatal(err)
	}
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		t.Error("reusing a goal dispatched an agent")
		return gateway.Outcome{}, nil
	}}
	step := 0
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		step++
		if step > 1 {
			last := request.Messages[len(request.Messages)-1].Content
			if !strings.Contains(last, `"existing":true`) || !strings.Contains(last, string(opened.ID)) ||
				!strings.Contains(last, "A goal for this outcome already exists") {
				t.Fatalf("open result: %s", last)
			}
			return completion(llm.Delta{Text: "That goal is already open.", Done: true}), nil
		}
		return completion(llm.Delta{ToolCalls: []llm.ToolCall{{
			ID: "o", Name: "open_goal", Arguments: `{"title":"  payment   RETRIES ","brief":"Same outcome."}`,
		}}, Done: true}), nil
	})
	manager := startMainWithGoals(t, ctx, model, book, left)
	defer manager.Close()
	submitAndWait(t, ctx, manager, "Add retries again", task.Completed)
	active, err := book.ListActive(ctx, "owner")
	if err != nil || len(active) != 1 || active[0].ID != opened.ID {
		t.Fatalf("active %+v %v", active, err)
	}
	found := false
	for _, req := range active[0].Requests {
		if req.Text == "Add retries again" {
			found = true
		}
	}
	if !found || active[0].Status != domain.GoalActive {
		t.Fatalf("goal %+v", active[0])
	}
}

func startMainWithGoals(t *testing.T, ctx context.Context, model llm.Model, book goal.Book, ports ...gateway.Port) *task.Runtime {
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
	manager, err := task.NewManager(ctx, task.Config{Gateway: registry, Worker: main.Run, Store: taskStore{}})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}
