package application

import (
	"sync"
	"time"
)

// notifyWindow is the coalesce interval. A burst of updates notifies once.
const notifyWindow = 16 * time.Millisecond

type hub struct {
	mu        sync.Mutex
	st        State
	subs      map[uint64]func()
	next      uint64
	clock     Clock
	scheduled bool
}

func newHub(clock Clock, st State) *hub {
	if clock == nil {
		clock = wallClock{}
	}
	return &hub{st: st, subs: map[uint64]func(){}, clock: clock}
}

func (h *hub) snapshot() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return cloneState(h.st)
}

func (h *hub) update(fn func(*State)) {
	h.mu.Lock()
	fn(&h.st)
	h.scheduleLocked()
	h.mu.Unlock()
}

func (h *hub) replace(st State) {
	h.mu.Lock()
	h.st = st
	h.scheduleLocked()
	h.mu.Unlock()
}

func (h *hub) subscribe(fn func()) func() {
	h.mu.Lock()
	id := h.next
	h.next++
	h.subs[id] = fn
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		delete(h.subs, id)
		h.mu.Unlock()
	}
}

// scheduleLocked starts one flush if one is not already waiting.
// The caller holds h.mu. Subscribers run outside the lock.
func (h *hub) scheduleLocked() {
	if h.scheduled {
		return
	}
	h.scheduled = true
	clock := h.clock
	go func() {
		<-clock.After(notifyWindow)
		h.mu.Lock()
		h.scheduled = false
		fns := make([]func(), 0, len(h.subs))
		for _, fn := range h.subs {
			fns = append(fns, fn)
		}
		h.mu.Unlock()
		for _, fn := range fns {
			fn()
		}
	}()
}
