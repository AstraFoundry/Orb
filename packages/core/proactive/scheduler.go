package proactive

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/task"
)

// Rule adds daemon scheduling and monitor settings to the desktop projection.
type Rule struct {
	Trigger       domain.Trigger
	Repeat        Recurrence
	TimeZone      string
	Monitor       MonitorOptions
	Fingerprint   string
	Revision      string
	AwaitingClear bool
	CooldownUntil time.Time
	// Subscription marks a trigger the Main Agent armed for itself; only
	// those may it remove (ADR 024).
	Subscription bool
}

// State is the committed scheduler snapshot. Feed items and trigger transitions
// are saved together, so a recovered reminder keeps its original delivery ID.
type State struct {
	Rules map[domain.TriggerID]Rule
	Feed  []domain.FeedItem
	Runs  map[task.ID]domain.Trigger
}

type Store interface {
	Load(context.Context) (State, error)
	Save(context.Context, State) error
}

type Watcher interface {
	Fingerprint(context.Context, domain.TriggerKind, string) (fingerprint, excerpt string, err error)
}

type Submitter interface {
	Submit(context.Context, string, task.Origin, task.SubmitOptions) (task.Task, error)
	Get(task.ID) (task.Task, bool)
}

type Config struct {
	// Allowed gates goal-owned work without changing the user’s enablement.
	Allowed    func(domain.TriggerID) bool
	Store      Store
	Tasks      Submitter
	Watcher    Watcher
	Owner      string
	Now        func() time.Time
	WatchEvery time.Duration
	OnError    func(error)
}

type Scheduler struct {
	Config
	mu      sync.Mutex
	state   State
	overdue map[domain.TriggerID]time.Time
	waiting map[task.ID]string
	// joined records triggers that attached to an in-flight task. They are
	// not part of the persisted state.
	joined  map[task.ID][]domain.Trigger
	kick    chan struct{}
	changed chan struct{}
}

func New(ctx context.Context, cfg Config) (*Scheduler, error) {
	if cfg.Store == nil {
		return nil, errors.New("proactive store is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.WatchEvery <= 0 {
		cfg.WatchEvery = time.Minute
	}
	loaded, err := cfg.Store.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load proactive state: %w", err)
	}
	s := &Scheduler{
		Config: cfg, state: loaded, kick: make(chan struct{}, 1), changed: make(chan struct{}),
		waiting: make(map[task.ID]string), overdue: make(map[domain.TriggerID]time.Time),
	}
	if s.state.Rules == nil {
		s.state.Rules = make(map[domain.TriggerID]Rule)
	}
	now := cfg.Now()
	var overdue []domain.Trigger
	for id, rule := range s.state.Rules {
		tr := rule.Trigger
		if tr.Enabled && isTimed(tr.Kind) && tr.NextFire.IsZero() {
			tr.NextFire, err = nextFire(rule, now, true)
			if err != nil {
				return nil, fmt.Errorf("restore trigger %s: %w", id, err)
			}
			rule.Trigger = tr
			s.state.Rules[id] = rule
		}
		if tr.Enabled && isTimed(tr.Kind) && !tr.NextFire.IsZero() && !tr.NextFire.After(now) {
			overdue = append(overdue, tr)
		}
	}
	slices.SortFunc(overdue, func(a, b domain.Trigger) int {
		if order := a.NextFire.Compare(b.NextFire); order != 0 {
			return order
		}
		return strings.Compare(string(a.ID), string(b.ID))
	})
	for i, tr := range overdue {
		s.overdue[tr.ID] = now.Add(time.Duration(i) * 30 * time.Second)
	}
	return s, nil
}

// Create records a proposal. Trusted host commands arm it with Enable.
func (s *Scheduler) Create(ctx context.Context, rule Rule) (domain.Trigger, error) {
	return s.create(ctx, rule, false)
}

