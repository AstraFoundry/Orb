package goal

import (
	"context"
	"slices"
	"sync"
	"time"

	"orb.local/core/domain"
)

// Book is the port the Main Agent uses to keep goals.
type Book interface {
	ListActive(ctx context.Context, owner string) ([]domain.Goal, error)
	Get(ctx context.Context, owner string, id domain.GoalID) (domain.Goal, error)
	Open(ctx context.Context, owner, title, brief, request string) (domain.Goal, error)
	Attach(ctx context.Context, owner string, id domain.GoalID, request domain.GoalRequest) error
	Merge(ctx context.Context, owner string, into domain.GoalID, from []domain.GoalID) (domain.Goal, error)
	UpsertTask(ctx context.Context, owner string, task domain.GoalTask) (domain.GoalTask, error)
	ApplySession(ctx context.Context, owner string, sess domain.Session) error
}

// Memory is an in-memory Book for tests and for the rules themselves.
type Memory struct {
	mu    sync.Mutex
	now   func() time.Time
	goals map[string]map[domain.GoalID]domain.Goal
}

// NewMemory returns an empty book.
func NewMemory() *Memory {
	return &Memory{goals: map[string]map[domain.GoalID]domain.Goal{}, now: time.Now}
}

func (m *Memory) clock() time.Time {
	if m.now != nil {
		return m.now().UTC()
	}
	return time.Now().UTC()
}

func (m *Memory) ownerMap(owner string) map[domain.GoalID]domain.Goal {
	goals := m.goals[owner]
	if goals == nil {
		goals = map[domain.GoalID]domain.Goal{}
		m.goals[owner] = goals
	}
	return goals
}

// ListActive returns goals that are still in play for owner, with every
// branch and the most recent requests.
func (m *Memory) ListActive(_ context.Context, owner string) ([]domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Goal
	for _, g := range m.goals[owner] {
		if !active(g) {
			continue
		}
		g = cloneGoal(g)
		g.Requests = RecentRequests(g.Requests, RecentRequestCap)
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b domain.Goal) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return out, nil
}

// Get returns one goal, including an archived one.
func (m *Memory) Get(_ context.Context, owner string, id domain.GoalID) (domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][id]
	if !ok {
		return domain.Goal{}, ErrNotFound
	}
	return cloneGoal(g), nil
}

// Open records a new goal whose first request is the current objective.
func (m *Memory) Open(_ context.Context, owner, title, brief, request string) (domain.Goal, error) {
	g, err := Open(NewGoalID(), title, brief, request, m.clock())
	if err != nil {
		return domain.Goal{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ownerMap(owner)[g.ID] = g
	return cloneGoal(g), nil
}

// Attach folds a request into an existing goal.
func (m *Memory) Attach(_ context.Context, owner string, id domain.GoalID, request domain.GoalRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][id]
	if !ok {
		return ErrNotFound
	}
	next, err := Attach(g, request, m.clock())
	if err != nil {
		return err
	}
	m.goals[owner][id] = next
	return nil
}

// Merge moves sources into into and archives the sources.
func (m *Memory) Merge(_ context.Context, owner string, into domain.GoalID, from []domain.GoalID) (domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	goals := m.goals[owner]
	dst, ok := goals[into]
	if !ok {
		return domain.Goal{}, ErrNotFound
	}
	sources := make([]domain.Goal, 0, len(from))
	for _, id := range from {
		src, ok := goals[id]
		if !ok {
			return domain.Goal{}, ErrNotFound
		}
		sources = append(sources, src)
	}
	merged, archived, err := Merge(dst, sources, m.clock())
	if err != nil {
		return domain.Goal{}, err
	}
	goals[merged.ID] = merged
	for _, src := range archived {
		goals[src.ID] = src
	}
	return cloneGoal(merged), nil
}

// UpsertTask creates or updates a branch and refreshes the goal's status.
func (m *Memory) UpsertTask(_ context.Context, owner string, task domain.GoalTask) (domain.GoalTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][task.GoalID]
	if !ok {
		return domain.GoalTask{}, ErrNotFound
	}
	next, saved, err := UpsertTask(g, task, m.clock())
	if err != nil {
		return domain.GoalTask{}, err
	}
	m.goals[owner][task.GoalID] = next
	return saved, nil
}

// ApplySession updates every branch of owner that this session carries out.
func (m *Memory) ApplySession(_ context.Context, owner string, sess domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	goals := m.goals[owner]
	for id, g := range goals {
		if next, ok := ApplySession(g, sess, m.clock()); ok {
			goals[id] = next
		}
	}
	return nil
}

func active(g domain.Goal) bool {
	if g.Muted || UserArchived(g) {
		return false
	}
	switch g.Status {
	case domain.GoalArchived, domain.GoalCompleted:
		return false
	default:
		return true
	}
}

func cloneGoal(g domain.Goal) domain.Goal {
	g.Requests = cloneRequests(g.Requests)
	g.Tasks = cloneTasks(g.Tasks)
	g.SessionIDs = append([]domain.SessionID(nil), g.SessionIDs...)
	g.TriggerIDs = append([]domain.TriggerID(nil), g.TriggerIDs...)
	g.Corrections = append([]string(nil), g.Corrections...)
	return g
}

var _ Book = (*Memory)(nil)
