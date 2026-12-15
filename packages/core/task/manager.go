package task

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/gateway"
)

var (
	ErrNotFound = errors.New("task was not found")
	ErrInactive = errors.New("task is no longer active")
	ErrRequest  = errors.New("the request is no longer pending")
)

// Store durably upserts task receipts. It must commit SaveTask atomically.
type Store interface {
	LoadTasks(context.Context) ([]Task, error)
	SaveTask(context.Context, Task) error
}

// Worker executes an accepted task. The daemon supplies the Main Agent worker.
// Workers can dispatch multiple gateway turns before returning one final result.
type Worker func(context.Context, *Execution) (Result, error)

type Result struct {
	Text      string
	Artifacts []Artifact
}

// Reattach verifies every persisted target before returning a worker that
// observes existing delegated work. It must never replay a submitted turn.
type Reattach func(context.Context, Task) (Worker, error)

type Config struct {
	Gateway     gateway.Gateway
	Store       Store
	Worker      Worker
	Reattach    Reattach
	MaxActive   int
	MaxPerOwner int
	ClaimTTL    time.Duration
	Now         func() time.Time
	// PermissionCeiling caps grants at Reject, Once, Task, or Always. An empty ceiling is unrestricted.
	PermissionCeiling Grant
	// TaskGrantTTL limits how long a task grant lasts. A non-positive value gives it the task's lifetime.
	TaskGrantTTL time.Duration
	// OnWork records the instruction before Submit or Update runs, so a
	// session journal can write the user row before gateway events arrive.
	OnWork func(agent string, work gateway.Work)
}

type scope struct{ owner, conversation string }

type sessionApproval struct {
	at      time.Time
	version uint64
}

type target struct{ agent, session string }

// audience is one conversation waiting on a receipt. It lives in process
// memory so a joined caller can hear the result without a second task.
type audience struct {
	id       string
	notified bool
	heard    bool
	lease    claim
}

type runtimeTask struct {
	Task
	opts            SubmitOptions
	cancel          context.CancelFunc
	slot            bool
	targets         map[target]bool
	asks            []*request
	allowed         bool
	allowedAt       time.Time
	approvalVersion uint64
	audiences       []audience
}

func (t *runtimeTask) addAudience(conversationID string) {
	if conversationID == "" {
		return
	}
	for _, aud := range t.audiences {
		if aud.id == conversationID {
			return
		}
	}
	t.audiences = append(t.audiences, audience{id: conversationID})
}

func (t *runtimeTask) multiAudience() bool { return len(t.audiences) > 1 }

func (t *runtimeTask) view() Task {
	out := cloneTask(t.Task)
	if len(t.audiences) == 0 {
		return out
	}
	out.Audiences = make([]string, len(t.audiences))
	for i, aud := range t.audiences {
		out.Audiences[i] = aud.id
	}
	return out
}

type Runtime struct {
	mu      sync.Mutex
	cfg     Config
	ctx     context.Context
	cancel  context.CancelFunc
	stop    func()
	workers sync.WaitGroup
	closed  bool
	// held refuses new work while a packaged host asks whether this daemon can exit.
	held            bool
	tasks           map[ID]*runtimeTask
	order           []ID
	grants          map[scope]sessionApproval
	dirty           map[ID]bool
	decisionVersion uint64
	claims          map[ID]claim
	subs            map[uint64]func(Event)
	next            uint64
}

var _ Manager = (*Runtime)(nil)

