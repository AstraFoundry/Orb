package proactive

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/realtime"
	"orb.local/core/task"
)

type memoryStore struct {
	state State
	err   error
}

func (m *memoryStore) Load(context.Context) (State, error) { return m.state, nil }
func (m *memoryStore) Save(_ context.Context, state State) error {
	if m.err != nil {
		return m.err
	}
	m.state = state
	return nil
}

type taskSink struct {
	requests []string
	opts     task.SubmitOptions
	receipt  task.Task
}

func (m *taskSink) Submit(_ context.Context, text string, origin task.Origin, opts task.SubmitOptions) (task.Task, error) {
	m.requests = append(m.requests, text)
	m.opts = opts
	m.receipt = task.Task{ID: "accepted", Owner: opts.Owner, Origin: origin, State: task.Running}
	return m.receipt, nil
}
func (m *taskSink) Get(id task.ID) (task.Task, bool) { return m.receipt, m.receipt.ID == id }

type watchFunc func(context.Context, domain.TriggerKind, string) (string, string, error)

func (f watchFunc) Fingerprint(ctx context.Context, kind domain.TriggerKind, spec string) (string, string, error) {
	return f(ctx, kind, spec)
}

func setup(t *testing.T) (*Scheduler, *memoryStore, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := &memoryStore{}
	s, err := New(t.Context(), Config{Store: store, Owner: "local", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return s, store, &now
}

func create(t *testing.T, s *Scheduler, kind domain.TriggerKind, spec string) domain.TriggerID {
	t.Helper()
	tr, err := s.Create(t.Context(), Rule{Trigger: domain.Trigger{
		Name: "Example", Kind: kind, Spec: spec, Instruction: "Review this",
		Enabled: true, ByOrb: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if tr.Enabled {
		t.Fatal("proposal is already armed")
	}
	if err := s.Enable(t.Context(), tr.ID, true); err != nil {
		t.Fatal(err)
	}
	return tr.ID
}

func TestOverdueRestartStaggerAndPlaybackReceipt(t *testing.T) {
	s, store, now := setup(t)
	first := create(t, s, domain.TriggerReminder, now.Add(-2*time.Minute).Format(time.RFC3339))
	second := create(t, s, domain.TriggerReminder, now.Add(-time.Minute).Format(time.RFC3339))
	s, err := New(t.Context(), s.Config)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.tick(t.Context(), *now)
	if err != nil || !next.Equal(now.Add(30*time.Second)) || len(store.state.Feed) != 1 {
		t.Fatalf("first catch-up next=%s, feed=%+v, err=%v", next, store.state.Feed, err)
	}
	if store.state.Rules[first].Trigger.Enabled || !store.state.Rules[second].Trigger.Enabled {
		t.Fatal("first one-shot should be disabled after firing")
	}
	*now = next
	if _, err := s.tick(t.Context(), *now); err != nil {
		t.Fatal(err)
	}
	if len(store.state.Feed) != 2 {
		t.Fatalf("expected two notices: %+v", store.state.Feed)
	}
	var queued []realtime.Delivery
	enqueue := func(d realtime.Delivery) error { queued = append(queued, d); return nil }
	if err := s.QueueFeed(enqueue); err != nil {
		t.Fatal(err)
	}
	queued[0].State = realtime.DeliveryCompleted
	if err := s.ObserveDelivery(t.Context(), realtime.Event{Kind: realtime.DeliveryChanged, Delivery: &queued[0]}); err != nil {
		t.Fatal(err)
	}
	if store.state.Feed[0].Spoken {
		t.Fatal("generation marked the item spoken")
	}
	queued[0].State = realtime.DeliveryHeard
	if err := s.ObserveDelivery(t.Context(), realtime.Event{Kind: realtime.DeliveryChanged, Delivery: &queued[0]}); err != nil {
		t.Fatal(err)
	}
	if !store.state.Feed[0].Spoken || store.state.Feed[1].Spoken {
		t.Fatalf("wrong notice acknowledged: %+v", store.state.Feed)
	}
}

func TestRemindersCoalesceAndPreserveLocalTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	march := time.Date(2026, 3, 7, 2, 30, 0, 0, loc)
	next, err := nextOccurrence(march, march, loc, Daily)
	if err != nil || next.Day() != 8 || next.Hour() != 3 || next.Minute() != 30 {
		t.Fatalf("spring transition: %s, %v", next, err)
	}
	next, err = nextOccurrence(march, march.AddDate(0, 0, 3), loc, Daily)
	if err != nil || next.Day() != 11 || next.Hour() != 2 {
		t.Fatalf("missed recurrence: %s, %v", next, err)
	}
	fall := time.Date(2026, 10, 31, 1, 30, 0, 0, loc)
	next, err = nextOccurrence(fall, fall, loc, Daily)
	_, offset := next.Zone()
	if err != nil || next.Day() != 1 || next.Hour() != 1 || offset != -4*3600 {
		t.Fatalf("repeated hour: %s, %v", next, err)
	}
	leap, err := nextCron("0 9 29 2 *", time.Date(2025, 3, 1, 0, 0, 0, 0, loc))
	if err != nil || leap.Year() != 2028 || leap.Day() != 29 || leap.Hour() != 9 {
		t.Fatalf("leap day: %s, %v", leap, err)
	}
}

func TestWatchAndSessionEventsSubmitOnlyOnNewEvidence(t *testing.T) {
	s, store, now := setup(t)
	sink := &taskSink{}
	s.Tasks = sink
	hash := "baseline"
	s.Watcher = watchFunc(func(context.Context, domain.TriggerKind, string) (string, string, error) {
		return hash, "passive evidence", nil
	})
	watchID := create(t, s, domain.TriggerWatchPath, "/some/path")
	create(t, s, domain.TriggerSession, "waiting Codex")
	if err := s.pollWatches(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sink.requests) != 0 || store.state.Rules[watchID].Fingerprint != hash {
		t.Fatal("first observation should set a baseline")
	}
	hash = "changed"
	for range 2 {
		if err := s.pollWatches(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(sink.requests) != 1 || !strings.Contains(sink.opts.Conversation, "passive evidence") ||
		strings.Contains(sink.requests[0], "passive evidence") {
		t.Fatalf("unexpected watch admission: %v %v", sink.requests, sink.opts)
	}
	sink.receipt.State, sink.receipt.Result, sink.receipt.UpdatedAt = task.Completed, "One file changed.", *now
	if err := s.ObserveTask(t.Context(), task.Event{Task: sink.receipt, Kind: "result"}); err != nil {
		t.Fatal(err)
	}
	if len(store.state.Feed) != 1 || store.state.Feed[0].Kind != domain.FeedWatch {
		t.Fatalf("missing watch result: %+v", store.state.Feed)
	}
	external := task.Task{
		ID: "external", Owner: s.Owner, State: task.Running, Agents: []string{"codex"},
		Permission: &task.Permission{ID: "a"},
	}
	for range 2 {
		if err := s.ObserveTask(t.Context(), task.Event{Task: external, Kind: "permission"}); err != nil {
			t.Fatal(err)
		}
	}
	external.Origin, external.Permission.ID = task.FromTrigger, "b"
	if err := s.ObserveTask(t.Context(), task.Event{Task: external, Kind: "permission"}); err != nil {
		t.Fatal(err)
	}
	if len(sink.requests) != 2 {
		t.Fatalf("waiting event repeated or recursed: %v", sink.requests)
	}
}

func TestFailedScheduleCommitDoesNotEmit(t *testing.T) {
	s, store, now := setup(t)
	id := create(t, s, domain.TriggerReminder, now.Format(time.RFC3339))
	store.err = errors.New("disk full")
	if _, err := s.tick(t.Context(), *now); !errors.Is(err, store.err) {
		t.Fatalf("lost store error: %v", err)
	}
	if state := s.Snapshot(); !state.Rules[id].Trigger.Enabled || len(state.Feed) != 0 {
		t.Fatalf("published a failed transaction: %#v", state)
	}
}

func TestExplicitReminderPersistsItsReceipt(t *testing.T) {
	s, _, now := setup(t)
	at := now.Add(time.Hour)
	args, err := json.Marshal(map[string]string{"at": at.Format(time.RFC3339), "message": "Take a break."})
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.ReminderTool().Run(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	receipt := out.(reminderReceipt)
	tr := s.Snapshot().Rules[receipt.ID].Trigger
	if !tr.Enabled || !tr.NextFire.Equal(at) {
		t.Fatalf("receipt did not match committed schedule: %+v", tr)
	}
}

type evaluateFunc func(context.Context, MonitorRequest) (string, error)

func (f evaluateFunc) Evaluate(ctx context.Context, req MonitorRequest) (string, error) {
	return f(ctx, req)
}

func TestMonitorRequiresNewOccurrenceAndIgnoresFunctionCalls(t *testing.T) {
	s, store, now := setup(t)
	tr, err := s.Create(t.Context(), Rule{
		Trigger: domain.Trigger{Kind: domain.TriggerMonitorAudio, Name: "Doorbell", Spec: "Bell rings", Instruction: "Tell me"},
		Monitor: MonitorOptions{Repeat: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Enable(t.Context(), tr.ID, true); err != nil {
		t.Fatal(err)
	}
	m := &monitorState{}
	for _, result := range []string{"Reply: Bell rings", "Reply: Bell rings", "Func_call: ignored", "Reply: Bell rings", "wait", "Reply: Bell rings"} {
		*now = now.Add(31 * time.Second)
		rule := s.Snapshot().Rules[tr.ID]
		s.evaluate(t.Context(), evaluateFunc(func(context.Context, MonitorRequest) (string, error) { return result, nil }), m, rule, Clip{})
	}
	if len(store.state.Feed) != 2 {
		t.Fatalf("expected two distinct occurrences: %+v", store.state.Feed)
	}
}

func TestNarrationPreservesWordsAndDeduplicatesWhitespace(t *testing.T) {
	for _, phrase := range []string{"好的，我现在看到一只猫进来了", "OKR dashboard", "I seek help", "好的项目", "我现在看到一只猫进来了"} {
		for _, narrate := range []bool{true, false} {
			text, clear, err := ParseMonitorAction("Reply: "+phrase, narrate)
			if err != nil || clear || text != phrase {
				t.Fatalf("narration: %q clear %v err %v", text, clear, err)
			}
		}
	}
	s, store, now := setup(t)
	tr, err := s.Create(t.Context(), Rule{
		Trigger: domain.Trigger{Kind: domain.TriggerMonitorScreen, Name: "Screen", Spec: "Meaningful changes", Instruction: "Narrate them"},
		Monitor: MonitorOptions{Repeat: true, Narrate: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Enable(t.Context(), tr.ID, true); err != nil {
		t.Fatal(err)
	}
	m := &monitorState{}
	for _, result := range []string{"Reply: OKR dashboard changed.", "Reply: OKR  dashboard changed."} {
		*now = now.Add(31 * time.Second)
		rule := s.Snapshot().Rules[tr.ID]
		s.evaluate(t.Context(), evaluateFunc(func(context.Context, MonitorRequest) (string, error) { return result, nil }), m, rule, Clip{})
	}
	if len(store.state.Feed) != 1 || store.state.Feed[0].Body != "OKR dashboard changed." {
		t.Fatalf("narration repeated: %+v", store.state.Feed)
	}
}

func TestMediaUsesFreshNonOverlappingClips(t *testing.T) {
	var media Media
	now := time.Now()
	media.Audio(make([]byte, audioBytes/2), now)
	media.Audio(make([]byte, audioBytes/2), now.Add(time.Second))
	media.screen([]byte{1}, now)
	media.screen([]byte{2}, now.Add(time.Second/2))
	media.screen([]byte{3}, now.Add(time.Second))
	audio, vision := media.take(now.Add(time.Second))
	if len(audio.PCM) != 0 || len(vision.Images) != 2 || vision.Images[1][0] != 3 {
		t.Fatalf("audio continuity or frame cadence violated: %d %+v", len(audio.PCM), vision.Images)
	}
	media.Audio(make([]byte, audioBytes/2), now.Add(time.Second+20*time.Millisecond))
	audio, vision = media.take(now.Add(time.Second + 20*time.Millisecond))
	if len(audio.PCM) != audioBytes || len(vision.Images) != 0 {
		t.Fatalf("clip is incomplete or reused: %d %+v", len(audio.PCM), vision.Images)
	}
	media.ClearAudio()
	audio, _ = media.take(now.Add(time.Second))
	if len(audio.PCM) != 0 {
		t.Fatal("audio survived closure")
	}
}

type joinSink struct {
	mu      sync.Mutex
	n       int
	receipt task.Task
}

func (m *joinSink) Submit(_ context.Context, text string, origin task.Origin, opts task.SubmitOptions) (task.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	if m.n == 1 {
		m.receipt = task.Task{ID: "task-1", Owner: opts.Owner, Origin: origin, State: task.Running, Objective: text}
		return m.receipt, nil
	}
	out := m.receipt
	out.Joined = true
	return out, nil
}

func (m *joinSink) Get(id task.ID) (task.Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.receipt.ID != id {
		return task.Task{}, false
	}
	return m.receipt, true
}

func TestJoinedTriggerStillPublishesItsResult(t *testing.T) {
	s, store, now := setup(t)
	sink := &joinSink{}
	s.Tasks = sink
	first := create(t, s, domain.TriggerSchedule, "0 9 * * *")
	second := create(t, s, domain.TriggerSchedule, "0 10 * * *")
	snap := s.Snapshot()
	if err := s.fire(t.Context(), snap.Rules[first], *now, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.fire(t.Context(), snap.Rules[second], *now, "", ""); err != nil {
		t.Fatal(err)
	}
	if sink.n != 2 {
		t.Fatalf("submits = %d, want 2", sink.n)
	}
	sink.mu.Lock()
	sink.receipt.State = task.Completed
	sink.receipt.Result = "The review is clean."
	sink.receipt.UpdatedAt = *now
	done := sink.receipt
	sink.mu.Unlock()
	if err := s.ObserveTask(t.Context(), task.Event{Task: done, Kind: "result"}); err != nil {
		t.Fatal(err)
	}
	if len(store.state.Feed) != 2 {
		t.Fatalf("feed = %+v", store.state.Feed)
	}
	seen := map[domain.FeedID]bool{}
	for _, item := range store.state.Feed {
		if item.Body != "The review is clean." {
			t.Fatalf("feed item %+v", item)
		}
		seen[item.ID] = true
	}
	if !seen["result:task-1"] || !seen[domain.FeedID("result:task-1:"+string(second))] {
		t.Fatalf("feed ids = %+v", store.state.Feed)
	}
	if store.state.Rules[first].Trigger.LastOutcome != "The review is clean." || store.state.Rules[second].Trigger.LastOutcome != "The review is clean." {
		t.Fatalf("outcomes = %q / %q", store.state.Rules[first].Trigger.LastOutcome, store.state.Rules[second].Trigger.LastOutcome)
	}
}

type speechTasks struct {
	task task.Task
}

func (s *speechTasks) Submit(context.Context, string, task.Origin, task.SubmitOptions) (task.Task, error) {
	return task.Task{}, nil
}

func (s *speechTasks) Get(id task.ID) (task.Task, bool) {
	return s.task, s.task.ID == id
}

func TestNeedsSpeechForNoticesAndUnheardRuns(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	store := &memoryStore{state: State{Feed: []domain.FeedItem{
		{ID: "reminder-1", Body: "Stand up.", CreatedAt: now},
		{ID: "result:filed", Body: "Already filed.", CreatedAt: now},
		{ID: "blank", Body: "  ", CreatedAt: now},
	}}}
	s, err := New(t.Context(), Config{Store: store, Owner: "local", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if !s.NeedsSpeech() {
		t.Fatal("unspoken reminder did not need speech")
	}
	store.state.Feed[0].Spoken = true
	runs := &speechTasks{task: task.Task{ID: "run-1", State: task.Completed, Result: "The timer finished."}}
	store.state.Runs = map[task.ID]domain.Trigger{"run-1": {ID: "trig", Name: "Stand"}}
	s, err = New(t.Context(), Config{Store: store, Owner: "local", Now: func() time.Time { return now }, Tasks: runs})
	if err != nil {
		t.Fatal(err)
	}
	if !s.NeedsSpeech() {
		t.Fatal("unheard timer did not need speech")
	}
	runs.task.Heard = true
	if s.NeedsSpeech() {
		t.Fatal("a heard timer still needs speech")
	}
}

func TestReminderPauseResumeAndTermination(t *testing.T) {
	ctx := t.Context()
	for _, repeat := range []Recurrence{Once, Daily, Weekly, Weekdays} {
		t.Run(string(repeat), func(t *testing.T) {
			s, store, now := setup(t)
			due := now.Add(24 * time.Hour)
			r, err := s.scheduleReminder(ctx, due.Format(time.RFC3339), "Tea", "Asia/Shanghai", repeat)
			if err != nil {
				t.Fatal(err)
			}
			stale := store.state.Rules[r.ID]
			tick := func(at time.Time, want int) {
				t.Helper()
				*now = at
				if _, err := s.tick(ctx, *now); err != nil || len(store.state.Feed) != want {
					t.Fatalf("at %s got %d notices, want %d, err=%v", at, len(store.state.Feed), want, err)
				}
			}
			tick(due.Add(-time.Second), 0)
			if repeat != Once {
				if err := s.Enable(ctx, r.ID, false); err != nil {
					t.Fatal(err)
				}
				tick(due.Add(time.Hour), 0)
				if err := s.Enable(ctx, r.ID, true); err != nil {
					t.Fatal(err)
				}
				tick(*now, 0)
				due = store.state.Rules[r.ID].Trigger.NextFire
				if !due.After(*now) {
					t.Fatal("resume replayed paused occurrence")
				}
			}
			tick(due, 1)
			tick(due, 1)
			tr := store.state.Rules[r.ID].Trigger
			if repeat == Once {
				if tr.Enabled || !tr.NextFire.IsZero() || s.Enable(ctx, r.ID, true) == nil {
					t.Fatal("one-shot rearmed")
				}
			} else if !tr.Enabled || !tr.NextFire.After(due) {
				t.Fatal("recurrence stopped")
			}
			if err := s.Delete(ctx, r.ID); err != nil {
				t.Fatal(err)
			}
			if err := s.fire(ctx, stale, due, "", ""); err != nil {
				t.Fatal(err)
			}
			tick(due.Add(10*24*time.Hour), 1)
		})
	}
}
