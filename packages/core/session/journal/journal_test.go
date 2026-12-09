package journal

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/gateway"
)

func TestJournalProjectsATurn(t *testing.T) {
	book := openBook(t, nil)
	book.Note("codex", gateway.Work{SessionID: "sess", TaskID: "t1", Instruction: "Fix the retry\nwith care"})
	book.Apply(gateway.Event{Kind: gateway.EvSession, SessionID: "sess", Agent: "codex", TaskID: "t1"})
	book.Apply(gateway.Event{Kind: gateway.EvThought, SessionID: "sess", TaskID: "t1"})
	book.Apply(gateway.Event{Kind: gateway.EvThought, SessionID: "sess", TaskID: "t1", Text: "checking the loop"})
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", TaskID: "t1", Text: "Hel"})
	book.Apply(gateway.Event{Kind: gateway.EvPlan, SessionID: "sess", TaskID: "t1", Plan: []gateway.PlanStep{
		{Text: "Edit retry.go", Status: "in_progress"},
		{Text: "Run tests", Status: "pending"},
	}})
	book.Apply(gateway.Event{Kind: gateway.EvTool, SessionID: "sess", TaskID: "t1", ToolID: "call-1", ToolTitle: "Edit retry.go", ToolKind: "edit", ToolState: "pending"})
	book.Apply(gateway.Event{Kind: gateway.EvTool, SessionID: "sess", TaskID: "t1", ToolID: "call-1", ToolTitle: "Edit retry.go", ToolKind: "edit", ToolState: "completed",
		Diffs: []gateway.FileDiff{{Path: "retry.go", OldText: "a", NewText: "b"}}})
	book.Apply(gateway.Event{Kind: gateway.EvTool, SessionID: "sess", TaskID: "t1", ToolID: "call-1", ToolState: "completed"})
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", TaskID: "t1", Text: "Hello"})
	book.Apply(gateway.Event{Kind: gateway.EvThought, SessionID: "sess", TaskID: "t1"})
	book.Apply(gateway.Event{Kind: gateway.EvPermission, SessionID: "sess", TaskID: "t1", RequestID: "ask-1", ToolTitle: "Run tests", ToolKind: "execute", Text: "go test",
		Options: []gateway.Option{{ID: "allow", Name: "Allow once", Kind: "allow_once"}, {ID: "no", Name: "Reject", Kind: "reject_once"}}})

	rows := book.Sessions()
	if len(rows) != 1 || rows[0].ID != "sess" || rows[0].AgentID != "codex" || rows[0].Title != "Fix the retry" {
		t.Fatalf("session row %+v", rows)
	}
	if rows[0].Status != domain.SessionWaiting || rows[0].Pending == nil || rows[0].Pending.ID != "ask-1" || rows[0].Pending.Title != "Run tests" {
		t.Fatalf("waiting %+v pending %+v", rows[0].Status, rows[0].Pending)
	}
	if rows[0].Activity != "Run tests" || len(rows[0].Plan) != 2 || rows[0].Plan[0].Status != domain.PlanInProgress {
		t.Fatalf("activity %q plan %+v", rows[0].Activity, rows[0].Plan)
	}

	entries := book.Timeline("sess")
	if len(entries) != 6 {
		t.Fatalf("entries = %d %#v", len(entries), kinds(entries))
	}
	if entries[0].Kind != domain.EntryUser || entries[0].By != "orb" || entries[0].Text != "Fix the retry\nwith care" {
		t.Fatalf("user %+v", entries[0])
	}
	if entries[1].Kind != domain.EntryThought || entries[1].Text != "checking the loop" {
		t.Fatalf("thought %+v", entries[1])
	}
	if entries[2].Kind != domain.EntryAgent || entries[2].Text != "Hello" {
		t.Fatalf("agent %+v", entries[2])
	}
	if entries[3].Kind != domain.EntryTool || entries[3].Tool == nil || entries[3].Tool.ID != "call-1" || entries[3].Tool.Status != domain.ToolCompleted {
		t.Fatalf("tool %+v", entries[3].Tool)
	}
	if len(entries[3].Tool.Diffs) != 1 || entries[3].Tool.Diffs[0].Path != "retry.go" || entries[3].Tool.Diffs[0].NewText != "b" {
		t.Fatalf("diffs %+v", entries[3].Tool)
	}
	if entries[4].Kind != domain.EntryThought || entries[4].Text != "" {
		t.Fatalf("second thought %+v", entries[4])
	}
	if entries[5].Kind != domain.EntryPermission || entries[5].Permission == nil || len(entries[5].Permission.Options) != 2 {
		t.Fatalf("permission %+v", entries[5])
	}
	for i := 1; i < len(entries); i++ {
		if entries[i].Seq <= entries[i-1].Seq {
			t.Fatalf("seq not increasing: %+v", entries)
		}
	}
	for _, entry := range entries {
		if entry.Kind == domain.EntryPlan {
			t.Fatal("plan was stored as an entry")
		}
	}

	book.Apply(gateway.Event{Kind: gateway.EvPermissionResolved, SessionID: "sess", RequestID: "ask-1", Text: "allow"})
	entries = book.Timeline("sess")
	if entries[5].Answer != "Allow once" {
		t.Fatalf("answer %q", entries[5].Answer)
	}
	rows = book.Sessions()
	if rows[0].Status != domain.SessionWorking || rows[0].Pending != nil {
		t.Fatalf("after answer %+v", rows[0])
	}

	book.Apply(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: "sess", Text: "max_tokens"})
	entries = book.Timeline("sess")
	last := entries[len(entries)-1]
	if last.Kind != domain.EntryStatus || last.Text != "max_tokens" {
		t.Fatalf("stop %+v", last)
	}
	rows = book.Sessions()
	if rows[0].Status != domain.SessionIdle || rows[0].Activity != "" || rows[0].StopReason != "max_tokens" {
		t.Fatalf("idle %+v", rows[0])
	}

	book.Note("codex", gateway.Work{SessionID: "sess", Instruction: "Try again"})
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Text: "Next"})
	entries = book.Timeline("sess")
	var users, agents int
	for _, entry := range entries {
		if entry.Kind == domain.EntryUser {
			users++
		}
		if entry.Kind == domain.EntryAgent && (entry.Text == "Hello" || entry.Text == "Next") {
			agents++
		}
	}
	if users != 2 || agents != 2 {
		t.Fatalf("shared session users=%d agents=%d %#v", users, agents, kinds(entries))
	}
}