// NewManager restores receipts and resumes only delegation verified by Reattach.
func NewManager(ctx context.Context, cfg Config) (*Runtime, error) {
	if cfg.PermissionCeiling != "" && grantRank(cfg.PermissionCeiling) == 0 {
		return nil, fmt.Errorf("invalid permission ceiling %q", cfg.PermissionCeiling)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	cfg.MaxActive = max(1, cfg.MaxActive)
	cfg.MaxPerOwner = max(1, cfg.MaxPerOwner)
	if cfg.ClaimTTL <= 0 {
		cfg.ClaimTTL = 30 * time.Second
	}
	lifetime, cancel := context.WithCancel(ctx)
	m := &Runtime{
		cfg: cfg, ctx: lifetime, cancel: cancel,
		tasks: make(map[ID]*runtimeTask), grants: make(map[scope]sessionApproval), dirty: make(map[ID]bool),
		claims: make(map[ID]claim), subs: make(map[uint64]func(Event)),
	}
	recovered, err := m.restore(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	if cfg.Gateway != nil {
		m.stop = cfg.Gateway.Subscribe(m.onGatewayEvent)
	}
	m.mu.Lock()
	for _, id := range m.order {
		if work := recovered[id]; work != nil {
			m.startLocked(m.tasks[id], work)
		}
	}
	if cfg.Store != nil {
		m.workers.Go(m.retryCheckpoints)
	}
	m.mu.Unlock()
	return m, nil
}

func (m *Runtime) restore(ctx context.Context) (map[ID]Worker, error) {
	recovered := make(map[ID]Worker)
	if m.cfg.Store == nil {
		return recovered, nil
	}
	tasks, err := m.cfg.Store.LoadTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("load task receipts: %w", err)
	}
	slices.SortStableFunc(tasks, func(a, b Task) int { return a.CreatedAt.Compare(b.CreatedAt) })
	for _, t := range tasks {
		if _, exists := m.tasks[t.ID]; exists || t.ID == "" {
			return nil, errors.New("invalid persisted task ID")
		}
		if !t.State.Terminal() {
			t.Permission, t.Input = nil, nil
			switch {
			case t.State == Cancelling:
				t.State = Cancelled
			case (t.State == Delegated || t.State == Finalizing) && m.cfg.Reattach != nil && len(t.Agents) != 0 && len(t.Sessions) != 0:
				work, err := m.cfg.Reattach(ctx, cloneTask(t))
				if err != nil || work == nil {
					slog.Error("Task could not be reattached", "task_id", t.ID)
				} else {
					recovered[t.ID] = work
				}
			}
			if t.State != Cancelled && recovered[t.ID] == nil {
				t.State, t.Error = Failed, "Orb restarted before this task could be recovered."
			}
			t.UpdatedAt = m.cfg.Now()
			if err := m.save(ctx, t); err != nil {
				return nil, err
			}
		}
		m.order = append(m.order, t.ID)
		m.tasks[t.ID] = &runtimeTask{Task: cloneTask(t), targets: make(map[target]bool)}
	}
	return recovered, nil
}

func (m *Runtime) Submit(ctx context.Context, objective string, origin Origin, opts SubmitOptions) (Task, error) {
	objective = strings.TrimSpace(objective)
	if objective == "" {
		return Task{}, errors.New("a task objective is required")
	}
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}
	if opts.Agent == "" && m.cfg.Worker == nil {
		return Task{}, errors.New("the Main Agent is unavailable")
	}
	if opts.Agent != "" {
		if _, ok := m.port(opts.Agent); !ok {
			return Task{}, errors.New("the requested agent is unavailable")
		}
	}
	opts.Conversation = tail(opts.Conversation, 2000)
	now := m.cfg.Now()
	m.mu.Lock()
	if m.closed || m.held || m.ctx.Err() != nil {
		m.mu.Unlock()
		return Task{}, gateway.ErrClosed
	}
	// Unpinned work joins an in-flight task with the same owner and objective.
	// Pinned work keeps its own receipt. The match is trim, collapsed
	// whitespace, and case fold, same as goal.FoldTitle.
	if opts.Agent == "" {
		if match := m.findInFlight(opts.Owner, objective, opts.RequiredWorker); match != nil {
			match.addAudience(opts.ConversationID)
			out := match.view()
			out.Joined = true
			id := match.ID
			m.mu.Unlock()
			slog.Debug("joined in-flight task", "task_id", id, "in_flight_task_id", id)
			return out, nil
		}
	}
	t := Task{ID: ID(rand.Text()), Objective: objective, Request: strings.TrimSpace(opts.Request), Owner: opts.Owner, Origin: origin,
		ConversationID: opts.ConversationID, State: Queued, CreatedAt: now, UpdatedAt: now}
	if err := m.save(ctx, t); err != nil {
		m.mu.Unlock()
		return Task{}, err
	}
	created := &runtimeTask{Task: t, opts: opts, targets: make(map[target]bool)}
	created.addAudience(opts.ConversationID)
	m.tasks[t.ID] = created
	m.order = append(m.order, t.ID)
	m.mu.Unlock()
	m.emit(Event{Task: t, Kind: "created"})
	m.schedule()
	return t, nil
}

