package task

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"orb.local/core/gateway"
)

type memStore struct {
	mu    sync.Mutex
	saved []Task
	fail  int
}

func (s *memStore) LoadTasks(context.Context) ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Task(nil), s.saved...), nil
}

func (s *memStore) SaveTask(_ context.Context, task Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail > 0 {
		s.fail--
		return errors.New("disk full")
	}
	for i, previous := range s.saved {
		if previous.ID == task.ID {
			s.saved[i] = task
			return nil
		}
	}
	s.saved = append(s.saved, task)
	return nil
}

func (s *memStore) snapshot(id ID) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range s.saved {
		if task.ID == id {
			return task, true
		}
	}
	return Task{}, false
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock {
	return &clock{now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type fakePort struct {
	desc    gateway.Descriptor
	events  gateway.Events
	mu      sync.Mutex
	submit  func(context.Context, gateway.Work) (gateway.Outcome, error)
	auth    []string
	authErr error
	inputs  []string
	cancels int
}

func (f *fakePort) Describe() gateway.Descriptor              { return f.desc }
func (f *fakePort) Start(context.Context) error               { return nil }
func (f *fakePort) Health(context.Context) gateway.Descriptor { return f.desc }
func (f *fakePort) Submit(ctx context.Context, work gateway.Work) (gateway.Outcome, error) {
	if f.submit != nil {
		return f.submit(ctx, work)
	}
	return gateway.Outcome{SessionID: "sess", StopReason: "end_turn", Text: "ok"}, nil
}
func (f *fakePort) Update(context.Context, string, string) error { return nil }
func (f *fakePort) Cancel(context.Context, string) error {
	f.mu.Lock()
	f.cancels++
	f.mu.Unlock()
	return nil
}
func (f *fakePort) RespondAuthorization(_ context.Context, _, _, optionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.authErr != nil {
		return f.authErr
	}
	f.auth = append(f.auth, optionID)
	return nil
}
func (f *fakePort) RespondInput(_ context.Context, _, _, answer string) error {
	f.mu.Lock()
	f.inputs = append(f.inputs, answer)
	f.mu.Unlock()
	return nil
}
func (f *fakePort) Sessions(context.Context) ([]gateway.SessionInfo, error) { return nil, nil }
func (f *fakePort) Subscribe(fn func(gateway.Event)) func()                 { return f.events.Subscribe(fn) }
func (f *fakePort) Close() error                                            { return nil }
func (f *fakePort) publish(event gateway.Event)                             { f.events.Publish(event) }
func (f *fakePort) auths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auth...)
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func testManager(t *testing.T, cfg Config) *Runtime {
	t.Helper()
	if cfg.Now == nil {
		cfg.Now = newClock().Now
	}
	manager, err := NewManager(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	return manager
}