func TestJournalFailureIsOneSentence(t *testing.T) {
	book := openBook(t, nil)
	book.Apply(gateway.Event{Kind: gateway.EvFailed, SessionID: "sess", Agent: "codex", Err: "The agent lost its prompt.\ngoroutine 1 [running]:\nmain.go:10"})
	entries := book.Timeline("sess")
	if len(entries) != 1 || entries[0].Kind != domain.EntryStatus || entries[0].Text != "The agent lost its prompt." {
		t.Fatalf("failure entry %+v", entries)
	}
	rows := book.Sessions()
	if rows[0].Status != domain.SessionFailed || rows[0].Problem != "The agent lost its prompt." {
		t.Fatalf("failed session %+v", rows[0])
	}

	book.Apply(gateway.Event{Kind: gateway.EvFailed, SessionID: "other", Err: "goroutine 1 [running]:\nmain.go:10"})
	failed := book.Timeline("other")
	if failed[0].Text != "The agent stopped before it finished." {
		t.Fatalf("stack leaked: %q", failed[0].Text)
	}
}

func TestJournalCapsEntriesAndText(t *testing.T) {
	book := openBook(t, nil)
	long := strings.Repeat("你", maxText+1)
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Text: long})
	got := book.Timeline("sess")
	if len([]rune(got[0].Text)) != maxText+1 || !strings.HasSuffix(got[0].Text, "…") {
		t.Fatalf("text len %d", len([]rune(got[0].Text)))
	}
	for i := 1; i <= maxEntries+1; i++ {
		book.Apply(gateway.Event{Kind: gateway.EvTool, SessionID: "sess", ToolID: "tool-" + itoa(i), ToolTitle: "Read", ToolKind: "read", ToolState: "completed"})
	}
	entries := book.Timeline("sess")
	if len(entries) != maxEntries {
		t.Fatalf("len %d", len(entries))
	}
	if entries[0].Tool == nil || entries[0].Tool.ID == "tool-1" {
		t.Fatalf("oldest kept: %+v", entries[0].Tool)
	}
	last := entries[len(entries)-1]
	if last.Tool == nil || last.Tool.ID != "tool-"+itoa(maxEntries+1) || last.Seq <= entries[0].Seq {
		t.Fatalf("newest %+v first seq %d", last.Tool, entries[0].Seq)
	}
}