func (m *Runtime) schedule() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.held || m.ctx.Err() != nil {
		return
	}
	owners := make(map[string]int)
	active := 0
	for _, t := range m.tasks {
		if t.slot {
			active++
			owners[t.Owner]++
		}
	}
	for _, id := range m.order {
		t := m.tasks[id]
		if active == m.cfg.MaxActive {
			break
		}
		if t.State != Queued || owners[t.Owner] >= m.cfg.MaxPerOwner {
			continue
		}
		t.State, t.slot = Running, true
		m.checkpointLocked(t)
		active++
		owners[t.Owner]++
		worker := m.cfg.Worker
		if t.opts.Agent != "" {
			worker = runPinned
		}
		m.startLocked(t, worker)
	}
}

func (m *Runtime) startLocked(t *runtimeTask, run Worker) {
	ctx, cancel := context.WithCancel(m.ctx)
	t.cancel = cancel
	start := cloneTask(t.Task)
	exec := &Execution{manager: m, Task: start, Options: t.opts}
	m.workers.Go(func() {
		defer cancel()
		m.emit(Event{Task: start, Kind: "state"})
		if err := ctx.Err(); err != nil {
			m.finish(start.ID, Result{}, err)
			return
		}
		result, err := run(ctx, exec)
		m.finish(start.ID, result, err)
	})
}

func (m *Runtime) finish(id ID, result Result, err error) {
	m.mu.Lock()
	t := m.tasks[id]
	if t == nil || t.State.Terminal() {
		m.mu.Unlock()
		return
	}
	// Closing the manager cancels worker contexts. That is not a user
	// cancellation: leave the receipt non-terminal so the next start can
	// fail or reattach it (qwen-audio-agent task-recovery.mjs), unless the
	// worker already produced an outcome or the user had asked to cancel.
	stopping := m.closed || m.ctx.Err() != nil
	if stopping && t.State != Cancelling && err != nil && errors.Is(err, context.Canceled) {
		m.mu.Unlock()
		return
	}
	t.slot, t.cancel, t.asks = false, nil, nil
	t.allowed, t.allowedAt = false, time.Time{}
	t.Permission, t.Input = nil, nil
	switch {
	case t.State == Cancelling || errors.Is(err, context.Canceled):
		t.State = Cancelled
	case err != nil:
		t.State, t.Error = Failed, "The agent could not complete this task."
	default:
		t.State, t.Result, t.Artifacts = Completed, result.Text, slices.Clone(result.Artifacts)
	}
	snapshot := m.checkpointLocked(t)
	m.mu.Unlock()
	if stopping {
		return
	}
	m.emit(Event{Task: snapshot, Kind: "result"})
	m.schedule()
}

func (m *Runtime) Get(id ID) (Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.tasks[id]; t != nil {
		return t.view(), true
	}
	return Task{}, false
}

func (m *Runtime) List() []Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]Task, 0, len(m.order))
	for _, id := range m.order {
		list = append(list, m.tasks[id].view())
	}
	return list
}

func (m *Runtime) Subscribe(fn func(Event)) func() {
	m.mu.Lock()
	m.next++
	id := m.next
	m.subs[id] = fn
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		delete(m.subs, id)
		m.mu.Unlock()
	}
}

func (m *Runtime) emit(event Event) {
	m.mu.Lock()
	listeners := make([]func(Event), 0, len(m.subs))
	for _, fn := range m.subs {
		listeners = append(listeners, fn)
	}
	m.mu.Unlock()
	for _, fn := range listeners {
		copy := event
		copy.Task = cloneTask(event.Task)
		fn(copy)
	}
}

