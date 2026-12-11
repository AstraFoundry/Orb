package task

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"orb.local/core/gateway"
)

// Execution gives a worker the task receipt and access to its mounted agents.
// It owns neither conversation planning nor the agent's internal work graph.
type Execution struct {
	manager *Runtime
	Task    Task
	Options SubmitOptions
}

// Tasks returns task receipts visible to this worker's owner.
func (e *Execution) Tasks() []Task {
	tasks := e.manager.List()
	return slices.DeleteFunc(tasks, func(t Task) bool { return t.Owner != e.Task.Owner })
}

// Dispatch runs one target turn. Only end_turn is a successful final result.
func (e *Execution) Dispatch(ctx context.Context, agent string, work gateway.Work) (gateway.Outcome, error) {
	port, ok := e.manager.port(agent)
	if !ok {
		return gateway.Outcome{}, errors.New("the requested agent is unavailable")
	}
	work.TaskID, work.Owner = string(e.Task.ID), e.Task.Owner
	if work.Cwd == "" && (work.BranchID == "" || work.SessionID == "") {
		work.Cwd = e.Options.Cwd
	}
	work.Conversation = tail(work.Conversation, 2000)
	if e.manager.cfg.OnWork != nil {
		e.manager.cfg.OnWork(agent, work)
	}
	out, err := port.Submit(ctx, work)
	if err != nil {
		return out, fmt.Errorf("submit agent turn: %w", err)
	}
	switch out.StopReason {
	case "end_turn":
		return out, nil
	case "cancelled", "canceled":
		return out, context.Canceled
	default:
		return out, errors.New("the agent ended the turn without a final result")
	}
}

// Delegate releases the admission slot after independent work is established.
// Attach registers a verified existing target from a recovery worker.
// Reattach must verify the native run before invoking Attach.
func (e *Execution) Attach(agent, session string) {
	e.manager.onGatewayEvent(gateway.Event{TaskID: string(e.Task.ID), Agent: agent, SessionID: session, Kind: gateway.EvSession})
}

func (e *Execution) Delegate() { e.manager.stage(e.Task.ID, Delegated) }

// Finalize signals that the worker is synthesizing the final reply.
func (e *Execution) Finalize() { e.manager.stage(e.Task.ID, Finalizing) }

func runPinned(ctx context.Context, e *Execution) (Result, error) {
	out, err := e.Dispatch(ctx, e.Options.Agent, gateway.Work{
		Instruction: e.Task.Objective, Conversation: e.Options.Conversation,
	})
	if err != nil {
		return Result{}, err
	}
	result := Result{Text: out.Text}
	for _, ref := range out.Artifacts {
		kind := "file"
		if strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
			kind = "link"
		}
		result.Artifacts = append(result.Artifacts, Artifact{Kind: kind, Name: filepath.Base(ref), Ref: ref})
	}
	return result, nil
}

func (m *Runtime) stage(id ID, state State) {
	m.mu.Lock()
	t := m.tasks[id]
	if t == nil || (t.State != Running && !(t.State == Delegated && state == Finalizing)) {
		m.mu.Unlock()
		return
	}
	t.State = state
	if state == Delegated {
		t.slot = false
	}
	snapshot := m.checkpointLocked(t)
	m.mu.Unlock()
	m.emit(Event{Task: snapshot, Kind: "state"})
	m.schedule()
}

func (m *Runtime) Update(ctx context.Context, id ID, instruction string) error {
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		return errors.New("an instruction is required")
	}
	m.mu.Lock()
	t, err := m.activeLocked(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if t.Input != nil {
		inputID := t.Input.ID
		m.mu.Unlock()
		return m.RespondInput(ctx, id, inputID, instruction)
	}
	var dst target
	for route := range t.targets {
		if dst != (target{}) {
			m.mu.Unlock()
			return errors.New("the task has multiple active targets")
		}
		dst = route
	}
	m.mu.Unlock()
	port, ok := m.port(dst.agent)
	if !ok || !port.Describe().Capabilities.WorkUpdates {
		return gateway.ErrUnsupported
	}
	if m.cfg.OnWork != nil {
		m.cfg.OnWork(dst.agent, gateway.Work{TaskID: string(id), SessionID: dst.session, Instruction: instruction})
	}
	return port.Update(ctx, dst.session, instruction)
}