func TestJournalAttachesInstructionWhenTheSessionAppears(t *testing.T) {
	book := openBook(t, nil)
	book.Note("codex", gateway.Work{TaskID: "task-1", Instruction: "Investigate"})
	if book.Timeline("sess") != nil {
		t.Fatal("instruction stored before the session existed")
	}
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", TaskID: "task-1", Agent: "codex", Text: "Looking"})
	entries := book.Timeline("sess")
	if len(entries) != 2 || entries[0].Kind != domain.EntryUser || entries[0].By != "orb" || entries[0].Text != "Investigate" || entries[1].Text != "Looking" {
		t.Fatalf("entries %+v", entries)
	}
	if book.Sessions()[0].AgentID != "codex" || book.Sessions()[0].Status != domain.SessionWorking {
		t.Fatalf("session %+v", book.Sessions()[0])
	}
}

func TestStreamingCoalescesUntilTheTurnEnds(t *testing.T) {
	clock := newManualClock(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
	var notifies atomic.Int32
	book, err := Open(context.Background(), Config{Clock: clock, OnFlush: func() { notifies.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(book.Close)
	book.Note("codex", gateway.Work{SessionID: "sess", Instruction: "Watch"})
	if notifies.Load() != 1 {
		t.Fatalf("note notifies %d", notifies.Load())
	}
	noted := book.Sessions()[0].UpdatedAt
	for i := 0; i < 20; i++ {
		book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Text: "Hello" + strings.Repeat(".", i)})
	}
	book.Apply(gateway.Event{Kind: gateway.EvPlan, SessionID: "sess", Plan: []gateway.PlanStep{{Text: "Read the log", Status: "in_progress"}}})
	book.Apply(gateway.Event{Kind: gateway.EvTool, SessionID: "sess", ToolID: "t", ToolTitle: "Read log", ToolKind: "read", ToolState: "in_progress"})
	if notifies.Load() != 1 {
		t.Fatalf("streaming notifies %d", notifies.Load())
	}
	if book.Timeline("sess")[1].Text != "Hello"+strings.Repeat(".", 19) {
		t.Fatalf("timeline lagged: %q", book.Timeline("sess")[1].Text)
	}
	if !book.Sessions()[0].UpdatedAt.Equal(noted) {
		t.Fatalf("UpdatedAt moved during the burst: %s", book.Sessions()[0].UpdatedAt)
	}
	waitPending(t, clock)
	clock.Advance(flushEvery)
	waitNotifies(t, &notifies, 2)
	if !book.Sessions()[0].UpdatedAt.After(noted) {
		t.Fatalf("flush did not bump UpdatedAt: %s", book.Sessions()[0].UpdatedAt)
	}
	if book.Sessions()[0].Status != domain.SessionWorking || book.Sessions()[0].Activity != "Read log" || len(book.Sessions()[0].Plan) != 1 {
		t.Fatalf("flushed row %+v", book.Sessions()[0])
	}
	for i := 0; i < 5; i++ {
		book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Text: "Hello done " + strings.Repeat("x", i)})
	}
	if notifies.Load() != 2 {
		t.Fatalf("second burst notifies %d", notifies.Load())
	}
	book.Apply(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: "sess", Text: "end_turn"})
	if notifies.Load() != 3 {
		t.Fatalf("turn end notifies %d", notifies.Load())
	}
	entries := book.Timeline("sess")
	if entries[len(entries)-1].Text != "end_turn" || book.Sessions()[0].Status != domain.SessionIdle {
		t.Fatalf("final %+v status %s", entries[len(entries)-1], book.Sessions()[0].Status)
	}
	if !strings.HasPrefix(entries[1].Text, "Hello done") {
		t.Fatalf("final text %q", entries[1].Text)
	}
	clock.Advance(flushEvery)
	time.Sleep(20 * time.Millisecond)
	if notifies.Load() != 3 {
		t.Fatalf("trailing flush notified %d", notifies.Load())
	}
}

