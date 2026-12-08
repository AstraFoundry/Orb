package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"orb.local/core/domain"
	"orb.local/core/llm"
)

// planner is the in-process per-goal planning lease. It is not written to
// the goal book. A run holds a goal from attach or open-as-existing until
// that run's dispatch batch for the goal has admitted its branches, and
// releases every lease when the run ends. Admission is enough: the next run
// can read those branches while the admitted agents are still working.
//
// Leases are acquired in goal-id order. A run that needs a goal whose id
// sorts before one it already holds releases the leases it holds, then
// acquires the set in order. Two runs that attach goals in opposite orders
// therefore cannot deadlock.
type planner struct {
	mu    sync.Mutex
	slots map[string]chan struct{}
}

func (p *planner) acquire(ctx context.Context, owner string, id domain.GoalID) (func(), error) {
	if p == nil || id == "" {
		return func() {}, nil
	}
	key := owner + "\x00" + string(id)
	p.mu.Lock()
	if p.slots == nil {
		p.slots = map[string]chan struct{}{}
	}
	slot := p.slots[key]
	if slot == nil {
		slot = make(chan struct{}, 1)
		slot <- struct{}{}
		p.slots[key] = slot
	}
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-slot:
		var once sync.Once
		return func() {
			once.Do(func() { slot <- struct{}{} })
		}, nil
	}
}

// leasePlanning takes the planning lease for every goal this turn attaches
// or reopens before those tool results are built, so a waiter sees the
// branches the previous run already dispatched.
func (r *run) leasePlanning(ctx context.Context, calls []llm.ToolCall) error {
	if r == nil || r.planner == nil || r.goals == nil {
		return nil
	}
	var ids []domain.GoalID
	for _, call := range calls {
		switch call.Name {
		case attachGoalTool.Name:
			if id, ok := goalIDArg(call.Arguments); ok {
				ids = append(ids, id)
			}
		case openGoalTool.Name:
			title := titleArg(call.Arguments)
			if title == "" {
				continue
			}
			existing, found, err := r.sameOutcome(ctx, title)
			if err != nil {
				return err
			}
			if found {
				ids = append(ids, existing.ID)
			}
		}
	}
	return r.holdAll(ctx, ids)
}

func (r *run) holdAll(ctx context.Context, ids []domain.GoalID) error {
	want := uniqueGoals(ids)
	if len(want) == 0 {
		return nil
	}
	if !r.canExtend(want) {
		r.releaseLeases()
	}
	for _, id := range want {
		if _, ok := r.leases[id]; ok {
			continue
		}
		release, err := r.planner.acquire(ctx, r.owner, id)
		if err != nil {
			return err
		}
		if r.leases == nil {
			r.leases = map[domain.GoalID]func(){}
		}
		r.leases[id] = release
		r.leaseOrder = append(r.leaseOrder, id)
	}
	return nil
}

func (r *run) canExtend(want []domain.GoalID) bool {
	if len(r.leaseOrder) == 0 {
		return true
	}
	last := r.leaseOrder[len(r.leaseOrder)-1]
	for _, id := range want {
		if _, held := r.leases[id]; held {
			continue
		}
		if id < last {
			return false
		}
	}
	return true
}

func (r *run) releaseGoal(id domain.GoalID) {
	release, ok := r.leases[id]
	if !ok {
		return
	}
	delete(r.leases, id)
	r.leaseOrder = slices.DeleteFunc(r.leaseOrder, func(held domain.GoalID) bool { return held == id })
	release()
}

func (r *run) releaseLeases() {
	for id, release := range r.leases {
		release()
		delete(r.leases, id)
	}
	r.leaseOrder = nil
}

func (r *run) releaseDispatched(ctx context.Context, calls []llm.ToolCall) {
	seen := map[domain.GoalID]bool{}
	for _, call := range calls {
		if call.Name != dispatchTool.Name {
			continue
		}
		job, _ := r.parse(ctx, call)
		id := domain.GoalID(job.GoalID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		r.releaseGoal(id)
	}
}

func uniqueGoals(ids []domain.GoalID) []domain.GoalID {
	seen := map[domain.GoalID]bool{}
	var out []domain.GoalID
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func goalIDArg(raw string) (domain.GoalID, bool) {
	var input struct {
		GoalID string `json:"goal_id"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return "", false
	}
	id := strings.TrimSpace(input.GoalID)
	if id == "" {
		return "", false
	}
	return domain.GoalID(id), true
}

func titleArg(raw string) string {
	var input struct {
		Title string `json:"title"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return ""
	}
	return strings.TrimSpace(input.Title)
}
