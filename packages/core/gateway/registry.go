package gateway

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnsupported = errors.New("the agent does not support this operation")
	ErrSession     = errors.New("the agent session is unavailable")
	ErrBusy        = errors.New("the agent session is busy")
	ErrModel       = errors.New("the requested agent model is unavailable")
	ErrClosed      = errors.New("the agent gateway is closed")
)

// Registry mounts ports by stable agent ID and forwards their normalized events.
// Like qwen-audio-agent's availability.mjs, probes update the catalog separately
// from submissions. A failed probe does not remove a port or its sessions.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]*mount
	events  Events
	closed  bool
}

type mount struct {
	port Port
	desc Descriptor
	stop func()
}

var _ Gateway = (*Registry)(nil)

func NewRegistry(ports ...Port) (*Registry, error) {
	registry := &Registry{}
	for _, port := range ports {
		if err := registry.Mount(port); err != nil {
			return nil, errors.Join(err, registry.Close())
		}
	}
	return registry, nil
}

func (r *Registry) Mount(port Port) error {
	desc := port.Describe()
	if strings.TrimSpace(desc.ID) == "" {
		return errors.New("agent ID is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrClosed
	}
	if _, exists := r.entries[desc.ID]; exists {
		return fmt.Errorf("agent %q is already mounted", desc.ID)
	}
	if r.entries == nil {
		r.entries = make(map[string]*mount)
	}
	r.entries[desc.ID] = &mount{port: port, desc: copyDescriptor(desc), stop: port.Subscribe(func(event Event) {
		event.Agent = desc.ID
		r.events.Publish(event)
	})}
	return nil
}

func (r *Registry) Agents() []Descriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	agents := make([]Descriptor, 0, len(r.entries))
	for _, entry := range r.entries {
		agents = append(agents, copyDescriptor(entry.desc))
	}
	slices.SortFunc(agents, func(a, b Descriptor) int { return strings.Compare(a.ID, b.ID) })
	return agents
}

// probeConcurrency bounds how many agents boot for a probe at once.
const probeConcurrency = 3

// Probe checks every mounted agent and returns the results once all are in.
func (r *Registry) Probe(ctx context.Context) []Descriptor { return r.ProbeEach(ctx, nil) }

// ProbeEach is Probe that also reports each agent as its probe settles, so
// a slow or hung agent does not hold back the others.
func (r *Registry) ProbeEach(ctx context.Context, each func(Descriptor)) []Descriptor {
	r.mu.Lock()
	var probes sync.WaitGroup
	// Agents start Node runtimes and load their configuration on boot; a few at a
	// time keeps every probe inside its budget on a busy machine.
	slots := make(chan struct{}, probeConcurrency)
	for id, entry := range r.entries {
		if entry.desc.Availability == Probing {
			continue
		}
		entry.desc.Availability = Probing
		probes.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			desc := entry.port.Health(ctx)
			if desc.Availability == Broken && ctx.Err() == nil {
				// A cold first boot can miss its deadline; try once more.
				desc = entry.port.Health(ctx)
			}
			desc.ID = id
			desc.ProbedAt = time.Now()
			r.mu.Lock()
			entry.desc = copyDescriptor(desc)
			r.mu.Unlock()
			if each != nil {
				each(copyDescriptor(desc))
			}
		})
	}
	r.mu.Unlock()
	probes.Wait()
	return r.Agents()
}

func (r *Registry) Port(agentID string) (Port, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if entry := r.entries[agentID]; entry != nil {
		return entry.port, true
	}
	return nil, false
}

func (r *Registry) Subscribe(fn func(Event)) func() { return r.events.Subscribe(fn) }

func (r *Registry) Close() error {
	r.mu.Lock()
	entries := r.entries
	r.entries, r.closed = nil, true
	r.mu.Unlock()

	var errs []error
	for id, entry := range entries {
		entry.stop()
		if err := entry.port.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close agent %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func copyDescriptor(desc Descriptor) Descriptor {
	desc.Capabilities.Modes = slices.Clone(desc.Capabilities.Modes)
	desc.Capabilities.Models = slices.Clone(desc.Capabilities.Models)
	return desc
}

// Events is the common in-process event fanout for gateway ports. Subscribers
// may invoke other port methods. Adapters publish outside their own locks.
type Events struct {
	mu   sync.Mutex
	next uint64
	subs map[uint64]func(Event)
}

func (e *Events) Subscribe(fn func(Event)) func() {
	e.mu.Lock()
	if e.subs == nil {
		e.subs = make(map[uint64]func(Event))
	}
	e.next++
	id := e.next
	e.subs[id] = fn
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		delete(e.subs, id)
		e.mu.Unlock()
	}
}

func (e *Events) Publish(event Event) {
	if event.At.IsZero() {
		event.At = time.Now()
	}
	e.mu.Lock()
	listeners := make([]func(Event), 0, len(e.subs))
	for _, fn := range e.subs {
		listeners = append(listeners, fn)
	}
	e.mu.Unlock()
	for _, fn := range listeners {
		snapshot := event
		snapshot.Options = slices.Clone(event.Options)
		snapshot.Plan = slices.Clone(event.Plan)
		snapshot.Diffs = slices.Clone(event.Diffs)
		fn(snapshot)
	}
}