func TestWatchFeedsTheSnapshot(t *testing.T) {
	clock := newManualClock(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
	var notifies atomic.Int32
	book, err := Open(context.Background(), Config{Clock: clock, OnFlush: func() { notifies.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(book.Close)
	port := &fakePort{id: "codex"}
	catalog, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close() })
	stop := book.Bind(catalog)
	t.Cleanup(stop)
	book.Note("codex", gateway.Work{SessionID: "sess", TaskID: "t", Instruction: "Ship the fix"})
	port.publish(gateway.Event{Kind: gateway.EvText, SessionID: "sess", TaskID: "t", Text: "On it"})
	port.publish(gateway.Event{Kind: gateway.EvText, SessionID: "sess", TaskID: "t", Text: "On it."})
	if notifies.Load() != 1 {
		t.Fatalf("notifies %d", notifies.Load())
	}
	entries := book.Timeline("sess")
	if len(entries) != 2 || entries[0].By != "orb" || entries[1].Kind != domain.EntryAgent || entries[1].Text != "On it." {
		t.Fatalf("timeline %+v", entries)
	}
	base := []domain.Session{{
		ID: "sess", Title: "Ship the fix", AgentID: "codex", Status: domain.SessionIdle, UpdatedAt: clock.Now().Add(-time.Hour),
	}, {
		ID: "old", Status: domain.SessionClosed, Title: "archived",
	}}
	merged := Overlay(base, book.Sessions())
	if len(merged) != 2 {
		t.Fatalf("merged %+v", merged)
	}
	var live, closed domain.Session
	for _, row := range merged {
		switch row.ID {
		case "sess":
			live = row
		case "old":
			closed = row
		}
	}
	if live.Status != domain.SessionWorking || live.Title != "Ship the fix" || live.AgentID != "codex" {
		t.Fatalf("live %+v", live)
	}
	if closed.Status != domain.SessionClosed || closed.Title != "archived" {
		t.Fatalf("closed %+v", closed)
	}
}

func TestJournalReloads(t *testing.T) {
	mem := &memStore{}
	book := openBook(t, mem)
	book.Note("codex", gateway.Work{SessionID: "sess", Instruction: "Remember this"})
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Text: "Recalled"})
	book.Apply(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: "sess", Text: "end_turn"})
	book.Close()

	again, err := Open(context.Background(), Config{Store: mem})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	entries := again.Timeline("sess")
	if len(entries) != 3 || entries[0].Text != "Remember this" || entries[1].Text != "Recalled" || entries[2].Text != "end_turn" {
		t.Fatalf("reloaded %+v", entries)
	}
	rows := again.Sessions()
	if len(rows) != 1 || rows[0].Status != domain.SessionIdle || rows[0].AgentID != "codex" || rows[0].StopReason != "end_turn" {
		t.Fatalf("reloaded session %+v", rows)
	}
	book.Apply(gateway.Event{Kind: gateway.EvText, SessionID: "sess", Text: "after close"})
	if again.Timeline("sess")[1].Text != "Recalled" {
		t.Fatal("closed book still accepted events")
	}
}

