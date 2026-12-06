package application

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/domain"
)

type manualClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []manualWaiter
}

type manualWaiter struct {
	at time.Time
	ch chan time.Time
}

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
	for _, w := range c.waiters {
		if !w.at.After(now) {
			due = append(due, w)
		} else {
			keep = append(keep, w)
		}
	}
	c.waiters = keep
	c.mu.Unlock()
	for _, w := range due {
		w.ch <- now
	}
}

func (c *manualClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

func TestHubCoalescesAndCopies(t *testing.T) {
	clock := &manualClock{now: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	h := newHub(clock, State{})
	var n atomic.Int32
	h.subscribe(func() { n.Add(1) })
	h.update(func(st *State) {
		st.Facts = append(st.Facts, domain.Fact{ID: "f1", Text: "likes tea"})
	})
	h.update(func(st *State) { st.Onboarded = true })
	if n.Load() != 0 {
		t.Fatalf("notified immediately: %d", n.Load())
	}
	dead := time.Now().Add(time.Second)
	for clock.pending() == 0 && time.Now().Before(dead) {
		time.Sleep(time.Millisecond)
	}
	if clock.pending() == 0 {
		t.Fatal("notify timer was not armed")
	}
	clock.Advance(notifyWindow)
	waitN := time.Now().Add(time.Second)
	for n.Load() < 1 && time.Now().Before(waitN) {
		time.Sleep(time.Millisecond)
	}
	if n.Load() != 1 {
		t.Fatalf("notifications = %d, want 1", n.Load())
	}
	clock.Advance(notifyWindow)
	time.Sleep(20 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatalf("burst notified %d times", n.Load())
	}

	snap := h.snapshot()
	snap.Facts[0].Text = "changed"
	snap.Facts = append(snap.Facts, domain.Fact{ID: "f2"})
	again := h.snapshot()
	if len(again.Facts) != 1 || again.Facts[0].Text != "likes tea" || !again.Onboarded {
		t.Fatalf("snapshot alias %#v", again.Facts)
	}
}
