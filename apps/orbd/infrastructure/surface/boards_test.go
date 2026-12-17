package surface

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/goal"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
)

func boardFixture(t *testing.T) (*Store, *store.Store, *GoalBook, Target) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := testStore(t, filepath.Join(dir, "surfaces"), StoreOptions{Journal: db})
	book := NewGoalBook(s, nil)
	g, err := book.OpenRequest(t.Context(), "local", "Ship", "Pass three builds", domain.GoalRequest{Text: "Ship", TaskID: "r1", Conversation: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, book, Target{Kind: contract.Goal, ID: string(g.ID)}
}

func TestBoardReceiptRecovery(t *testing.T) {
	s, db, book, target := boardFixture(t)
	id := domain.GoalID(target.ID)
	branch := domain.GoalTask{ID: "checks", GoalID: id, Receipt: "r1", Status: domain.GoalTaskDone, Title: "Run tests", Outcome: "Checks passed"}
	if _, err := book.UpsertTask(t.Context(), "local", branch); err != nil {
		t.Fatal(err)
	}
	if err := s.SetArchived(target, true); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("complete report\n", 333)
	result := task.Task{ID: "r1", State: task.Completed, Result: text + "token=private-test-value", Owner: "local", UpdatedAt: time.Now()}
	if err := db.SaveTask(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	// Crash between the task checkpoint and its observer. Reconcile twice.
	again := testStore(t, s.dataDir, StoreOptions{Journal: db})
	var revision int64
	for range 2 {
		if err := again.ReconcileBoards(t.Context()); err != nil {
			t.Fatal(err)
		}
		d, err := again.Detail(target)
		if err != nil || d.Board == nil || d.Board.LastSuccess != "r1" || d.Status != domain.GoalArchived || len(d.Results) != 1 || d.Results[0].Body != text+"[redacted]" {
			t.Fatalf("lost archived result: %v, board %+v", err, d.Board)
		}
		if revision != 0 && d.Board.Revision != revision {
			t.Fatal("recovery created another revision")
		}
		revision = d.Board.Revision
		if err := again.ProjectReceipt("local", "r1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetArchived(target, false); err != nil {
		t.Fatal(err)
	}
	head, err := s.Board(target, 0)
	if err != nil {
		t.Fatal(err)
	}
	if head.State != "completed" {
		t.Fatalf("unarchiving replayed work: %s", head.State)
	}
	if _, err := s.ChangeBoard(target, goal.Change{Op: "reopen", RequestID: "resume-work", Base: head.Revision}); err != nil {
		t.Fatal(err)
	}
	if err := book.Attach(t.Context(), "local", id, domain.GoalRequest{TaskID: "r2", Text: "Try again"}); err != nil {
		t.Fatal(err)
	}
	result = task.Task{ID: "r2", State: task.Failed, Error: "Check failed.", Owner: "local", UpdatedAt: result.UpdatedAt.Add(time.Second)}
	if err := db.SaveTask(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	if err := book.ObserveTask(t.Context(), "local", task.Event{Kind: "result", Task: result}); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail(target)
	if err != nil || d.Board.LastSuccess != "r1" || d.Board.LastResult != "r2" || len(d.Results) != 2 {
		t.Fatalf("failed retry replaced prior success: %v %+v", err, d.Board)
	}
	if posts, err := s.List(contract.Post); err != nil || len(posts) != 0 {
		t.Fatalf("projection published a post: %v %v", posts, err)
	}
}

func TestActivityReplayDoesNotCheckpointBoard(t *testing.T) {
	s, _, book, target := boardFixture(t)
	id := domain.GoalID(target.ID)
	if _, err := book.UpsertTask(t.Context(), "local", domain.GoalTask{
		ID: "checks", GoalID: id, Title: "Run tests", Status: domain.GoalTaskRunning, SessionID: "sess-1",
	}); err != nil {
		t.Fatal(err)
	}
	head, err := s.Board(target, 0)
	if err != nil {
		t.Fatal(err)
	}
	rev := head.Revision
	for _, activity := range []string{"Find", "", "Find `CLAUDE.md`"} {
		if err := book.ApplySession(t.Context(), "local", domain.Session{
			ID: "sess-1", Status: domain.SessionWorking, Activity: activity,
		}); err != nil {
			t.Fatal(err)
		}
		next, err := s.Board(target, 0)
		if err != nil {
			t.Fatal(err)
		}
		if next.Revision != rev {
			t.Fatalf("activity %q created revision %d -> %d", activity, rev, next.Revision)
		}
	}
	detail, err := s.Detail(target)
	if err != nil || detail.Tasks == nil || len(detail.Tasks.Tasks) != 1 || detail.Tasks.Tasks[0].Activity != "Find `CLAUDE.md`" {
		t.Fatalf("live activity not stored: %+v %v", detail.Tasks, err)
	}
	if _, err := book.UpsertTask(t.Context(), "local", domain.GoalTask{
		ID: "checks", GoalID: id, Status: domain.GoalTaskDone, Outcome: "Checks passed",
	}); err != nil {
		t.Fatal(err)
	}
	done, err := s.Board(target, 0)
	if err != nil || done.Revision != rev+1 || len(done.Cards) != 1 || done.Cards[0].Lane != goal.Done {
		t.Fatalf("status change did not checkpoint: %+v %v", done, err)
	}
}

func TestBoardHTTPConflictAndStableDiscussion(t *testing.T) {
	s, _, _, target := boardFixture(t)
	srv := &Server{Store: s, Token: "test"}
	path := "/surface/goals/" + target.ID
	change := func(cmd goal.Change, status int) goal.Board {
		raw, _ := json.Marshal(cmd)
		out := serve(srv, "POST", path+"/board/changes", string(raw), "test")
		if out.Code != status {
			t.Errorf("command %s got %d: %s", cmd.Op, out.Code, out.Body)
		}
		var b goal.Board
		if status == 200 || status == 409 {
			if err := json.Unmarshal(out.Body.Bytes(), &b); err != nil {
				t.Error(err)
			}
		}
		return b
	}
	add := goal.Change{Op: "add", RequestID: "create", Base: 1, CardID: "manual-a", Value: "Review"}
	b := change(add, 200)
	if b.Revision != 2 || len(b.Cards) != 1 || change(add, 200).Revision != 2 {
		t.Fatal("create must be idempotent")
	}
	if err := s.SetDeleted(target, true); !errors.Is(err, contract.ErrConflict) {
		t.Fatal("removed a live card")
	}
	var wg sync.WaitGroup
	for i, op := range []string{"title", "next"} {
		wg.Go(func() {
			change(goal.Change{RequestID: fmt.Sprintf("edit%d", i), Op: op, CardID: add.CardID, Base: 2, Value: "Reviewed"}, 200)
		})
	}
	wg.Wait()
	conflict := change(goal.Change{RequestID: "stale", Op: "title", CardID: add.CardID, Base: 2, Value: "Lost"}, 409)
	if conflict.Revision != 4 || conflict.Cards[0].Note != "Reviewed" || conflict.Cards[0].Title != "Reviewed" {
		t.Fatal("disjoint edits lost")
	}
	msg := `{"text":"Check the logs","requestId":"a","cardId":"manual-a","anchorRevision":2}`
	for _, status := range []int{201, 200} {
		if out := serve(srv, "POST", path+"/comments", msg, "test"); out.Code != status {
			t.Fatal(out.Code, out.Body)
		}
	}
	mcp := &MCPServer{Store: s, AgentID: "agent"}
	if _, err := mcp.comment(t.Context(), mcpArguments{Target: target, Text: "Attached.", ParentID: "human-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mcp.comment(t.Context(), mcpArguments{Target: target, Text: "Double check.", CardID: add.CardID}); err != nil {
		t.Fatal(err)
	}
	done := change(goal.Change{RequestID: "move", Op: "move", CardID: add.CardID, Value: "done", Base: 4}, 200)
	change(goal.Change{RequestID: "again", Op: "move", CardID: add.CardID, Value: "in-progress", Base: done.Revision}, 200)
	d, err := s.Detail(target)
	if err != nil || len(d.Comments.Threads) != 2 || len(d.Comments.Threads[0].Comments) != 2 || d.Comments.Threads[0].Quote != "Review" || d.Comments.Threads[1].CardID != add.CardID {
		t.Fatalf("lost anchors %+v, %v", d.Comments, err)
	}
	restored := change(goal.Change{Op: "restore", RequestID: "restore", Base: d.Board.Revision, Historical: 2}, 200)
	if restored.Cards[0].Title != "Review" || restored.Cards[0].Lane != goal.InProgress || restored.Revision <= d.Board.Revision {
		t.Fatal("restore replayed execution")
	}
}

func TestBoardFamilyAndGate(t *testing.T) {
	s, _, book, root := boardFixture(t)
	g, err := book.Open(t.Context(), "local", "Child", "Examine", "Look")
	if err != nil {
		t.Fatal(err)
	}
	child := Target{Kind: contract.Goal, ID: string(g.ID)}
	if _, err = s.ChangeBoard(child, goal.Change{RequestID: "attach", Op: "parent", Value: root.ID, Base: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ChangeBoard(root, goal.Change{RequestID: "cycle", Op: "parent", Value: child.ID, Base: 1}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatal("cycle accepted")
	}
	if err = s.SetDeleted(root, true); !errors.Is(err, contract.ErrConflict) {
		t.Fatal("orphaned child")
	}
	if _, err = s.ChangeBoard(root, goal.Change{RequestID: "pause", Op: "pause", Base: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err = book.Admit(t.Context(), "local", domain.GoalID(root.ID), goal.BranchRequest{}, nil); !errors.Is(err, goal.ErrArchived) {
		t.Fatalf("paused goal accepted new dispatch: %v", err)
	}
	if _, err = s.ChangeBoard(root, goal.Change{RequestID: "drop", Op: "retire", Base: 2}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatal("implicit subtree operation")
	}
	if _, err = s.ChangeBoard(root, goal.Change{RequestID: "retire", Op: "retire", Base: 2, Subtree: true}); err != nil {
		t.Fatal(err)
	}
	b, err := s.Board(child, 0)
	if err != nil || b.State != "retired" {
		t.Fatal("child still active")
	}
	if _, err = s.ChangeBoard(child, goal.Change{RequestID: "open", Op: "reopen", Base: b.Revision, Subtree: true}); err != nil {
		t.Fatal(err)
	}
	b, err = s.Board(root, 0)
	if err != nil || b.State != "active" {
		t.Fatal("ancestor not reopened")
	}
}

func TestRetrySavedDiscussionDoesNotEscalate(t *testing.T) {
	s, _, _, target := boardFixture(t)
	calls := 0
	srv := &Server{Store: s, Token: "key", OnReply: func(_ context.Context, _ Target, _, _ string) error {
		calls++
		if calls == 1 {
			return errors.New("offline")
		}
		return nil
	}}
	body := `{"text":"Explain this","requestId":"same"}`
	for i, want := range []int{502, 200, 200, 409} {
		if i == 3 {
			body = `{"text":"Explain this","requestId":"same","delegate":true}`
		}
		out := serve(srv, "POST", "/surface/goals/"+target.ID+"/comments", body, "key")
		if out.Code != want {
			t.Fatalf("retry %d: %d, %s", i, out.Code, out.Body)
		}
	}
	d, err := s.Detail(target)
	if err != nil || calls != 2 || d.Comments.Snapshot != 1 {
		t.Fatal("unexpected replay", err, calls, d.Comments.Snapshot)
	}
}

func TestPlanChangeInDiscussionHasOneDiffAndNoDispatch(t *testing.T) {
	s, _, _, target := boardFixture(t)
	_, err := s.ChangeBoard(target, goal.Change{Op: "add", RequestID: "add", Base: 1, CardID: "manual-a", Value: "Check the logs"})
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: s, Token: "test", OnReply: func(context.Context, Target, string, string) error { t.Fatal("plan change dispatched"); return nil }}
	change := func(id, text string, want int) {
		body := fmt.Sprintf(`{"requestId":%q,"text":%q,"setNext":true,"anchorRevision":2,"cardId":"manual-a"}`, id, text)
		out := serve(srv, "POST", "/surface/goals/"+target.ID+"/comments", body, "test")
		if out.Code != want {
			t.Fatalf("%s got %d: %s", id, out.Code, out.Body)
		}
	}
	change("first", "Read the latest logs", 201)
	change("first", "Read the latest logs", 200)
	change("older", "Overwrite", 409)
	d, err := s.Detail(target)
	if err != nil || d.Board.Revision != 3 || d.Board.Cards[0].Note != "Read the latest logs" || len(d.Comments.Threads[0].Comments) != 2 {
		t.Fatal(err, d.Board, d.Comments)
	}
	diff := d.Comments.Threads[0].Comments[1]
	if diff.ParentID != "human-first" || diff.Role == domain.CommentHuman || !strings.Contains(diff.Text, "v2 → v3") {
		t.Fatal(diff)
	}
}

func TestOldActionsBeyondReaderWindow(t *testing.T) {
	s, _, _, _ := boardFixture(t)
	for i := 0; i < 53; i++ {
		target := Target{Kind: contract.Post, ID: fmt.Sprintf("p-%d", i)}
		xml := fmt.Sprintf(`<post topic="feed:offer-%d" kind="deliverable" rank="blocking"><headline id="h">Offer</headline><ask id="next"><option value="yes">Yes</option><option value="no">No</option></ask></post>`, i)
		if _, err := s.CreateDocument(target, []byte(xml)); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{Store: s, Token: "key"}
	for range 2 {
		if err := s.ReconcileBoards(t.Context()); err != nil {
			t.Fatal(err)
		}
		index, err := srv.actions()
		if err != nil || len(index.Pending) != 53 || len(index.Legacy) != 53 {
			t.Fatal(err, len(index.Pending), len(index.Legacy))
		}
		p, err := s.Stories("latest", "")
		if err != nil || len(p.Stories) != 0 {
			t.Fatal("legacy deliveries reached reader", err)
		}
	}
}

func TestScheduledBoardSurvivesPauseAndReopen(t *testing.T) {
	s, db, book, target := boardFixture(t)
	id := domain.GoalID(target.ID)
	if err := s.SetGoalSessions(id, GoalSessions{TriggerIDs: []domain.TriggerID{"watch"}}); err != nil {
		t.Fatal(err)
	}
	b, err := s.Board(target, 0)
	if err != nil || b.Source != "assistant_tracking" {
		t.Fatal(err, b.Source)
	}
	b, err = s.ChangeBoard(target, goal.Change{Op: "pause", Base: b.Revision, RequestID: "pause"})
	if err != nil || db.ScheduleAllowed("watch") || !db.ScheduleAllowed("other") {
		t.Fatal(err)
	}
	if err := book.Attach(t.Context(), "local", id, domain.GoalRequest{Text: "new scope"}); !errors.Is(err, goal.ErrArchived) {
		t.Fatal("attached to paused goal", err)
	}
	restarted := testStore(t, s.dataDir, StoreOptions{Journal: db})
	if err := restarted.ReconcileBoards(t.Context()); err != nil {
		t.Fatal(err)
	}
	if db.ScheduleAllowed("watch") {
		t.Fatal("restart resumed user pause")
	}
	if _, err := restarted.ChangeBoard(target, goal.Change{Op: "resume", Base: b.Revision, RequestID: "resume"}); err != nil || !db.ScheduleAllowed("watch") {
		t.Fatal(err)
	}
}

func TestManagedResultScope(t *testing.T) {
	s, db, _, target := boardFixture(t)
	text := strings.Repeat("Full report\n", 1500)
	result := task.Task{ID: "r1", State: task.Completed, Owner: "local", Result: text, UpdatedAt: time.Now()}
	if err := db.SaveTask(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	var opened []string
	srv := &Server{Store: s, Token: "secret", OnResultOpened: func(id string) { opened = append(opened, id) }}
	out := serve(srv, "GET", "/surface/goals/"+target.ID+"?compact=1", "", "secret")
	var d Detail
	if err := json.Unmarshal(out.Body.Bytes(), &d); err != nil || len(d.Results) != 1 || !d.Results[0].Managed || len(d.Results[0].Body) > 500 {
		t.Fatal("unbounded list", out.Code, err)
	}
	for scope, want := range map[string]int{target.ID: 200, "": 404, "another": 404} {
		path := "/surface/results?goal=" + scope + "&receipt=r1"
		if out := serve(srv, "GET", path, "", "wrong"); out.Code != 401 {
			t.Fatal("unauthenticated receipt")
		}
		out := serve(srv, "GET", path, "", "secret")
		if out.Code != want {
			t.Fatal("receipt ownership", scope, out.Code)
		}
		if want == 200 {
			var got string
			if err := json.Unmarshal(out.Body.Bytes(), &got); err != nil || got != text {
				t.Fatal("result truncated", err)
			}
		}
	}
	if len(opened) != 1 || opened[0] != "r1" {
		t.Fatalf("only an authorized full read counts: %v", opened)
	}
}
