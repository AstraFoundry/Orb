package plugin

import (
	"errors"
	"fmt"
	"sync"

	"orb.local/core/domain"
)

// Scope is the set of effects a plugin registered. Dispose runs them in
// reverse order, once. A plugin's contributions do not outlive its scope.
type Scope struct {
	mu   sync.Mutex
	done bool
	fns  []func() error
}

// Add registers a dispose function. On a scope that is already disposed,
// the function runs immediately.
func (s *Scope) Add(dispose func() error) {
	if dispose == nil || s == nil {
		return
	}
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		_ = dispose()
		return
	}
	s.fns = append(s.fns, dispose)
	s.mu.Unlock()
}

// Dispose runs the functions last-added first, joins their errors, and
// does nothing on a later call.
func (s *Scope) Dispose() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	s.done = true
	fns := s.fns
	s.fns = nil
	s.mu.Unlock()
	var errs []error
	for i := len(fns) - 1; i >= 0; i-- {
		if err := fns[i](); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Host keeps one live scope per plugin. Swap builds the next generation
// in a fresh scope and installs it only when stage succeeds. Staging is
// serialized per plugin and runs outside the host lock, so a slow plugin
// does not block the others.
type Host struct {
	mu    sync.Mutex
	live  map[domain.PluginID]*Scope
	gates map[domain.PluginID]*sync.Mutex
}

func (h *Host) gate(id domain.PluginID) *sync.Mutex {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.gates == nil {
		h.gates = map[domain.PluginID]*sync.Mutex{}
	}
	g := h.gates[id]
	if g == nil {
		g = &sync.Mutex{}
		h.gates[id] = g
	}
	return g
}

// Swap calls stage with a fresh scope. If stage fails, that scope is
// disposed and the live one stays. If stage succeeds, the fresh scope
// becomes live and the previous one is disposed. stage runs outside the
// host lock. Two swaps of the same plugin run one at a time.
func (h *Host) Swap(id domain.PluginID, stage func(*Scope) error) error {
	if h == nil {
		return fmt.Errorf("plugin: no host")
	}
	if id == "" {
		return fmt.Errorf("plugin: missing plugin id")
	}
	if stage == nil {
		return fmt.Errorf("plugin: stage is nil")
	}
	gate := h.gate(id)
	gate.Lock()
	defer gate.Unlock()
	staged := &Scope{}
	if err := stage(staged); err != nil {
		return errors.Join(err, staged.Dispose())
	}
	h.mu.Lock()
	if h.live == nil {
		h.live = map[domain.PluginID]*Scope{}
	}
	old := h.live[id]
	h.live[id] = staged
	h.mu.Unlock()
	if old != nil {
		return old.Dispose()
	}
	return nil
}

// Stop disposes the live scope for id, if there is one.
func (h *Host) Stop(id domain.PluginID) error {
	if h == nil {
		return nil
	}
	gate := h.gate(id)
	gate.Lock()
	defer gate.Unlock()
	h.mu.Lock()
	old := h.live[id]
	delete(h.live, id)
	h.mu.Unlock()
	if old == nil {
		return nil
	}
	return old.Dispose()
}
