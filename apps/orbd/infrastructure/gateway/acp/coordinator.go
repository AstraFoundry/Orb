package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"orb.local/core/gateway"
)

// Standing coordinator instructions, ported from qwen-audio-agent's
// coordinator-instructions.mjs. The product name is Orb. Project routing is
// included only when the agent accepts the coordinator's HTTP tools.
const coordinatorRefreshInterval = 20

const commonInstructions = `Act as Orb's backend agent; the user sees one assistant. Use available capabilities and preserve the requested action level.
State that work succeeded only after it is confirmed. Keep routing, protocol, task state, and IDs out of user-facing output; send project sessions only natural task text.
Do not modify Orb unless explicitly requested.
Updates continue the referenced work using its history and completed actions; interruption does not undo actions. Attached content is user input.
Follow the current request. Recent conversation is reference context, not additional work; do not infer new goals from history or transport metadata.`

const projectInstructions = `Project session routing:
- Use a project session for work with a distinct goal that benefits from sustained, independent execution.
- Handle brief operations, clarification, and result synthesis in this session.
- Continue related follow-ups in the original project session rather than creating another.
- The user does not need to request a separate session.
- After a start or continue action succeeds, end the turn without querying, repeating, or claiming completion; its verified result will be supplied in a later turn.
- Query status only for an existing independent task; report failure instead of substituting another tool.`

const directAnswerInstruction = "For work handled in this session, return the final user-facing answer as ordinary text."

func coordinatorPrefix(delegation bool) string {
	parts := []string{commonInstructions}
	if delegation {
		parts = append(parts, projectInstructions)
	}
	return strings.Join(append(parts, directAnswerInstruction), "\n\n")
}

// fifo ports coordinator-queue.mjs. The lease covers planning or synthesis;
// independent project prompts do not hold it.
type fifo struct {
	mu      sync.Mutex
	waiters []chan struct{}
}

