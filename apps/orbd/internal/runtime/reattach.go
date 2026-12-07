package runtime

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/task"
)

// taskObserver is the optional gateway port contract for recovering a turn.
// VerifyTask checks the backend for the original task and native session.
// WaitTask reads its final outcome, including completion between verification
// and observation. Both methods must honor cancellation and never prompt.
// Listing or loading session history alone cannot implement this contract.
type taskObserver interface {
	VerifyTask(ctx context.Context, id task.ID, binding gateway.SessionBinding) error
	WaitTask(ctx context.Context, id task.ID, binding gateway.SessionBinding) (gateway.Outcome, error)
}

type recoveryTarget struct {
	binding  gateway.SessionBinding
	observer taskObserver
}

func reattachTask(sessions *gateway.SessionRegistry, catalog enabledCatalog) task.Reattach {
	return func(ctx context.Context, receipt task.Task) (task.Worker, error) {
		targets, err := recoveryTargets(ctx, sessions, catalog, receipt)
		if err != nil {
			return nil, err
		}
		for _, target := range targets {
			if err := target.observer.VerifyTask(ctx, receipt.ID, target.binding); err != nil {
				return nil, fmt.Errorf("verify original agent turn: %w", err)
			}
		}
		return func(ctx context.Context, exec *task.Execution) (task.Result, error) {
			return observeRecoveredTask(ctx, exec, targets)
		}, nil
	}
}

func recoveryTargets(ctx context.Context, sessions *gateway.SessionRegistry, catalog enabledCatalog, receipt task.Task) ([]recoveryTarget, error) {
	if receipt.State != task.Delegated && receipt.State != task.Finalizing {
		return nil, fmt.Errorf("recover task in state %q: %w", receipt.State, task.ErrInactive)
	}
	if len(receipt.Agents) == 0 || len(receipt.Sessions) == 0 {
		return nil, fmt.Errorf("recover task without targets: %w", gateway.ErrSession)
	}
	if catalog.prefs != nil {
		prefs, err := catalog.prefs()
		if err != nil {
			return nil, fmt.Errorf("read agent preferences for recovery: %w", err)
		}
		catalog.prefs = func() (map[domain.AgentID]bool, error) { return prefs, nil }
	}
	observers := make(map[string]taskObserver, len(receipt.Agents))
	for _, agent := range receipt.Agents {
		if _, exists := observers[agent]; exists {
			continue
		}
		port, ok := catalog.Port(agent)
		if !ok {
			return nil, fmt.Errorf("resolve agent for recovery: %w", gateway.ErrSession)
		}
		observer, ok := port.(taskObserver)
		if !ok {
			return nil, fmt.Errorf("observe existing agent turn: %w", gateway.ErrUnsupported)
		}
		desc := port.Describe()
		if desc.ProbedAt.IsZero() && !supportsSessionRecovery(desc.Capabilities) {
			if err := port.Start(ctx); err != nil {
				return nil, fmt.Errorf("initialize agent for recovery: %w", err)
			}
			desc = port.Describe()
		}
		if !supportsSessionRecovery(desc.Capabilities) {
			return nil, fmt.Errorf("restore native session: %w", gateway.ErrUnsupported)
		}
		observers[agent] = observer
	}

	var targets []recoveryTarget
	seenAgents := make(map[string]bool, len(observers))
	seenSessions := make(map[string]bool, len(receipt.Sessions))
	for _, session := range receipt.Sessions {
		if seenSessions[session] {
			continue
		}
		for _, agent := range receipt.Agents {
			if binding, ok := sessions.Get(agent, receipt.Owner, session); ok {
				targets = append(targets, recoveryTarget{binding, observers[agent]})
				seenAgents[agent], seenSessions[session] = true, true
				break
			}
		}
		if !seenSessions[session] {
			return nil, fmt.Errorf("resolve persisted session for recovery: %w", gateway.ErrSession)
		}
	}
	if len(seenAgents) != len(observers) {
		return nil, fmt.Errorf("recover agent without a persisted session: %w", gateway.ErrSession)
	}
	return targets, nil
}

func supportsSessionRecovery(caps gateway.Capabilities) bool {
	return caps.LoadSession || caps.ResumeSession
}

func observeRecoveredTask(ctx context.Context, exec *task.Execution, targets []recoveryTarget) (task.Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() {
		cancel()
		workers.Wait()
	}()
	type completion struct {
		index int
		out   gateway.Outcome
		err   error
	}
	completions := make(chan completion, len(targets))
	for i, target := range targets {
		exec.Attach(target.binding.AgentID, target.binding.ID)
		workers.Go(func() {
			out, err := target.observer.WaitTask(ctx, exec.Task.ID, target.binding)
			completions <- completion{i, out, err}
		})
	}
	outcomes := make([]gateway.Outcome, len(targets))
	for range targets {
		select {
		case <-ctx.Done():
			return task.Result{}, ctx.Err()
		case completed := <-completions:
			if completed.err != nil {
				return task.Result{}, fmt.Errorf("observe recovered agent turn: %w", completed.err)
			}
			if completed.out.SessionID != targets[completed.index].binding.ID {
				return task.Result{}, fmt.Errorf("agent outcome does not match the recovered session: %w", gateway.ErrSession)
			}
			switch completed.out.StopReason {
			case "end_turn":
				outcomes[completed.index] = completed.out
			case "cancelled", "canceled":
				return task.Result{}, context.Canceled
			default:
				return task.Result{}, fmt.Errorf("recovered agent turn ended with stop reason %q", completed.out.StopReason)
			}
		}
	}
	return recoveredResult(outcomes), nil
}

func recoveredResult(outcomes []gateway.Outcome) task.Result {
	var result task.Result
	var text []string
	for _, out := range outcomes {
		if out.Text != "" {
			text = append(text, out.Text)
		}
		for _, ref := range out.Artifacts {
			kind := "file"
			if strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
				kind = "link"
			}
			result.Artifacts = append(result.Artifacts, task.Artifact{Kind: kind, Name: filepath.Base(ref), Ref: ref})
		}
	}
	result.Text = strings.Join(text, "\n\n")
	return result
}