func (m *Runtime) Cancel(ctx context.Context, id ID) error {
	m.mu.Lock()
	t := m.tasks[id]
	if t == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	if t.State == Cancelled || t.State == Cancelling {
		m.mu.Unlock()
		return nil
	}
	if t.State.Terminal() {
		m.mu.Unlock()
		return ErrInactive
	}
	t.State = Cancelling
	if t.cancel == nil {
		t.State = Cancelled
	}
	t.asks, t.Permission, t.Input, t.allowed = nil, nil, nil, false
	targets := make([]target, 0, len(t.targets))
	for dst := range t.targets {
		targets = append(targets, dst)
	}
	cancel := t.cancel
	snapshot := m.checkpointLocked(t)
	m.mu.Unlock()
	m.emit(Event{Task: snapshot, Kind: "state"})
	if cancel != nil {
		defer cancel()
	}
	var errs []error
	for _, dst := range targets {
		if port, ok := m.port(dst.agent); ok {
			if err := port.Cancel(ctx, dst.session); err != nil && !errors.Is(err, gateway.ErrSession) {
				errs = append(errs, fmt.Errorf("cancel agent turn: %w", err))
			}
		}
	}
	return errors.Join(errs...)
}

// planActivity is the current step. A finished plan keeps its last step so
// the objective is not the only remaining line.
func planActivity(steps []gateway.PlanStep) string {
	var last string
	for _, step := range steps {
		text := gateway.SafeDetail(step.Text, 160)
		if text == "" {
			continue
		}
		last = text
		switch strings.ToLower(step.Status) {
		case "", "pending", "in_progress", "running":
			return text
		}
	}
	return last
}

func (m *Runtime) activeLocked(id ID) (*runtimeTask, error) {
	t := m.tasks[id]
	if t == nil {
		return nil, ErrNotFound
	}
	if t.State == Cancelling || t.State == Queued || t.State.Terminal() || m.closed {
		return nil, ErrInactive
	}
	return t, nil
}

func (m *Runtime) onGatewayEvent(event gateway.Event) {
	id := ID(event.TaskID)
	m.mu.Lock()
	t, err := m.activeLocked(id)
	if err != nil {
		m.mu.Unlock()
		return
	}
	pinned := t.opts.Agent != ""
	dst := target{agent: event.Agent, session: event.SessionID}
	switch event.Kind {
	case gateway.EvSession:
		if dst.agent == "" || dst.session == "" || (pinned && dst.agent != t.opts.Agent) {
			m.mu.Unlock()
			return
		}
		t.targets[dst] = true
		if !slices.Contains(t.Agents, dst.agent) {
			t.Agents = append(t.Agents, dst.agent)
		}
		if !slices.Contains(t.Sessions, dst.session) {
			t.Sessions = append(t.Sessions, dst.session)
		}
	case gateway.EvTurnEnded, gateway.EvFailed:
		delete(t.targets, dst)
		t.removeRequests(dst, "")
	case gateway.EvPermissionResolved, gateway.EvInputResolved:
		if event.RequestID != "" {
			t.removeRequests(dst, event.RequestID)
		}
	case gateway.EvPermission, gateway.EvInput:
		m.mu.Unlock()
		m.enqueueRequest(id, dst, event)
		return
	case gateway.EvDelegated:
		// The adapter has released the coordinator lease. Yield admission for
		// every task, including work the Main Agent dispatched.
		// qwen-audio-agent docs/architecture/deep-dive.md §7.
		m.mu.Unlock()
		m.stage(id, Delegated)
		return
	case gateway.EvFinalizing:
		m.mu.Unlock()
		m.stage(id, Finalizing)
		return
	case gateway.EvPlan:
		if !t.targets[dst] {
			m.mu.Unlock()
			return
		}
		if text := planActivity(event.Plan); text != "" {
			t.Activity = text
		}
	case gateway.EvTool:
		if !t.targets[dst] {
			m.mu.Unlock()
			return
		}
		t.Activity = gateway.SafeDetail(event.ToolTitle, 160)
	case gateway.EvThought:
		if !t.targets[dst] {
			m.mu.Unlock()
			return
		}
		t.Activity = ""
	default:
		m.mu.Unlock()
		return
	}
	snapshot := m.checkpointLocked(t)
	m.mu.Unlock()
	m.emit(Event{Task: snapshot, Kind: "activity", SessionID: dst.session})
}