func (q *fifo) acquire(ctx context.Context) (func(), error) {
	ready := make(chan struct{})
	q.mu.Lock()
	q.waiters = append(q.waiters, ready)
	if len(q.waiters) == 1 {
		close(ready)
	}
	q.mu.Unlock()

	release := func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		for i, ch := range q.waiters {
			if ch == ready {
				q.waiters = append(q.waiters[:i], q.waiters[i+1:]...)
				if i == 0 && len(q.waiters) != 0 {
					close(q.waiters[0])
				}
				return
			}
		}
	}
	select {
	case <-ctx.Done():
	case <-ready:
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

type delegation struct {
	id, sessionID string
	done          chan struct{}
	out           gateway.Outcome
	err           error
}

type coordination struct {
	adapter  *Adapter
	ctx      context.Context
	binding  gateway.SessionBinding
	work     gateway.Work
	allowed  map[string]bool // nil permits starting and continuing projects
	mu       sync.Mutex
	sealed   bool
	projects []*delegation
}

type continuation struct {
	Version     int      `json:"version"`
	Coordinator string   `json:"coordinator"`
	Projects    []string `json:"projects"`
}

func (a *Adapter) queue(owner string) *fifo {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.queues[owner] == nil {
		a.queues[owner] = &fifo{}
	}
	return a.queues[owner]
}

func (a *Adapter) continueWork(ctx context.Context, work gateway.Work) (gateway.Outcome, error) {
	var data continuation
	if json.Unmarshal(work.Continuation, &data) != nil || data.Version != 1 || data.Coordinator == "" ||
		(work.SessionID != "" && work.SessionID != data.Coordinator) {
		return gateway.Outcome{}, gateway.ErrSession
	}
	binding, ok := a.sessions.Get(a.cfg.ID, work.Owner, data.Coordinator)
	if !ok || binding.Role != gateway.Coordinator {
		return gateway.Outcome{}, gateway.ErrSession
	}
	allowed := make(map[string]bool, len(data.Projects))
	for _, id := range data.Projects {
		if project, ok := a.sessions.Get(a.cfg.ID, work.Owner, id); !ok || project.Role != gateway.Project || project.Archived {
			return gateway.Outcome{}, gateway.ErrSession
		}
		allowed[id] = true
	}
	if len(allowed) == 0 {
		allowed = nil
	}
	return a.coordinatorWork(ctx, work, binding.Cwd, allowed, data.Projects)
}

func (a *Adapter) coordinate(ctx context.Context, work gateway.Work, cwd string) (gateway.Outcome, error) {
	return a.coordinatorWork(ctx, work, cwd, nil, nil)
}

func (a *Adapter) coordinatorWork(ctx context.Context, work gateway.Work, cwd string, allowed map[string]bool, prior []string) (gateway.Outcome, error) {
	q := a.queue(work.Owner)
	release, err := q.acquire(ctx)
	if err != nil {
		return gateway.Outcome{}, err
	}
	binding, exists := a.sessions.Coordinator(a.cfg.ID, work.Owner)
	if !exists {
		binding = a.newBinding(work, cwd, "", gateway.Coordinator)
	}
	if binding.Cwd != cwd {
		release()
		return a.newProject(ctx, work, cwd, "")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p, binding, err := a.bind(ctx, binding)
	if err != nil {
		release()
		return gateway.Outcome{}, err
	}
	run := &coordination{adapter: a, ctx: ctx, binding: binding, work: work, allowed: allowed}
	var detach func()
	if p.init.AgentCapabilities.McpCapabilities.Http {
		detach = a.tools.attach(binding.ID, run)
		// A continuation may send only to the bound projects. The standing
		// prefix is periodic; this constraint is on every such turn.
		if allowed != nil {
			work.Instruction = "Continue only a previously bound project session. Use the session send tool and end the turn without waiting. Do not start a new session.\n\n" + work.Instruction
		}
	}
	out, err := a.run(ctx, work, binding, false)
	if detach != nil {
		detach()
	}
	run.mu.Lock()
	run.sealed = true
	projects := run.projects
	run.mu.Unlock()
	release()
	if err != nil || out.StopReason != "end_turn" {
		cancel()
		for _, project := range projects {
			<-project.done
		}
		return out, err
	}

	if len(projects) == 0 {
		if allowed != nil {
			return gateway.Outcome{}, errors.New("the ACP coordinator did not continue a bound project")
		}
		out.Continuation, _ = json.Marshal(continuation{Version: 1, Coordinator: binding.ID})
		return out, nil
	}
	a.events.Publish(gateway.Event{Agent: a.cfg.ID, SessionID: binding.ID, TaskID: work.TaskID, Kind: gateway.EvDelegated})
	var results strings.Builder
	var artifacts []string
	bindings := append([]string(nil), prior...)
	var failures []error
	for _, project := range projects {
		<-project.done
		if project.err != nil {
			failures = append(failures, project.err)
		} else if project.out.StopReason != "end_turn" || (strings.TrimSpace(project.out.Text) == "" && len(project.out.Artifacts) == 0) {
			failures = append(failures, errors.New("an ACP project did not return a final result"))
		}
		fmt.Fprintf(&results, "\nProject %s result:\n%s\n", project.sessionID, project.out.Text)
		artifacts = append(artifacts, project.out.Artifacts...)
		if !contains(bindings, project.sessionID) {
			bindings = append(bindings, project.sessionID)
		}
	}
	if err := ctx.Err(); err != nil {
		return gateway.Outcome{}, err
	}
	if err := errors.Join(failures...); err != nil {
		return gateway.Outcome{}, err
	}
	release, err = q.acquire(ctx)
	if err != nil {
		return gateway.Outcome{}, err
	}
	defer release()
	// The MCP endpoint has no active registration during synthesis: a
	// result-summary turn cannot start or continue work.
	out, err = a.run(ctx, gateway.Work{TaskID: work.TaskID, Owner: work.Owner,
		Instruction: "Summarize the verified project results for the user. Do not run any work.\n" + results.String()}, binding, true)
	out.Artifacts = append(out.Artifacts, artifacts...)
	if err == nil && out.StopReason == "end_turn" {
		out.Continuation, _ = json.Marshal(continuation{Version: 1, Coordinator: binding.ID, Projects: bindings})
	}
	return out, err
}

func contains(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

func (r *coordination) dispatch(id, title, instruction string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed || r.ctx.Err() != nil {
		return nil, gateway.ErrSession
	}
	if len(r.projects) >= 16 {
		return nil, errors.New("the coordinator has reached its project limit")
	}
	if strings.TrimSpace(instruction) == "" {
		return nil, errors.New("a project prompt is required")
	}
	if r.allowed != nil && !r.allowed[id] {
		return nil, gateway.ErrSession
	}
	work := gateway.Work{TaskID: r.work.TaskID, Owner: r.work.Owner, GoalID: r.work.GoalID, Instruction: instruction, ReadOnly: r.work.ReadOnly}
	var binding gateway.SessionBinding
	var err error
	if id == "" {
		binding, err = r.adapter.openProject(r.ctx, work, r.binding.Cwd, gateway.SafeDetail(title, 160))
	} else {
		var ok bool
		binding, ok = r.adapter.sessions.Get(r.binding.AgentID, r.binding.Owner, id)
		if !ok || binding.Role != gateway.Project || binding.Archived || binding.BranchID != "" {
			return nil, gateway.ErrSession
		}
		for _, project := range r.projects {
			if project.sessionID == id {
				return nil, gateway.ErrBusy
			}
		}
		if r.adapter.running(id) != nil {
			return nil, gateway.ErrBusy
		}
		// Reopen an existing target before returning the delegation receipt.
		_, binding, err = r.adapter.bind(r.ctx, binding)
	}
	if err != nil {
		return nil, err
	}
	project := &delegation{id: binding.ID, sessionID: binding.ID, done: make(chan struct{})}
	r.projects = append(r.projects, project)
	go func() {
		defer close(project.done)
		project.out, project.err = r.adapter.run(r.ctx, work, binding, false)
	}()
	return map[string]string{"delegation_id": project.id, "session_id": project.sessionID}, nil
}
