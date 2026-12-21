package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/surface"
)

type granted struct {
	id    task.ID
	perm  string
	grant task.Grant
}

type fakePerms struct {
	calls []granted
	err   error
}

func (f *fakePerms) RespondPermission(_ context.Context, id task.ID, permissionID string, grant task.Grant) error {
	f.calls = append(f.calls, granted{id: id, perm: permissionID, grant: grant})
	return f.err
}

func TestDecisionCommentAndAnswers(t *testing.T) {
	ctx := context.Background()
	store, book, goalID := decisionFixture(t)
	perms := &fakePerms{}
	d := newDecisions(book, store, perms)
	d.language = func() application.Language { return application.SimplifiedChinese }
	d.approval = func() application.ApprovalPolicy { return application.AskAlways }
	target := surface.Target{Kind: contract.Goal, ID: string(goalID)}

	line := `echo "=== Claude Code 版本 ===" && claude --version`
	ev := permissionEvent("task-1", "sess-1", "perm-1", "execute", line)
	next, skip := d.Handle(ctx, ev)
	if skip {
		t.Fatal("ask policy allowed a command")
	}
	if next.Task.Permission.Title != "想运行 claude --version 查看版本" {
		t.Fatalf("activity %q", next.Task.Permission.Title)
	}
	posts, err := store.List(contract.Post)
	if err != nil || len(posts) != 0 {
		t.Fatalf("feed posts = %+v %v", posts, err)
	}
	detail, err := store.Detail(target)
	if err != nil {
		t.Fatal(err)
	}
	comment := detail.Comments.Threads[0].Comments[0]
	ask := comment.Ask
	if ask == nil || ask.ID != "perm-1" || ask.Detail != line || ask.Recommended != "allow-once" {
		t.Fatalf("ask %+v", ask)
	}
	if len(ask.Options) != 3 || ask.Options[0].Value != "allow-once" || ask.Options[1].Label != "这个目标始终允许" || ask.Options[2].Value != "reject" {
		t.Fatalf("options %+v", ask.Options)
	}
	if !strings.Contains(comment.Text, "claude --version") || strings.Contains(comment.Text, "echo ") {
		t.Fatalf("body %q", comment.Text)
	}
	notices := d.Notices()
	if len(notices) != 1 || notices[0].SessionID != "sess-1" || notices[0].Kind != domain.FeedNeedsYou || len(notices[0].Actions) != 0 {
		t.Fatalf("notice %+v", notices)
	}
	if !d.skipFeedPost(ctx, notices[0]) {
		t.Fatal("goal permission would become a feed post")
	}

	for _, text := range []string{"先看看输出", "始终允许？", "Always?", "“always”", "好？", "‘拒绝’"} {
		if handled, err := d.Words(ctx, target, comment.ID, text); handled || err != nil {
			t.Fatalf("steering %q handled %v %v", text, handled, err)
		}
		if len(perms.calls) != 0 || d.goalAllowed(goalID) {
			t.Fatal("ambiguous reply settled a permission or changed future grants")
		}
	}
	if handled, err := d.Words(ctx, target, comment.ID, "可以但只跑一次"); !handled || err != nil {
		t.Fatalf("words %v %v", handled, err)
	}
	if len(perms.calls) != 1 || perms.calls[0].grant != task.GrantOnce || perms.calls[0].perm != "perm-1" {
		t.Fatalf("grant %+v", perms.calls)
	}
	detail, _ = store.Detail(target)
	settled := findComment(detail, comment.ID)
	if settled.Ask == nil || settled.Ask.Answered != "allow-once" {
		t.Fatalf("settled %+v", settled.Ask)
	}
	if !commentText(detail, "好，已允许一次。") {
		t.Fatalf("reply missing in %+v", detail.Comments)
	}
}