func openBook(t *testing.T, store Store) *Book {
	t.Helper()
	book, err := Open(context.Background(), Config{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(book.Close)
	return book
}

func kinds(entries []domain.Entry) []domain.EntryKind {
	out := make([]domain.EntryKind, len(entries))
	for i, entry := range entries {
		out[i] = entry.Kind
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

type memStore struct {
	mu       sync.Mutex
	sessions []domain.Session
	entries  map[domain.SessionID][]domain.Entry
}

func (s *memStore) LoadBranchJournals(context.Context) ([]domain.Session, map[domain.SessionID][]domain.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := make(map[domain.SessionID][]domain.Entry, len(s.entries))
	for id, rows := range s.entries {
		entries[id] = append([]domain.Entry(nil), rows...)
	}
	return append([]domain.Session(nil), s.sessions...), entries, nil
}

func (s *memStore) SaveBranchJournal(_ context.Context, sess domain.Session, entries []domain.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = map[domain.SessionID][]domain.Entry{}
	}
	replaced := false
	for i := range s.sessions {
		if s.sessions[i].ID == sess.ID {
			s.sessions[i] = sess
			replaced = true
			break
		}
	}
	if !replaced {
		s.sessions = append(s.sessions, sess)
	}
	s.entries[sess.ID] = append([]domain.Entry(nil), entries...)
	return nil
}

type fakePort struct {
	id     string
	events gateway.Events
}

func (f *fakePort) Describe() gateway.Descriptor {
	return gateway.Descriptor{ID: f.id, Availability: gateway.Ready}
}
func (f *fakePort) Start(context.Context) error               { return nil }
func (f *fakePort) Health(context.Context) gateway.Descriptor { return f.Describe() }
func (f *fakePort) Submit(context.Context, gateway.Work) (gateway.Outcome, error) {
	return gateway.Outcome{}, nil
}
func (f *fakePort) Update(context.Context, string, string) error { return nil }
func (f *fakePort) Cancel(context.Context, string) error         { return nil }
func (f *fakePort) RespondAuthorization(context.Context, string, string, string) error {
	return nil
}
func (f *fakePort) RespondInput(context.Context, string, string, string) error { return nil }
func (f *fakePort) Sessions(context.Context) ([]gateway.SessionInfo, error)    { return nil, nil }
func (f *fakePort) Subscribe(fn func(gateway.Event)) func()                    { return f.events.Subscribe(fn) }
func (f *fakePort) Close() error                                               { return nil }
func (f *fakePort) publish(event gateway.Event)                                { f.events.Publish(event) }

type manualClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []manualWaiter
}

type manualWaiter struct {
	at time.Time
	ch chan time.Time
}

func newManualClock(now time.Time) *manualClock { return &manualClock{now: now} }

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, manualWaiter{at: c.now.Add(d), ch: ch})
	return ch
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var due []manualWaiter
	var keep []manualWaiter
	for _, waiter := range c.waiters {
		if !waiter.at.After(now) {
			due = append(due, waiter)
		} else {
			keep = append(keep, waiter)
		}
	}
	c.waiters = keep
	c.mu.Unlock()
	for _, waiter := range due {
		waiter.ch <- now
	}
}

func (c *manualClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

func waitPending(t *testing.T, clock *manualClock) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if clock.pending() > 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("coalesce timer was not armed")
}

func waitNotifies(t *testing.T, notifies *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if notifies.Load() >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("notifies = %d, want %d", notifies.Load(), want)
}
