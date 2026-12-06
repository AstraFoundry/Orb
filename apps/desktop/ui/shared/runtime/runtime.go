// Package runtime is the boundary between the native UI and Orb's core: it
// holds the latest State snapshot on the main thread and forwards the
// actions views request to the application facade. Core values enter the
// UI only through this package.
package runtime

import (
	"sync"

	"github.com/egoist/mygo"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
)

// Store is the UI's view of Orb. Read State on the main thread; call
// actions through Orb.
type Store struct {
	Orb   application.Orb
	State application.State

	// Dispatch runs a function on the main thread without waiting for it;
	// tests replace it to run without an app loop.
	Dispatch func(func())

	mu      sync.Mutex
	windows []func()
	pending bool
}

// New wraps a facade and takes its first snapshot.
func New(orb application.Orb) *Store {
	s := &Store{Orb: orb, State: orb.Snapshot(), Dispatch: func(fn func()) { go mygo.RunOnMain(fn) }}
	orb.Subscribe(s.changed)
	return s
}

// Watch registers a function that redraws a window when the state changes.
func (s *Store) Watch(invalidate func()) {
	s.mu.Lock()
	s.windows = append(s.windows, invalidate)
	s.mu.Unlock()
}

// changed runs on any goroutine: it schedules one refresh on the main thread.
func (s *Store) changed() {
	s.mu.Lock()
	if s.pending {
		s.mu.Unlock()
		return
	}
	s.pending = true
	s.mu.Unlock()
	s.Dispatch(s.refresh)
}

func (s *Store) refresh() {
	s.mu.Lock()
	s.pending = false
	windows := append([]func(){}, s.windows...)
	s.mu.Unlock()
	s.State = s.Orb.Snapshot()
	for _, w := range windows {
		w()
	}
}

// Refresh takes a new snapshot now, for tests and previews.
func (s *Store) Refresh() { s.State = s.Orb.Snapshot() }

// Copy returns the catalog of the user's language.
func (s *Store) Copy() copy.Catalog { return copy.For(string(s.State.Settings.Language)) }
