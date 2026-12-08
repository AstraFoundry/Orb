package goal

import (
	"context"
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

func TestAttachLeavesACompletedGoalCompleted(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	g, err := Open("g", "Payment", "Reliable client.", "add retries", now)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err = UpsertTask(g, domain.GoalTask{ID: "b", Title: "Retries", Status: domain.GoalTaskDone, Outcome: "landed"}, now)
	if err != nil || g.Status != domain.GoalCompleted {
		t.Fatalf("completed %s %v", g.Status, err)
	}
	g, err = Attach(g, domain.GoalRequest{Text: "do that again"}, now.Add(time.Minute))
	if err != nil || g.Status != domain.GoalCompleted || len(g.Requests) != 2 {
		t.Fatalf("attach status %s requests %d %v", g.Status, len(g.Requests), err)
	}
	replayed, adm, err := Admit(g, BranchRequest{
		Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "outer",
	}, func(string) bool { return false }, now.Add(2*time.Minute))
	if err != nil || adm.Verdict != VerdictReplay || replayed.Status != domain.GoalCompleted {
		t.Fatalf("replay %+v status %s %v", adm, replayed.Status, err)
	}
	started, adm, err := Admit(g, BranchRequest{
		Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "outer", Rerun: true,
	}, func(string) bool { return true }, now.Add(3*time.Minute))
	if err != nil || adm.Verdict != VerdictStart || started.Status != domain.GoalActive {
		t.Fatalf("start %+v status %s %v", adm, started.Status, err)
	}
}

func TestListRecentReturnsSettledGoals(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clock := start
	m.now = func() time.Time { return clock }
	openDone := func(owner, title string, at time.Time) domain.Goal {
		t.Helper()
		clock = at
		g, err := m.Open(ctx, owner, title, "Brief.", "please")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.UpsertTask(ctx, owner, domain.GoalTask{
			GoalID: g.ID, Title: "Branch", Status: domain.GoalTaskDone, Outcome: "done",
		}); err != nil {
			t.Fatal(err)
		}
		return g
	}
	old := openDone("owner", "Old", start.Add(-48*time.Hour))
	first := openDone("owner", "First", start)
	openDone("owner", "Second", start.Add(time.Hour))
	openDone("owner", "Third", start.Add(2*time.Hour))
	openDone("owner", "Fourth", start.Add(3*time.Hour))
	fifth := openDone("owner", "Fifth", start.Add(4*time.Hour))
	openDone("else", "Else", start.Add(4*time.Hour))

	clock = start.Add(4 * time.Hour)
	broken, err := m.Open(ctx, "owner", "Broken", "Brief.", "please")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpsertTask(ctx, "owner", domain.GoalTask{
		GoalID: broken.ID, Title: "Branch", Status: domain.GoalTaskFailed, Outcome: "nope",
	}); err != nil {
		t.Fatal(err)
	}
	waiting, err := m.Open(ctx, "owner", "Waiting", "Brief.", "please")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpsertTask(ctx, "owner", domain.GoalTask{
		GoalID: waiting.ID, Title: "Branch", Status: domain.GoalTaskNeedsYou,
	}); err != nil {
		t.Fatal(err)
	}
	running, err := m.Open(ctx, "owner", "Running", "Brief.", "please")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpsertTask(ctx, "owner", domain.GoalTask{
		GoalID: running.ID, Title: "Branch", Status: domain.GoalTaskRunning,
	}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	muted := m.goals["owner"][fifth.ID]
	muted.Muted = true
	m.goals["owner"][fifth.ID] = muted
	m.mu.Unlock()

	since := start.Add(4 * time.Hour).Add(-24 * time.Hour)
	recent, err := m.ListRecent(ctx, "owner", since)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, g := range recent {
		titles = append(titles, g.Title)
		if g.ID == old.ID || g.ID == fifth.ID {
			t.Fatalf("hidden goal listed: %s", g.Title)
		}
	}
	want := []string{"Broken", "Fourth", "Third", "Second", "First"}
	if len(titles) != len(want) {
		t.Fatalf("titles %v", titles)
	}
	for i := range want {
		if titles[i] != want[i] {
			t.Fatalf("titles %v", titles)
		}
	}
	if recent[len(recent)-1].ID != first.ID || recent[len(recent)-1].Status != domain.GoalCompleted ||
		len(recent[len(recent)-1].Tasks) != 1 || recent[len(recent)-1].Tasks[0].Outcome != "done" {
		t.Fatalf("first %+v", recent[len(recent)-1])
	}
	active, err := m.ListActive(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	activeTitles := map[string]bool{}
	for _, g := range active {
		activeTitles[g.Title] = true
	}
	if !activeTitles["Broken"] || !activeTitles["Waiting"] || !activeTitles["Running"] || activeTitles["First"] || activeTitles["Fifth"] {
		t.Fatalf("active %+v", activeTitles)
	}

	clock = start.Add(4 * time.Hour)
	drop := openDone("owner", "Drop", clock)
	keep, err := m.Open(ctx, "owner", "Keep", "Brief.", "please")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Merge(ctx, "owner", keep.ID, []domain.GoalID{drop.ID}); err != nil {
		t.Fatal(err)
	}
	recent, err = m.ListRecent(ctx, "owner", since)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range recent {
		if g.ID == drop.ID {
			t.Fatal("user-archived goal was listed")
		}
	}
}
