package application

import (
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/llm"
	"orb.local/core/task"
)

func TestProjectRuntimeOrdersTasksWithoutMutatingTheCaller(t *testing.T) {
	older := time.Unix(10, 0)
	newer := time.Unix(20, 0)
	in := []task.Task{{ID: "old", CreatedAt: older}, {ID: "new", CreatedAt: newer}}
	got := ProjectRuntime(State{}, domain.Voice{Phase: domain.VoiceListening}, in, []llm.Profile{{ID: "deepseek"}, {ID: "local"}}, []string{"default", "work"})
	if got.Voice.Phase != domain.VoiceListening {
		t.Fatalf("voice %+v", got.Voice)
	}
	if len(got.Tasks) != 2 || got.Tasks[0].ID != "new" || got.Tasks[1].ID != "old" {
		t.Fatalf("tasks %+v", got.Tasks)
	}
	if in[0].ID != "old" {
		t.Fatal("reordered the caller's task slice")
	}
	if len(got.BrainProfiles) != 2 || got.BrainProfiles[0] != "deepseek" || got.BrainProfiles[1] != "local" {
		t.Fatalf("profiles %v", got.BrainProfiles)
	}
	if len(got.Libraries) != 2 || got.Libraries[0] != "default" || got.Libraries[1] != "work" {
		t.Fatalf("libraries %v", got.Libraries)
	}
}

func TestProjectRuntimeMergesProjectSessions(t *testing.T) {
	older := time.Unix(10, 0)
	newer := time.Unix(20, 0)
	legacy := []domain.Session{
		{ID: "legacy", Status: domain.SessionClosed, UpdatedAt: older},
		{ID: "working", Title: "Legacy title", Status: domain.SessionIdle, Unread: 2, CreatedAt: older},
	}
	binding := func(id string, role gateway.SessionRole) gateway.SessionBinding {
		return gateway.SessionBinding{AgentID: "agent", Owner: "local", Role: role,
			SessionInfo: gateway.SessionInfo{ID: id, RemoteID: "remote-" + id, Cwd: "/work", UpdatedAt: older}}
	}
	bindings := []gateway.SessionBinding{
		binding("working", gateway.Project), binding("waiting", gateway.Project), binding("failed", gateway.Project),
		binding("done", gateway.Project), binding("idle", gateway.Project), binding("coordinator", gateway.Coordinator),
	}
	bindings[0].Cwd = "/work/.orb/worktrees/check-abc"
	bindings[0].WorktreePath = bindings[0].Cwd
	bindings[0].WorktreeBranch = "orb/check-abc"
	receipts := []task.Task{
		{Sessions: []string{"working"}, Owner: "local", State: task.Completed, CreatedAt: older, UpdatedAt: newer.Add(time.Minute), Result: "Old result."},
		{Sessions: []string{"working"}, Owner: "local", State: task.Delegated, CreatedAt: newer, UpdatedAt: newer, Activity: "Running checks"},
		{Sessions: []string{"waiting"}, Owner: "local", State: task.Running, CreatedAt: newer, UpdatedAt: newer, Input: &task.InputRequest{ID: "ask", Question: "Which directory?"}},
		{Sessions: []string{"failed"}, Owner: "local", State: task.Failed, UpdatedAt: newer, Error: "The task failed."},
		{Sessions: []string{"done", "coordinator"}, Owner: "local", State: task.Completed, UpdatedAt: newer, Result: "Finished the work. More details follow."},
		{Sessions: []string{"idle"}, Owner: "another-owner", State: task.Failed, Error: "Private failure."},
	}
	got := ProjectRuntime(State{Sessions: legacy}, domain.Voice{}, receipts, nil, nil, bindings, bindings[:1]).Sessions
	if len(got) != 6 || got[0].UpdatedAt != newer {
		t.Fatalf("unexpected projected order or count: %+v", got)
	}
	byID := make(map[domain.SessionID]domain.Session)
	for _, session := range got {
		byID[session.ID] = session
	}
	if working := byID["working"]; working.Status != domain.SessionWorking || working.Activity != "Running checks" ||
		working.Title != "Legacy title" || working.Unread != 2 || working.CreatedAt != older ||
		working.AgentID != "agent" || working.RemoteID != "remote-working" || working.Cwd != bindings[0].Cwd ||
		working.WorktreePath != bindings[0].WorktreePath || working.WorktreeBranch != bindings[0].WorktreeBranch {
		t.Fatalf("working session: %+v", working)
	}
	if waiting := byID["waiting"]; waiting.Status != domain.SessionWaiting || waiting.Activity != "Which directory?" {
		t.Fatalf("waiting session: %+v", waiting)
	}
	if failed := byID["failed"]; failed.Status != domain.SessionFailed || failed.Problem != "The task failed." {
		t.Fatalf("failed session: %+v", failed)
	}
	if done := byID["done"]; done.Status != domain.SessionIdle || done.Summary != "Finished the work." {
		t.Fatalf("completed session: %+v", done)
	}
	if idle := byID["idle"]; idle.Status != domain.SessionIdle || idle.WorktreePath != "" || idle.WorktreeBranch != "" ||
		byID["coordinator"].ID != "" || byID["legacy"].Status != domain.SessionClosed || byID["legacy"].UpdatedAt != older {
		t.Fatalf("idle, coordinator or legacy session changed unexpectedly: %+v", got)
	}
	if legacy[1].Status != domain.SessionIdle || legacy[1].AgentID != "" {
		t.Fatalf("mutated legacy input: %+v", legacy)
	}
}

func TestArchivedProjectStaysClosedAfterReceiptUpdates(t *testing.T) {
	binding := gateway.SessionBinding{Role: gateway.Project, Owner: "local", Archived: true,
		SessionInfo: gateway.SessionInfo{ID: "archived", Cwd: "/work/.orb/worktrees/old-abc",
			WorktreePath: "/work/.orb/worktrees/old-abc", WorktreeBranch: "orb/old-abc"}}
	receipt := task.Task{Sessions: []string{binding.ID}, Owner: binding.Owner, State: task.Completed, Result: "Work finished."}
	got := ProjectRuntime(State{}, domain.Voice{}, []task.Task{receipt}, nil, nil, []gateway.SessionBinding{binding}).Sessions
	if len(got) != 1 || got[0].Status != domain.SessionClosed || got[0].Summary != receipt.Result || got[0].WorktreePath != binding.WorktreePath {
		t.Fatalf("archived project = %+v", got)
	}
}