// HoldAdmission refuses new tasks and reports whether any task is still
// non-terminal. A true result means the caller must ReleaseAdmission.
// A false result leaves admission closed until ReleaseAdmission or Close,
// so a task cannot start after the caller has observed an idle daemon.
func (m *Runtime) HoldAdmission() (live bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.held = true
	for _, t := range m.tasks {
		if t != nil && !t.State.Terminal() {
			return true
		}
	}
	return false
}

// ReleaseAdmission reopens task admission after HoldAdmission found live work.
func (m *Runtime) ReleaseAdmission() {
	m.mu.Lock()
	was := m.held
	m.held = false
	m.mu.Unlock()
	if was {
		m.schedule()
	}
}

func (m *Runtime) Close() {
	m.mu.Lock()
	m.closed = true
	m.cancel()
	m.mu.Unlock()
	if m.stop != nil {
		m.stop()
	}
	m.workers.Wait()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.ctx), 5*time.Second)
	defer cancel()
	if err := m.Flush(ctx); err != nil {
		slog.Error("Task checkpoints could not be saved before shutdown")
	}
}

// Flush retries the latest version of any receipt whose checkpoint failed.
func (m *Runtime) Flush(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []error
	for id := range m.dirty {
		if err := m.save(ctx, m.tasks[id].Task); err != nil {
			errs = append(errs, err)
		} else {
			delete(m.dirty, id)
		}
	}
	return errors.Join(errs...)
}

func (m *Runtime) retryCheckpoints() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
			_ = m.Flush(ctx)
			cancel()
		}
	}
}

func (m *Runtime) save(ctx context.Context, task Task) error {
	if m.cfg.Store != nil {
		if err := m.cfg.Store.SaveTask(ctx, cloneTask(task)); err != nil {
			return fmt.Errorf("save task receipt: %w", err)
		}
	}
	return nil
}

func (m *Runtime) checkpointLocked(task *runtimeTask) Task {
	task.UpdatedAt = m.cfg.Now()
	snapshot := cloneTask(task.Task)
	if err := m.save(context.WithoutCancel(m.ctx), snapshot); err != nil {
		m.dirty[task.ID] = true
		slog.Error("Task checkpoint failed", "task_id", task.ID)
	} else {
		delete(m.dirty, task.ID)
	}
	return snapshot
}

// findInFlight returns the oldest non-terminal unpinned task for owner whose
// objective matches after trim, collapsed whitespace, and case fold.
// The caller holds m.mu.
func (m *Runtime) findInFlight(owner, objective, worker string) *runtimeTask {
	folded := foldObjective(objective)
	if folded == "" {
		return nil
	}
	for _, id := range m.order {
		t := m.tasks[id]
		if t.Owner != owner || t.opts.Agent != "" || !strings.EqualFold(t.opts.RequiredWorker, worker) || t.State.Terminal() {
			continue
		}
		if foldObjective(t.Objective) == folded {
			return t
		}
	}
	return nil
}

// foldObjective is trim, collapsed whitespace, and case fold.
func foldObjective(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(text)), " "))
}

func cloneTask(t Task) Task {
	t.Agents, t.Sessions, t.Artifacts = slices.Clone(t.Agents), slices.Clone(t.Sessions), slices.Clone(t.Artifacts)
	t.Audiences = slices.Clone(t.Audiences)
	if t.Permission != nil {
		p := *t.Permission
		t.Permission = &p
	}
	if t.Input != nil {
		i := *t.Input
		i.Options = slices.Clone(i.Options)
		t.Input = &i
	}
	return t
}

func tail(s string, limit int) string {
	runes := []rune(s)
	if len(runes) > limit {
		return string(runes[len(runes)-limit:])
	}
	return s
}

func (m *Runtime) port(id string) (gateway.Port, bool) {
	if m.cfg.Gateway == nil {
		return nil, false
	}
	return m.cfg.Gateway.Port(id)
}