func (s *Scheduler) create(ctx context.Context, rule Rule, armed bool) (domain.Trigger, error) {
	tr := rule.Trigger
	tr.ID, tr.CreatedAt, tr.Enabled = domain.TriggerID(rand.Text()), s.Now(), armed
	tr.NextFire, tr.LastFired, tr.LastOutcome = time.Time{}, time.Time{}, ""
	rule.Trigger, rule.Fingerprint, rule.Revision = tr, "", rand.Text()
	if err := validateRule(rule, tr.CreatedAt); err != nil {
		return domain.Trigger{}, err
	}
	if armed {
		next, err := nextFire(rule, tr.CreatedAt, true)
		if err != nil {
			return domain.Trigger{}, err
		}
		tr.NextFire, rule.Trigger.NextFire = next, next
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.clone()
	next.Rules[tr.ID] = rule
	return tr, s.save(ctx, next)
}

func validateRule(rule Rule, now time.Time) error {
	tr := rule.Trigger
	if strings.TrimSpace(tr.Name) == "" || strings.TrimSpace(tr.Instruction) == "" {
		return errors.New("trigger name and instruction are required")
	}
	switch tr.Kind {
	case domain.TriggerReminder, domain.TriggerSchedule:
		_, err := nextFire(rule, now, true)
		return err
	case domain.TriggerSession:
		_, _, err := sessionSpec(tr.Spec)
		return err
	case domain.TriggerWatchURL, domain.TriggerWatchPath,
		domain.TriggerMonitorScreen, domain.TriggerMonitorAudio:
		if strings.TrimSpace(tr.Spec) == "" {
			return errors.New("trigger target is required")
		}
		return nil
	default:
		return fmt.Errorf("unknown trigger kind %q", tr.Kind)
	}
}

func (s *Scheduler) Enable(ctx context.Context, id domain.TriggerID, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rule, ok := s.state.Rules[id]
	if !ok {
		return errors.New("trigger was not found")
	}
	if rule.Trigger.Enabled == enabled {
		return nil
	}
	if enabled {
		// Resuming a recurring reminder skips occurrences while paused.
		// Restart catch-up for continuously enabled rules is handled by tick.
		first := rule.Repeat == "" || rule.Repeat == Once
		next, err := nextFire(rule, s.Now(), first)
		if err != nil {
			return err
		}
		if rule.Trigger.Kind == domain.TriggerReminder && !rule.Trigger.LastFired.IsZero() &&
			(rule.Repeat == "" || rule.Repeat == Once) {
			return errors.New("the reminder has already fired")
		}
		rule.Trigger.NextFire = next
	} else {
		rule.Trigger.NextFire = time.Time{}
	}
	rule.Trigger.Enabled = enabled
	rule.Fingerprint, rule.Revision = "", rand.Text()
	rule.AwaitingClear, rule.CooldownUntil = false, time.Time{}
	next := s.clone()
	next.Rules[id] = rule
	if err := s.save(ctx, next); err != nil {
		return err
	}
	delete(s.overdue, id)
	return nil
}

func (s *Scheduler) Delete(ctx context.Context, id domain.TriggerID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.clone()
	delete(next.Rules, id)
	if err := s.save(ctx, next); err != nil {
		return err
	}
	delete(s.overdue, id)
	return nil
}

func (s *Scheduler) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clone()
}

// Changed returns a broadcast channel closed on the next successful commit.
func (s *Scheduler) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

func (s *Scheduler) clone() State {
	feed := slices.Clone(s.state.Feed)
	for i := range feed {
		feed[i].Actions = slices.Clone(feed[i].Actions)
	}
	return State{Rules: maps.Clone(s.state.Rules), Feed: feed, Runs: maps.Clone(s.state.Runs)}
}

func (s *Scheduler) save(ctx context.Context, next State) error {
	if err := s.Store.Save(ctx, next); err != nil {
		return fmt.Errorf("save proactive state: %w", err)
	}
	s.state = next
	close(s.changed)
	s.changed = make(chan struct{})
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

func isTimed(kind domain.TriggerKind) bool {
	return kind == domain.TriggerReminder || kind == domain.TriggerSchedule
}

// Run uses a single re-armed timer for scheduled work. Watch polling runs
// independently so a slow URL cannot delay a reminder.
func (s *Scheduler) Run(ctx context.Context) {
	var workers sync.WaitGroup
	if s.Watcher != nil {
		workers.Go(func() { s.runWatches(ctx) })
	}
	defer workers.Wait()
	for ctx.Err() == nil {
		now := s.Now()
		next, err := s.tick(ctx, now)
		if err != nil {
			s.report(err)
			next = now.Add(time.Second)
		}
		if next.IsZero() {
			select {
			case <-ctx.Done():
			case <-s.kick:
			}
			continue
		}
		timer := time.NewTimer(max(0, next.Sub(s.Now())))
		select {
		case <-ctx.Done():
		case <-s.kick:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (s *Scheduler) tick(ctx context.Context, now time.Time) (time.Time, error) {
	var next time.Time
	var due []Rule
	s.mu.Lock()
	for id, rule := range s.state.Rules {
		tr := rule.Trigger
		if !tr.Enabled || !isTimed(tr.Kind) || tr.NextFire.IsZero() {
			continue
		}
		if s.Allowed != nil && !s.Allowed(id) {
			retry := now.Add(time.Minute)
			if next.IsZero() || next.After(retry) {
				next = retry
			}
			continue
		}
		at := tr.NextFire
		if restored := s.overdue[id]; restored.After(at) {
			at = restored
		}
		if !at.After(now) {
			due = append(due, rule)
		} else if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	s.mu.Unlock()
	slices.SortFunc(due, func(a, b Rule) int {
		if order := a.Trigger.NextFire.Compare(b.Trigger.NextFire); order != 0 {
			return order
		}
		return strings.Compare(string(a.Trigger.ID), string(b.Trigger.ID))
	})
	for _, rule := range due {
		if err := s.fire(ctx, rule, now, "", ""); err != nil {
			return next, err
		}
	}
	return next, nil
}

func (s *Scheduler) report(err error) {
	if err != nil && s.OnError != nil {
		s.OnError(err)
	}
}
