package goal

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
)

func timeDate() time.Time {
	return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
}

func liveIn(ids ...string) func(string) bool {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return func(receipt string) bool { return set[receipt] }
}

func seed(t *testing.T, tasks ...domain.GoalTask) domain.Goal {
	t.Helper()
	g, err := Open("g", "Payment", "Make the client reliable.", "add retries", timeDate())
	if err != nil {
		t.Fatal(err)
	}
	for i, task := range tasks {
		task.GoalID = g.ID
		if task.CreatedAt.IsZero() {
			task.CreatedAt = timeDate().Add(time.Duration(i) * time.Minute)
		}
		if task.UpdatedAt.IsZero() {
			task.UpdatedAt = task.CreatedAt
		}
		g, _, err = UpsertTask(g, task, task.UpdatedAt)
		if err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func TestDispatchKeyCollapsesWhitespace(t *testing.T) {
	a := DispatchKey("left", "  add   retries\tto the client ")
	b := DispatchKey("left", "add retries to the client")
	c := DispatchKey("right", "add retries to the client")
	if a != b || a == c || len(a) != 64 {
		t.Fatalf("keys %s %s %s", a, b, c)
	}
}

func TestAdmitModelSelectionIsScopedToTheBranchSession(t *testing.T) {
	now := timeDate()
	req := BranchRequest{Agent: "left", Title: "Research", Instruction: "check the evidence", Model: "fast", NewSessionID: "first"}
	g, first, err := Admit(seed(t), req, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: first.Task.ID, Status: domain.GoalTaskDone}, now)
	if err != nil {
		t.Fatal(err)
	}
	req.TaskID = first.Task.ID
	_, replay, err := Admit(g, req, nil, now)
	if err != nil || replay.Verdict != VerdictReplay || replay.Task.Model != "fast" {
		t.Fatalf("same model and assignment should replay: %+v, %v", replay, err)
	}
	req.Model, req.NewSessionID = "deep", "second"
	_, changed, err := Admit(g, req, nil, now)
	if err != nil || changed.Verdict != VerdictStart || changed.Task.Model != "deep" ||
		changed.Task.SessionID != "second" || changed.Task.DispatchKey == first.Task.DispatchKey {
		t.Fatalf("changing models should start a different session and assignment: %+v, %v", changed, err)
	}
	req.SessionID, req.NewSessionID = "first", ""
	if _, _, err := Admit(g, req, nil, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("existing session accepted another model: %v", err)
	}
	req.Model, req.Instruction = "", "check the updated evidence"
	_, resumed, err := Admit(g, req, nil, now)
	if err != nil || resumed.Verdict != VerdictStart || resumed.Task.Model != "fast" || resumed.Task.SessionID != "first" {
		t.Fatalf("continued session did not inherit its model: %+v, %v", resumed, err)
	}
	req.SessionID, req.NewSessionID, req.Rerun = "", "redo", true
	_, rerun, err := Admit(g, req, nil, now)
	if err != nil || rerun.Verdict != VerdictStart || rerun.Task.Model != "fast" || rerun.Task.SessionID != "redo" {
		t.Fatalf("rerun did not carry the branch's model to the new session: %+v, %v", rerun, err)
	}
}

func TestAdmitRules(t *testing.T) {
	now := timeDate().Add(time.Hour)
	key := DispatchKey("left", "add retries")
	other := DispatchKey("left", "run the tests again")

	t.Run("new branch starts", func(t *testing.T) {
		g := seed(t)
		next, adm, err := Admit(g, BranchRequest{
			Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "outer",
		}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Status != domain.GoalTaskRunning ||
			adm.Task.Attempt != 1 || adm.Task.Receipt != "outer" || adm.Task.DispatchKey != key ||
			adm.Task.Activity != "Working" || adm.Task.Outcome != "" || len(next.Tasks) != 1 {
			t.Fatalf("admit %+v err %v tasks %d", adm, err, len(next.Tasks))
		}
	})

	t.Run("blockers wait without an attempt", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "a", Title: "Research", Status: domain.GoalTaskRunning, Receipt: "live", Attempt: 1})
		next, adm, err := Admit(g, BranchRequest{
			Title: "Implement", Agent: "left", Instruction: "implement", Receipt: "outer",
			DependsOn: []domain.GoalTaskID{"a"},
		}, liveIn("live", "outer"), now)
		if err != nil || adm.Verdict != VerdictWait || adm.Task.Status != domain.GoalTaskQueued ||
			adm.Task.Attempt != 0 || adm.Task.Receipt != "" || len(adm.Blockers) != 1 || adm.Blockers[0] != "a" {
			t.Fatalf("wait %+v err %v", adm, err)
		}
		if !strings.Contains(adm.Reason, "a") || strings.Contains(adm.Reason, "failed") {
			t.Fatalf("reason %q", adm.Reason)
		}
		if next.Tasks[1].Status != domain.GoalTaskQueued || next.Status != domain.GoalActive {
			t.Fatalf("saved %+v", next.Tasks)
		}
	})

	t.Run("failed blocker is named", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "a", Title: "Research", Status: domain.GoalTaskFailed, Outcome: "nope"})
		_, adm, err := Admit(g, BranchRequest{
			Title: "Implement", Agent: "left", Instruction: "implement",
			DependsOn: []domain.GoalTaskID{"a", "missing-not"},
		}, nil, now)
		if err == nil {
			t.Fatal("missing dependency was accepted")
		}
		_, adm, err = Admit(g, BranchRequest{
			Title: "Implement", Agent: "left", Instruction: "implement",
			DependsOn: []domain.GoalTaskID{"a"},
		}, nil, now)
		if err != nil || adm.Verdict != VerdictWait || !strings.Contains(adm.Reason, "a (failed)") {
			t.Fatalf("wait %+v err %v", adm, err)
		}
	})

	t.Run("cancelled blocker is named", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "a", Title: "Research", Status: domain.GoalTaskCancelled})
		_, adm, err := Admit(g, BranchRequest{
			Title: "Implement", DependsOn: []domain.GoalTaskID{"a"}, Agent: "left", Instruction: "implement",
		}, nil, now)
		if err != nil || adm.Verdict != VerdictWait || !strings.Contains(adm.Reason, "a (cancelled)") {
			t.Fatalf("wait %+v err %v", adm, err)
		}
	})

	t.Run("needs you attaches", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskNeedsYou, Attempt: 1, Receipt: "outer"})
		next, adm, err := Admit(g, BranchRequest{TaskID: "b", Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "new"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictAttach || adm.Task.Status != domain.GoalTaskNeedsYou || next.Tasks[0].UpdatedAt != g.Tasks[0].UpdatedAt {
			t.Fatalf("attach %+v err %v", adm, err)
		}
		if !strings.Contains(adm.Reason, "user") {
			t.Fatalf("reason %q", adm.Reason)
		}
	})

	t.Run("waiting external attaches", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskWaitingExternal})
		_, adm, err := Admit(g, BranchRequest{Title: "retries", Agent: "left", Instruction: "add retries"}, nil, now)
		if err != nil || adm.Verdict != VerdictAttach || adm.Task.ID != "b" || !strings.Contains(adm.Reason, "outside") {
			t.Fatalf("attach %+v err %v", adm, err)
		}
	})

	t.Run("live running attaches", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskRunning, Receipt: "outer", Attempt: 1, DispatchKey: key})
		_, adm, err := Admit(g, BranchRequest{Title: "Retries", Agent: "left", Instruction: "something else", Receipt: "other"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictAttach || adm.Task.Attempt != 1 {
			t.Fatalf("attach %+v err %v", adm, err)
		}
	})

	t.Run("live queued attaches", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskQueued, Receipt: "outer", Attempt: 1})
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Agent: "left", Instruction: "add retries"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictAttach || !strings.Contains(adm.Reason, "queued") {
			t.Fatalf("attach %+v err %v", adm, err)
		}
	})

	t.Run("dead receipt restarts", func(t *testing.T) {
		g := seed(t, domain.GoalTask{
			ID: "b", Title: "Retries", Status: domain.GoalTaskRunning, Receipt: "dead", Attempt: 1,
			DispatchKey: key, Outcome: "partial", Artifacts: []string{"/tmp/old"},
		})
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Attempt != 2 || adm.Task.Receipt != "outer" ||
			adm.Task.Outcome != "" || adm.Task.Artifacts != nil || adm.Task.DispatchKey != key {
			t.Fatalf("restart %+v err %v", adm, err)
		}
	})

	t.Run("empty receipt restarts", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskRunning, Attempt: 1, DispatchKey: key})
		_, adm, err := Admit(g, BranchRequest{Title: "  RETRIES  ", Agent: "left", Instruction: "add retries", Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.ID != "b" || adm.Task.Attempt != 2 {
			t.Fatalf("restart %+v err %v", adm, err)
		}
	})

	t.Run("done same key replays", func(t *testing.T) {
		g := seed(t, domain.GoalTask{
			ID: "b", Title: "Retries", Status: domain.GoalTaskDone, DispatchKey: key, Attempt: 1,
			Outcome: "retries landed", Artifacts: []string{"/tmp/diff"},
		})
		next, adm, err := Admit(g, BranchRequest{Title: "retries", Agent: "left", Instruction: " add   retries "}, nil, now)
		if err != nil || adm.Verdict != VerdictReplay || adm.Task.Outcome != "retries landed" || len(adm.Task.Artifacts) != 1 ||
			next.Tasks[0].Status != domain.GoalTaskDone {
			t.Fatalf("replay %+v err %v", adm, err)
		}
	})

	t.Run("done rerun starts", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskDone, DispatchKey: key, Attempt: 1, Outcome: "done"})
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Agent: "left", Instruction: "add retries", Rerun: true, Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Attempt != 2 || adm.Task.Outcome != "" {
			t.Fatalf("rerun %+v err %v", adm, err)
		}
	})

	t.Run("done new instruction with task id continues", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskDone, DispatchKey: key, Attempt: 1, Outcome: "done"})
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Title: "Retries", Agent: "left", Instruction: "run the tests again", Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Attempt != 2 || adm.Task.DispatchKey != other {
			t.Fatalf("continue %+v err %v", adm, err)
		}
	})

	t.Run("done new instruction by title replays", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskDone, DispatchKey: key, Attempt: 1, Outcome: "done"})
		_, adm, err := Admit(g, BranchRequest{Title: "Retries", Agent: "left", Instruction: "run the tests again"}, nil, now)
		if err != nil || adm.Verdict != VerdictReplay || adm.Task.Attempt != 1 || !strings.Contains(adm.Reason, "task_id") || !strings.Contains(adm.Reason, "rerun") {
			t.Fatalf("replay %+v err %v", adm, err)
		}
	})

	t.Run("failed same key replays", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskFailed, DispatchKey: key, Attempt: 1, Outcome: "the agent did not produce a final result."})
		_, adm, err := Admit(g, BranchRequest{Title: "Retries", Agent: "left", Instruction: "add retries"}, nil, now)
		if err != nil || adm.Verdict != VerdictReplay || !strings.Contains(adm.Reason, "rerun") || adm.Task.Outcome == "" {
			t.Fatalf("replay %+v err %v", adm, err)
		}
	})

	t.Run("failed new instruction starts", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskFailed, DispatchKey: key, Attempt: 1, Outcome: "nope"})
		_, adm, err := Admit(g, BranchRequest{Title: "Retries", Agent: "left", Instruction: "run the tests again", Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Attempt != 2 || adm.Task.Outcome != "" {
			t.Fatalf("start %+v err %v", adm, err)
		}
	})

	t.Run("failed rerun starts", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskFailed, DispatchKey: key, Attempt: 1})
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Agent: "left", Instruction: "add retries", Rerun: true, Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Attempt != 2 {
			t.Fatalf("rerun %+v err %v", adm, err)
		}
	})

	t.Run("cancelled same key replays", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskCancelled, DispatchKey: key, Attempt: 1, Outcome: "The work was cancelled."})
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Agent: "left", Instruction: "add retries"}, nil, now)
		if err != nil || adm.Verdict != VerdictReplay || !strings.Contains(adm.Reason, "cancelled") {
			t.Fatalf("replay %+v err %v", adm, err)
		}
	})

	t.Run("title prefers unsettled then recent", func(t *testing.T) {
		g := seed(t,
			domain.GoalTask{ID: "old", Title: "Retries", Status: domain.GoalTaskDone, UpdatedAt: timeDate(), DispatchKey: key, Outcome: "old"},
			domain.GoalTask{ID: "newer", Title: "retries", Status: domain.GoalTaskDone, UpdatedAt: timeDate().Add(time.Minute), DispatchKey: key, Outcome: "newer"},
		)
		_, adm, err := Admit(g, BranchRequest{Title: "RETRIES", Agent: "left", Instruction: "add retries"}, nil, now)
		if err != nil || adm.Task.ID != "newer" {
			t.Fatalf("recent %+v err %v", adm, err)
		}
		g, _, err = UpsertTask(g, domain.GoalTask{ID: "live", Title: "  retries ", Status: domain.GoalTaskRunning, Receipt: "outer", UpdatedAt: timeDate()}, timeDate())
		if err != nil {
			t.Fatal(err)
		}
		_, adm, err = Admit(g, BranchRequest{Title: "retries", Agent: "left", Instruction: "other"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictAttach || adm.Task.ID != "live" {
			t.Fatalf("unsettled %+v err %v", adm, err)
		}
	})

	t.Run("unknown task id", func(t *testing.T) {
		g := seed(t)
		_, _, err := Admit(g, BranchRequest{TaskID: "missing", Title: "Retries", Agent: "left", Instruction: "add retries"}, nil, now)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err %v", err)
		}
	})

	t.Run("nil depends keeps stored", func(t *testing.T) {
		g := seed(t,
			domain.GoalTask{ID: "a", Title: "Research", Status: domain.GoalTaskDone},
			domain.GoalTask{ID: "b", Title: "Implement", Status: domain.GoalTaskFailed, DependsOn: []domain.GoalTaskID{"a"}, DispatchKey: other, Attempt: 1},
		)
		_, adm, err := Admit(g, BranchRequest{TaskID: "b", Agent: "left", Instruction: "add retries", Receipt: "outer"}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictStart || len(adm.Task.DependsOn) != 1 || adm.Task.DependsOn[0] != "a" {
			t.Fatalf("deps %+v err %v", adm.Task.DependsOn, err)
		}
	})

	t.Run("wait then start when the blocker finishes", func(t *testing.T) {
		g := seed(t, domain.GoalTask{ID: "a", Title: "Research", Status: domain.GoalTaskQueued})
		next, adm, err := Admit(g, BranchRequest{
			Title: "Implement", Agent: "left", Instruction: "implement", Receipt: "outer",
			DependsOn: []domain.GoalTaskID{"a"},
		}, liveIn("outer"), now)
		if err != nil || adm.Verdict != VerdictWait {
			t.Fatalf("wait %+v err %v", adm, err)
		}
		id := adm.Task.ID
		next, _, err = UpsertTask(next, domain.GoalTask{ID: "a", Status: domain.GoalTaskDone, Outcome: "notes"}, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		_, adm, err = Admit(next, BranchRequest{TaskID: id, Agent: "left", Instruction: "implement", Receipt: "outer"}, liveIn("outer"), now.Add(2*time.Minute))
		if err != nil || adm.Verdict != VerdictStart || adm.Task.Attempt != 1 || adm.Task.Status != domain.GoalTaskRunning {
			t.Fatalf("start %+v err %v", adm, err)
		}
	})
}

func TestAdmitFencing(t *testing.T) {
	now := timeDate()
	g := seed(t, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskRunning, Attempt: 2, Receipt: "new", DispatchKey: "k"})
	_, _, err := UpsertTask(g, domain.GoalTask{ID: "b", Status: domain.GoalTaskDone, Attempt: 1, Outcome: "late"}, now.Add(time.Minute))
	if !errors.Is(err, ErrStale) {
		t.Fatalf("stale err %v", err)
	}
	if g.Tasks[0].Status != domain.GoalTaskRunning || g.Tasks[0].Outcome != "" {
		t.Fatalf("mutated %+v", g.Tasks[0])
	}
	next, saved, err := UpsertTask(g, domain.GoalTask{ID: "b", Status: domain.GoalTaskDone, Attempt: 2, Outcome: "landed", Artifacts: []string{"/tmp/diff"}}, now.Add(time.Minute))
	if err != nil || saved.Status != domain.GoalTaskDone || saved.Attempt != 2 || saved.DispatchKey != "k" || saved.Receipt != "new" {
		t.Fatalf("settle %+v err %v", saved, err)
	}
	if next.Tasks[0].Outcome != "landed" {
		t.Fatalf("stored %+v", next.Tasks[0])
	}
	// An attempt of 0 does not fence and does not clear the stored attempt.
	next, saved, err = UpsertTask(next, domain.GoalTask{ID: "b", Activity: "note"}, now.Add(2*time.Minute))
	if err != nil || saved.Attempt != 2 || saved.Status != domain.GoalTaskDone {
		t.Fatalf("keep %+v err %v", saved, err)
	}
}

func TestMemoryAdmitPersistsOneStart(t *testing.T) {
	ctx := context.Background()
	book := NewMemory()
	book.now = func() time.Time { return timeDate() }
	opened, err := book.Open(ctx, "owner", "Payment", "Reliable client.", "add retries")
	if err != nil {
		t.Fatal(err)
	}
	adm, err := book.Admit(ctx, "owner", opened.ID, BranchRequest{
		Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "outer",
	}, liveIn("outer"))
	if err != nil || adm.Verdict != VerdictStart {
		t.Fatalf("start %+v err %v", adm, err)
	}
	again, err := book.Admit(ctx, "owner", opened.ID, BranchRequest{
		Title: "retries", Agent: "left", Instruction: "add retries", Receipt: "outer",
	}, liveIn("outer"))
	if err != nil || again.Verdict != VerdictAttach || again.Task.ID != adm.Task.ID {
		t.Fatalf("attach %+v err %v", again, err)
	}
	stored, err := book.Get(ctx, "owner", opened.ID)
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Attempt != 1 || stored.Tasks[0].Status != domain.GoalTaskRunning {
		t.Fatalf("stored %+v %v", stored.Tasks, err)
	}
}

func TestAdmitResolvesDependencyTitles(t *testing.T) {
	now := timeDate().Add(time.Hour)
	g := seed(t,
		domain.GoalTask{ID: "a", Title: "Research the API", Status: domain.GoalTaskDone, Attempt: 1},
		domain.GoalTask{ID: "Build", Title: "Ship", Status: domain.GoalTaskDone},
		domain.GoalTask{ID: "other", Title: "Build", Status: domain.GoalTaskDone},
	)
	next, adm, err := Admit(g, BranchRequest{
		Title: "Implement", Agent: "left", Instruction: "implement", Receipt: "outer",
		DependsOn: []domain.GoalTaskID{"Research   the API", "Build"},
	}, liveIn("outer"), now)
	if err != nil || adm.Verdict != VerdictStart || len(adm.Task.DependsOn) != 2 ||
		adm.Task.DependsOn[0] != "a" || adm.Task.DependsOn[1] != "Build" {
		t.Fatalf("start %+v err %v goal %+v", adm, err, next.Tasks)
	}
	waiting := seed(t, domain.GoalTask{
		ID: "a", Title: "Research the API", Status: domain.GoalTaskRunning, Receipt: "live", Attempt: 1,
	})
	_, waited, err := Admit(waiting, BranchRequest{
		Title: "Implement", Agent: "left", Instruction: "implement", Receipt: "outer",
		DependsOn: []domain.GoalTaskID{"research the api"},
	}, liveIn("live", "outer"), now)
	if err != nil || waited.Verdict != VerdictWait || len(waited.Blockers) != 1 || waited.Blockers[0] != "a" ||
		len(waited.Task.DependsOn) != 1 || waited.Task.DependsOn[0] != "a" {
		t.Fatalf("wait %+v err %v", waited, err)
	}
}