func TestDecisionTapAlwaysVoiceAndExpiry(t *testing.T) {
	ctx := context.Background()
	store, book, goalID := decisionFixture(t)
	perms := &fakePerms{}
	d := newDecisions(book, store, perms)
	d.approval = func() application.ApprovalPolicy { return application.AskAlways }
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return at }
	target := surface.Target{Kind: contract.Goal, ID: string(goalID)}

	_, skip := d.Handle(ctx, permissionEvent("task-w", "sess-1", "perm-w", "execute", "rm -rf /tmp/x"))
	if skip {
		t.Fatal("write was allowed")
	}
	if _, err := d.Answer(ctx, target, "perm-w", "allow-always"); err != nil {
		t.Fatal(err)
	}
	if perms.calls[0].grant != task.GrantOnce {
		t.Fatalf("the goal grant should answer only this request in the task runtime: %+v", perms.calls)
	}
	detail, _ := store.Detail(target)
	if !commentText(detail, "Allowed for this goal.") {
		t.Fatalf("outcome missing")
	}

	next, skip := d.Handle(ctx, permissionEvent("task-2", "sess-1", "perm-2", "execute", "git commit -m x"))
	if !skip || len(perms.calls) != 2 || perms.calls[1].perm != "perm-2" {
		t.Fatalf("goal grant skip %v calls %+v title %q", skip, perms.calls, next.Task.Permission.Title)
	}
	at = at.Add(7 * time.Hour)

	_, skip = d.Handle(ctx, permissionEvent("task-v", "sess-1", "perm-v", "execute", "make install"))
	if skip {
		t.Fatal("expired goal grant still allowed the command")
	}
	d.Handle(ctx, task.Event{Kind: "permission", Grant: task.GrantTask, Task: task.Task{ID: "task-v", Sessions: []string{"sess-1"}}})
	detail, _ = store.Detail(target)
	voice := findComment(detail, "d-perm-v")
	if voice.Ask == nil || voice.Ask.Answered != "allow-once" {
		t.Fatalf("voice %+v", voice.Ask)
	}
	if !commentText(detail, "You allowed it in the conversation.") {
		t.Fatal("voice note missing")
	}

	_, _ = d.Handle(ctx, permissionEvent("task-x", "sess-1", "perm-x", "execute", "sudo reboot"))
	d.Handle(ctx, task.Event{Kind: "state", Task: task.Task{ID: "task-x", Sessions: []string{"sess-1"}}})
	detail, _ = store.Detail(target)
	expired := findComment(detail, "d-perm-x")
	if expired.Ask == nil || !expired.Ask.Expired || expired.Ask.Answered != "" {
		t.Fatalf("expired %+v", expired.Ask)
	}
	if len(d.Notices()) != 0 {
		t.Fatalf("notices left %+v", d.Notices())
	}
}

func TestGoalGrantReportsActualOperation(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		store, book, goalID := decisionFixture(t)
		perms := &fakePerms{}
		d := newDecisions(book, store, perms)
		d.language = func() application.Language { return lang }
		d.approval = func() application.ApprovalPolicy { return application.AskAlways }
		target := surface.Target{Kind: contract.Goal, ID: string(goalID)}
		d.Handle(t.Context(), permissionEvent("first", "sess-1", "first", "execute", "make install"))
		if _, err := d.Answer(t.Context(), target, "first", "allow-always"); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			id, kind, detail string
			read             bool
		}{
			{"commit", "execute", "git commit -m x", false}, {"edit", "edit", "README.md", false}, {"status", "execute", "git status", true},
		} {
			id := c.id
			_, skip := d.Handle(t.Context(), permissionEvent(id, "sess-1", id, c.kind, c.detail))
			detail, err := store.Detail(target)
			if err != nil {
				t.Fatal(err)
			}
			note := findComment(detail, "d-"+id+"-allowed").Text
			if !skip || !strings.Contains(note, c.detail) || (strings.Contains(note, "read-only") || strings.Contains(note, "只读")) != c.read {
				t.Fatalf("language=%s operation=%s auto=%v note=%q", lang, c.detail, skip, note)
			}
		}
	}
}

func TestAllowReadsLeavesANote(t *testing.T) {
	ctx := context.Background()
	store, book, goalID := decisionFixture(t)
	perms := &fakePerms{}
	d := newDecisions(book, store, perms)
	d.language = func() application.Language { return application.SimplifiedChinese }
	d.approval = func() application.ApprovalPolicy { return application.AllowReads }
	target := surface.Target{Kind: contract.Goal, ID: string(goalID)}

	line := `echo "=== Claude Code 版本 ===" && claude --version`
	_, skip := d.Handle(ctx, permissionEvent("task-r", "sess-1", "perm-r", "execute", line))
	if !skip || len(perms.calls) != 1 || perms.calls[0].grant != task.GrantOnce {
		t.Fatalf("skip %v calls %+v", skip, perms.calls)
	}
	detail, err := store.Detail(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Comments.Threads) != 1 || detail.Comments.Threads[0].Comments[0].Ask != nil {
		t.Fatalf("read note %+v", detail.Comments)
	}
	if detail.Comments.Threads[0].Comments[0].Text != "已允许只读命令：`claude --version`" {
		t.Fatalf("note %q", detail.Comments.Threads[0].Comments[0].Text)
	}
	posts, _ := store.List(contract.Post)
	if len(posts) != 0 || len(d.Notices()) != 0 {
		t.Fatalf("posts %v notices %v", posts, d.Notices())
	}
}

