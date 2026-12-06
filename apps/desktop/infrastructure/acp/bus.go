package acp

import (
	"sync"

	"orb.local/core/application"
	"orb.local/core/domain"
)

const eventCap = 1000

// bus is the single event stream. Text chunks are dropped oldest-first once
// eventCap events are waiting, so a slow consumer cannot stall the ACP read
// loop. Permission, turn-ended, failure, and rename events are kept.
type bus struct {
	mu     sync.Mutex
	cond   *sync.Cond
	q      []application.AgentEvent
	closed bool
	stop   chan struct{}
	once   sync.Once
	out    chan application.AgentEvent
}

func newBus() *bus {
	b := &bus{
		stop: make(chan struct{}),
		out:  make(chan application.AgentEvent, 64),
	}
	b.cond = sync.NewCond(&b.mu)
	go b.run()
	return b
}

func (b *bus) events() <-chan application.AgentEvent { return b.out }

func (b *bus) stopBus() {
	b.once.Do(func() {
		close(b.stop)
		b.mu.Lock()
		b.closed = true
		b.cond.Broadcast()
		b.mu.Unlock()
	})
}

func (b *bus) push(ev application.AgentEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if len(b.q) >= eventCap {
		if droppable(ev) {
			if !b.dropOne() {
				return
			}
		} else {
			b.dropOne()
		}
	}
	b.q = append(b.q, ev)
	b.cond.Signal()
}

func (b *bus) dropOne() bool {
	for i, ev := range b.q {
		if droppable(ev) {
			b.q = append(b.q[:i], b.q[i+1:]...)
			return true
		}
	}
	return false
}

func droppable(ev application.AgentEvent) bool {
	if ev.Kind != application.AgentEntry {
		return false
	}
	return ev.Entry.Kind == domain.EntryAgent || ev.Entry.Kind == domain.EntryThought
}

func (b *bus) run() {
	for {
		ev, ok := b.pop()
		if !ok {
			return
		}
		select {
		case b.out <- ev:
		case <-b.stop:
			return
		}
	}
}

func (b *bus) pop() (application.AgentEvent, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.q) == 0 && !b.closed {
		b.cond.Wait()
	}
	if len(b.q) == 0 {
		return application.AgentEvent{}, false
	}
	ev := b.q[0]
	b.q = b.q[1:]
	if len(b.q) == 0 {
		b.q = nil
	}
	return ev, true
}
