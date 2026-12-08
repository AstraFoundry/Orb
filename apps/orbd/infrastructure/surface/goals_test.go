package surface

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/goal"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
)

func TestGoalBookRoundTripStatusAndIndex(t *testing.T) {
	when := time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC)
	dir := t.TempDir()
	surfaces, err := NewStore(filepath.Join(dir, "surfaces"), StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	book := NewGoalBook(surfaces, db.ContextIndex())
	book.Now = func() time.Time { return when }
	updates, stop := surfaces.subscribe()
	defer stop()

	opened, err := book.Open(context.Background(), "local", "Stop the flake", "The payment retry flakes under load.", "Stop the flaky payment retry")
	if err != nil {
		t.Fatal(err)
	}
	waitUpdate(t, updates, "document")
	xml, err := os.ReadFile(filepath.Join(dir, "surfaces", "goals", string(opened.ID), "goal.xml"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := contract.Parse(xml)
	if err != nil {
		t.Fatal(err)
	}
	if issues := contract.Validate(doc, contract.ValidateOptions{}); len(issues) != 0 {
		t.Fatalf("goal.xml: %+v\n%s", issues, xml)
	}
	if blockText(doc, "headline") != "Stop the flake" || blockText(doc, "why") != "The payment retry flakes under load." {
		t.Fatalf("document text: %s", xml)
	}

	saved, err := book.UpsertTask(context.Background(), "local", domain.GoalTask{
		ID: "branch-1", GoalID: opened.ID, Title: "Fix retry", Status: domain.GoalTaskNeedsYou,
		Activity: "Grant the sandbox", AgentID: "claude", SessionID: "sess-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != "branch-1" {
		t.Fatalf("saved %+v", saved)
	}
	sawState := false
	deadline := time.After(2 * time.Second)
	for !sawState {
		select {
		case update := <-updates:
			if update.Type == "state" && update.ID == string(opened.ID) {
				sawState = true
			}
		case <-deadline:
			t.Fatal("task change did not publish a state update")
		}
	}

	detail, err := surfaces.Detail(Target{Kind: contract.Goal, ID: string(opened.ID)})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(detail.Tasks)
	if err != nil {
		t.Fatal(err)
	}
	want := GoalTasksState{
		Tasks: []domain.GoalTask{{
			ID: "branch-1", GoalID: opened.ID, Title: "Fix retry", Status: domain.GoalTaskNeedsYou,
			Activity: "Grant the sandbox", AgentID: "claude", SessionID: "sess-1",
			CreatedAt: when, UpdatedAt: when,
		}},
		Requests: []domain.GoalRequest{{Text: "Stop the flaky payment retry", At: when}},
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != string(wantJSON) {
		t.Fatalf("tasks JSON\n got %s\nwant %s", encoded, wantJSON)
	}
	listed, err := surfaces.List(contract.Goal)
	if err != nil || len(listed) != 1 || listed[0].Status != domain.GoalNeedsYou {
		t.Fatalf("summary %+v %v", listed, err)
	}
	sessions, err := os.ReadFile(filepath.Join(dir, "surfaces", "goals", string(opened.ID), ".state", "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(sessions) != `{"sessionIds":["sess-1"]}` && string(sessions) != "{\"sessionIds\":[\"sess-1\"]}\n" {
		var decoded GoalSessions
		if err := json.Unmarshal(sessions, &decoded); err != nil || len(decoded.SessionIDs) != 1 || decoded.SessionIDs[0] != "sess-1" {
			t.Fatalf("sessions.json %s", sessions)
		}
	}

	if err := book.ApplySession(context.Background(), "local", domain.Session{
		ID: "sess-1", Status: domain.SessionWaitingExternal, Activity: "Waiting on CI",
	}); err != nil {
		t.Fatal(err)
	}
	if err := book.ApplySession(context.Background(), "local", domain.Session{
		ID: "sess-1", Status: domain.SessionWorking, Activity: "Running the suite",
	}); err != nil {
		t.Fatal(err)
	}
	if err := book.ApplySession(context.Background(), "local", domain.Session{
		ID: "sess-1", Status: domain.SessionFailed, Problem: "the suite failed",
	}); err != nil {
		t.Fatal(err)
	}
	failed, err := book.Get(context.Background(), "local", opened.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != domain.GoalNeedsYou || failed.Tasks[0].Status != domain.GoalTaskFailed || failed.Tasks[0].Outcome != "the suite failed" {
		t.Fatalf("failed branch %+v status %s", failed.Tasks[0], failed.Status)
	}

	book.Session = func(id domain.SessionID) (domain.Session, bool) {
		if id == "sess-1" {
			return domain.Session{ID: id, Status: domain.SessionWaitingExternal, Activity: "CI is running"}, true
		}
		return domain.Session{}, false
	}
	if _, err := book.UpsertTask(context.Background(), "local", domain.GoalTask{
		ID: "branch-1", GoalID: opened.ID, Status: domain.GoalTaskRunning, SessionID: "sess-1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := book.ObserveTask(context.Background(), "local", task.Event{Task: task.Task{
		State: task.Delegated, Sessions: []string{"sess-1"}, Activity: "Editing retry.go",
	}}); err != nil {
		t.Fatal(err)
	}
	external, err := book.Get(context.Background(), "local", opened.ID)
	if err != nil || external.Tasks[0].Status != domain.GoalTaskWaitingExternal || external.Status != domain.GoalWaitingExternal {
		t.Fatalf("external %+v %v", external.Tasks, err)
	}
	if err := book.ObserveTask(context.Background(), "local", task.Event{Task: task.Task{
		State: task.Delegated, Sessions: []string{"sess-1"}, Activity: "Editing retry.go",
		Permission: &task.Permission{Title: "Allow the write"},
	}}); err != nil {
		t.Fatal(err)
	}
	waiting, err := book.Get(context.Background(), "local", opened.ID)
	if err != nil || waiting.Tasks[0].Status != domain.GoalTaskNeedsYou || waiting.Tasks[0].Activity != "Allow the write" {
		t.Fatalf("permission %+v %v", waiting.Tasks, err)
	}

	hits, err := db.ContextIndex().Search(context.Background(), contextindex.Query{Text: "suite failed", GoalID: string(opened.ID)})
	if err != nil || len(hits) == 0 || hits[0].Record.Evidence.GoalID != string(opened.ID) || hits[0].Record.Title != "Fix retry" {
		t.Fatalf("index %+v %v", hits, err)
	}

	other, err := book.Open(context.Background(), "local", "Same flake", "Duplicate of the retry work.", "again")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(context.Background(), "local", domain.GoalTask{
		ID: "branch-2", GoalID: other.ID, Title: "Notes", Status: domain.GoalTaskDone, Outcome: "notes written",
	}); err != nil {
		t.Fatal(err)
	}
	merged, err := book.Merge(context.Background(), "local", opened.ID, []domain.GoalID{other.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.Tasks) != 2 || len(merged.Requests) != 2 {
		t.Fatalf("merged %+v", merged)
	}
	archived, err := book.Get(context.Background(), "local", other.ID)
	if err != nil || archived.Status != domain.GoalArchived || len(archived.Tasks) != 0 {
		t.Fatalf("archived %+v %v", archived, err)
	}
	if _, err := book.UpsertTask(context.Background(), "local", domain.GoalTask{GoalID: other.ID, Title: "More"}); err == nil {
		t.Fatal("archived goal accepted a branch")
	}
}

func TestConcurrentAdmitStartsOnce(t *testing.T) {
	dir := t.TempDir()
	surfaces, err := NewStore(filepath.Join(dir, "surfaces"), StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	book := NewGoalBook(surfaces, nil)
	opened, err := book.Open(context.Background(), "local", "Payment", "Make the client reliable.", "add retries")
	if err != nil {
		t.Fatal(err)
	}
	req := goal.BranchRequest{Title: "Retries", Agent: "left", Instruction: "add retries", Receipt: "outer"}
	live := func(string) bool { return true }
	var starts atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			adm, err := book.Admit(context.Background(), "local", opened.ID, req, live)
			if err != nil {
				errs <- err
				return
			}
			if adm.Verdict == goal.VerdictStart {
				starts.Add(1)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if starts.Load() != 1 {
		t.Fatalf("starts = %d, want 1", starts.Load())
	}
	stored, err := book.Get(context.Background(), "local", opened.ID)
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Attempt != 1 || stored.Tasks[0].Status != domain.GoalTaskRunning {
		t.Fatalf("stored %+v %v", stored.Tasks, err)
	}
}

func TestGoalBookListsRecentCompletedGoals(t *testing.T) {
	when := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	surfaces, err := NewStore(filepath.Join(dir, "surfaces"), StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	book := NewGoalBook(surfaces, nil)
	book.Now = func() time.Time { return when }
	ctx := context.Background()
	done, err := book.Open(ctx, "local", "Ship it", "The release.", "ship the release")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "local", domain.GoalTask{
		ID: "ship", GoalID: done.ID, Title: "Cut the release", Status: domain.GoalTaskDone, Outcome: "shipped",
	}); err != nil {
		t.Fatal(err)
	}
	running, err := book.Open(ctx, "local", "Still going", "In flight.", "keep going")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "local", domain.GoalTask{
		ID: "keep", GoalID: running.ID, Title: "Keep", Status: domain.GoalTaskRunning,
	}); err != nil {
		t.Fatal(err)
	}
	other, err := book.Open(ctx, "other", "Someone else", "Not ours.", "theirs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "other", domain.GoalTask{
		ID: "else", GoalID: other.ID, Title: "Else", Status: domain.GoalTaskDone, Outcome: "done",
	}); err != nil {
		t.Fatal(err)
	}
	active, err := book.ListActive(ctx, "local")
	if err != nil || len(active) != 1 || active[0].ID != running.ID {
		t.Fatalf("active %+v %v", active, err)
	}
	recent, err := book.ListRecent(ctx, "local", when.Add(-24*time.Hour))
	if err != nil || len(recent) != 1 || recent[0].ID != done.ID || recent[0].Status != domain.GoalCompleted ||
		len(recent[0].Tasks) != 1 || recent[0].Tasks[0].Outcome != "shipped" {
		t.Fatalf("recent %+v %v", recent, err)
	}
	if err := book.Attach(ctx, "local", done.ID, domain.GoalRequest{Text: "ship it again"}); err != nil {
		t.Fatal(err)
	}
	got, err := book.Get(ctx, "local", done.ID)
	if err != nil || got.Status != domain.GoalCompleted {
		t.Fatalf("attached %+v %v", got.Status, err)
	}
	drop, err := book.Open(ctx, "local", "Duplicate", "Same work.", "again")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(ctx, "local", domain.GoalTask{
		ID: "drop", GoalID: drop.ID, Title: "Notes", Status: domain.GoalTaskDone, Outcome: "notes",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := book.Merge(ctx, "local", running.ID, []domain.GoalID{drop.ID}); err != nil {
		t.Fatal(err)
	}
	recent, err = book.ListRecent(ctx, "local", when.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range recent {
		if g.ID == drop.ID {
			t.Fatal("user-archived goal was listed")
		}
	}
}

func waitUpdate(t *testing.T, updates <-chan Update, kind string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case update := <-updates:
			if update.Type == kind {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s update", kind)
		}
	}
}