func TestParallelBranchPermissionsFollowTheirSessions(t *testing.T) {
	ctx := t.Context()
	store, book, goalID := decisionFixture(t)
	d := newDecisions(book, store, &fakePerms{})
	if _, err := book.UpsertTask(ctx, owner, domain.GoalTask{
		GoalID: goalID, Title: "second branch", AgentID: "claude", SessionID: "sess-2", Receipt: "task",
	}); err != nil {
		t.Fatal(err)
	}
	g, err := book.Get(ctx, owner, goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, branch := range g.Tasks {
		if _, err := book.UpsertTask(ctx, owner, domain.GoalTask{
			ID: branch.ID, GoalID: goalID, Status: domain.GoalTaskRunning, Receipt: "task",
		}); err != nil {
			t.Fatal(err)
		}
	}
	first := permissionEvent("task", "sess-1", "first-ask", "execute", "make check")
	first.Task.Sessions = []string{"sess-1", "sess-2"}
	first.Task.State, first.SessionID, first.Task.Permission.SessionID = task.Delegated, "sess-1", "sess-1"
	if next, _ := d.Handle(ctx, first); book.ObserveTask(ctx, owner, next) != nil {
		t.Fatal("failed to observe the first branch permission")
	}
	second := first
	second.Task.Permission = &task.Permission{ID: "second-ask", SessionID: "sess-2", Title: "git status", Kind: "execute"}
	second.Grant, second.ResolvedPermissionID = task.GrantReject, "first-ask"
	if next, _ := d.Handle(ctx, second); book.ObserveTask(ctx, owner, next) != nil {
		t.Fatal("failed to observe the next branch permission")
	}
	notices := d.Notices()
	if len(notices) != 1 || notices[0].SessionID != "sess-2" {
		t.Fatalf("notice followed the wrong branch: %+v", notices)
	}
	detail, err := store.Detail(surface.Target{Kind: contract.Goal, ID: string(goalID)})
	if err != nil {
		t.Fatal(err)
	}
	if first := findComment(detail, "d-first-ask"); first.Ask == nil || first.Ask.Answered != "reject" {
		t.Fatalf("first ask was not recorded as rejected: %+v", first)
	}
	g, err = book.Get(ctx, owner, goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, branch := range g.Tasks {
		want := domain.GoalTaskRunning
		if branch.SessionID == "sess-2" {
			want = domain.GoalTaskNeedsYou
		}
		if branch.Status != want {
			t.Errorf("session %s has status %s, want %s", branch.SessionID, branch.Status, want)
		}
	}
}

func decisionFixture(t *testing.T) (*surface.Store, *surface.GoalBook, domain.GoalID) {
	t.Helper()
	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{EvidenceExists: func(domain.EvidenceRef) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	book := surface.NewGoalBook(store, nil)
	goal, err := book.Open(context.Background(), owner, "列出本机可用的编码代理与模型", "List the coding agents on this machine.", "list them")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.UpsertTask(context.Background(), owner, domain.GoalTask{
		GoalID: goal.ID, Title: "scan", AgentID: "claude", SessionID: "sess-1",
	}); err != nil {
		t.Fatal(err)
	}
	return store, book, goal.ID
}

func permissionEvent(id, session, perm, kind, line string) task.Event {
	return task.Event{Kind: "permission", Task: task.Task{
		ID: task.ID(id), Sessions: []string{session},
		Permission: &task.Permission{ID: perm, Kind: kind, Title: line, Detail: line},
	}}
}

func findComment(detail surface.Detail, id string) contract.Comment {
	for _, thread := range detail.Comments.Threads {
		for _, comment := range thread.Comments {
			if comment.ID == id {
				return comment
			}
		}
	}
	return contract.Comment{}
}

func commentText(detail surface.Detail, text string) bool {
	for _, thread := range detail.Comments.Threads {
		for _, comment := range thread.Comments {
			if comment.Text == text {
				return true
			}
		}
	}
	return false
}

func TestFailedAnswerDoesNotGrantFutureCommands(t *testing.T) {
	store, book, id := decisionFixture(t)
	perms := &fakePerms{err: errors.New("expired")}
	d := newDecisions(book, store, perms)
	ev := permissionEvent("task-1", "sess-1", "perm-x", "execute", "run tests")
	d.Handle(t.Context(), ev)
	target := surface.Target{Kind: contract.Goal, ID: string(id)}
	if _, err := d.Answer(t.Context(), target, "perm-x", "allow-always"); err == nil || d.goalAllowed(id) {
		t.Fatal("failed answer granted rights", err)
	}
}
