package goal

import (
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestTaskStatusOfSession(t *testing.T) {
	cases := []struct {
		in   domain.SessionStatus
		want domain.GoalTaskStatus
		ok   bool
	}{
		{domain.SessionWaiting, domain.GoalTaskNeedsYou, true},
		{domain.SessionWaitingExternal, domain.GoalTaskWaitingExternal, true},
		{domain.SessionWorking, domain.GoalTaskRunning, true},
		{domain.SessionStarting, domain.GoalTaskRunning, true},
		{domain.SessionFailed, domain.GoalTaskFailed, true},
		{domain.SessionIdle, "", false},
		{domain.SessionClosed, "", false},
	}
	for _, tc := range cases {
		got, ok := TaskStatusOfSession(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s → %s ok=%v, want %s ok=%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestOpenAttachAndStatusDerivation(t *testing.T) {
	now := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	g, err := Open("goal-1", " Ship the fix ", " The checkout should build. ", "make it build", now)
	if err != nil {
		t.Fatal(err)
	}
	if g.Status != domain.GoalActive || len(g.Requests) != 1 || g.Requests[0].Text != "make it build" {
		t.Fatalf("opened %+v", g)
	}
	g, saved, err := UpsertTask(g, domain.GoalTask{Title: "Compile", Status: domain.GoalTaskRunning}, now)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || g.Status != domain.GoalActive {
		t.Fatalf("running branch left status %s id %s", g.Status, saved.ID)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{
		ID: saved.ID, Status: domain.GoalTaskNeedsYou, Activity: "Grant the sandbox\nmore",
	}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if g.Status != domain.GoalNeedsYou || g.Tasks[0].Activity != "Grant the sandbox" {
		t.Fatalf("needs-you: %+v", g)
	}
	g, err = Attach(g, domain.GoalRequest{Text: "also run the tests", TaskID: "task-runtime"}, now.Add(2*time.Minute))
	if err != nil || len(g.Requests) != 2 || g.Requests[1].TaskID != "task-runtime" {
		t.Fatalf("attach %+v %v", g.Requests, err)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: saved.ID, Status: domain.GoalTaskFailed, Outcome: "the build failed"}, now.Add(3*time.Minute))
	if err != nil || g.Status != domain.GoalNeedsYou {
		t.Fatalf("failed branch status %s %v", g.Status, err)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: saved.ID, Status: domain.GoalTaskDone, Outcome: "tests passed", Artifacts: []string{"/tmp/log"}}, now.Add(4*time.Minute))
	if err != nil || g.Status != domain.GoalCompleted || g.Tasks[0].Activity != "" {
		t.Fatalf("done: status %s activity %q err %v", g.Status, g.Tasks[0].Activity, err)
	}
}

func TestMergeMovesRequestsAndBranchesThenArchivesSources(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	dst, err := Open("keep", "Release", "Ship the release.", "cut the release", now)
	if err != nil {
		t.Fatal(err)
	}
	dst, _, err = UpsertTask(dst, domain.GoalTask{ID: "branch-keep", Title: "Tag", Status: domain.GoalTaskRunning}, now)
	if err != nil {
		t.Fatal(err)
	}
	src, err := Open("drop", "Release again", "Same release.", "tag it", now)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err = UpsertTask(src, domain.GoalTask{
		ID: "branch-drop", Title: "Notes", Status: domain.GoalTaskDone, SessionID: "sess-1", Outcome: "notes written",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	src.TriggerIDs = []domain.TriggerID{"ci"}
	other, err := Open("other", "Docs", "Write the notes.", "draft notes", now)
	if err != nil {
		t.Fatal(err)
	}
	merged, archived, err := Merge(dst, []domain.Goal{src, other}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if merged.Status != domain.GoalActive || len(merged.Tasks) != 2 || len(merged.Requests) != 3 {
		t.Fatalf("merged %+v", merged)
	}
	if merged.Tasks[1].GoalID != "keep" || merged.Tasks[1].ID != "branch-drop" || len(merged.SessionIDs) != 1 || merged.SessionIDs[0] != "sess-1" {
		t.Fatalf("moved branch %+v sessions %v", merged.Tasks[1], merged.SessionIDs)
	}
	if len(merged.TriggerIDs) != 1 || merged.TriggerIDs[0] != "ci" {
		t.Fatalf("triggers %v", merged.TriggerIDs)
	}
	if len(archived) != 2 || !UserArchived(archived[0]) || len(archived[0].Tasks) != 0 || len(archived[0].Requests) != 0 {
		t.Fatalf("archived %+v", archived)
	}
	if _, _, err := UpsertTask(archived[0], domain.GoalTask{Title: "More"}, now); err == nil {
		t.Fatal("archived source accepted a branch")
	}
	if _, _, err := Merge(dst, []domain.Goal{dst}, now); err == nil {
		t.Fatal("merged a goal into itself")
	}
}

func TestApplyAndClaimSession(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	g, err := Open("goal", "Fix the race", "The retry flakes.", "fix it", now)
	if err != nil {
		t.Fatal(err)
	}
	g, branch, err := UpsertTask(g, domain.GoalTask{
		Title: "Reproduce", Status: domain.GoalTaskRunning, AgentID: "claude",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := ClaimSession(g, "claude", domain.Session{ID: "sess-9", Status: domain.SessionWaiting, Activity: "Allow the write"}, now)
	if !ok || g.Tasks[0].SessionID != "sess-9" || g.Tasks[0].Status != domain.GoalTaskNeedsYou || g.Status != domain.GoalNeedsYou {
		t.Fatalf("claim %+v ok %v", g.Tasks, ok)
	}
	g, ok = ApplySession(g, domain.Session{ID: "sess-9", Status: domain.SessionWaitingExternal, Activity: "Waiting on CI"}, now)
	if !ok || g.Tasks[0].Status != domain.GoalTaskWaitingExternal || g.Status != domain.GoalWaitingExternal {
		t.Fatalf("external %+v", g)
	}
	g, ok = ApplySession(g, domain.Session{ID: "sess-9", Status: domain.SessionWorking, Activity: "Running the suite"}, now)
	if !ok || g.Tasks[0].Status != domain.GoalTaskRunning || g.Status != domain.GoalActive {
		t.Fatalf("working %+v", g)
	}
	g, ok = ApplySession(g, domain.Session{ID: "sess-9", Status: domain.SessionFailed, Problem: "the suite failed"}, now)
	if !ok || g.Tasks[0].Status != domain.GoalTaskFailed || g.Tasks[0].Outcome != "the suite failed" || g.Status != domain.GoalNeedsYou {
		t.Fatalf("failed %+v", g.Tasks[0])
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: branch.ID, Status: domain.GoalTaskDone, Outcome: "fixed"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok = ApplySession(g, domain.Session{ID: "sess-9", Status: domain.SessionWorking, Activity: "again"}, now); ok {
		t.Fatal("a finished branch followed a later session status")
	}
	if g.Tasks[0].ID != branch.ID {
		t.Fatalf("id changed %s → %s", branch.ID, g.Tasks[0].ID)
	}
}

func TestUpsertRejectsAMissingParent(t *testing.T) {
	now := time.Now().UTC()
	g, err := Open("goal", "Title", "Brief.", "request", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := UpsertTask(g, domain.GoalTask{Title: "Child", ParentID: "missing"}, now); err == nil {
		t.Fatal("accepted a missing parent")
	}
}
