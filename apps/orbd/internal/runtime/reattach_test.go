package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
)

func TestReattachObservesEveryVerifiedTargetWithoutSubmitting(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st := openRecoveryStore(t, dir)
	receipt := task.Task{ID: "original", Owner: owner, State: task.Finalizing,
		Agents: []string{"agent-b", "agent-a"}, Sessions: []string{"project-a", "project-b"},
		Permission: &task.Permission{ID: "stale"}, Input: &task.InputRequest{ID: "stale"}}
	bindings := []gateway.SessionBinding{recoveryBinding("agent-a", "project-a"), recoveryBinding("agent-b", "project-b")}
	legacy := &taskJournal{journal[task.ID, task.Task]{
		path: filepath.Join(dir, "tasks.json"), key: func(t task.Task) task.ID { return t.ID },
	}}
	if err := legacy.SaveTask(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	if err := writeJournal(filepath.Join(dir, "sessions.json"), bindings); err != nil {
		t.Fatal(err)
	}
	if err := st.ImportLegacyJournals(ctx, dir); err != nil {
		t.Fatal(err)
	}
	sessions, err := gateway.NewSessionRegistry(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	first := newRecoveryPort("agent-a", gateway.Capabilities{LoadSession: true}, bindings[0])
	second := newRecoveryPort("agent-b", gateway.Capabilities{ResumeSession: true}, bindings[1])
	catalog := openRecoveryCatalog(t, first, second)
	manager := openRecoveryManager(t, st, sessions, catalog)
	waitForObservation(t, first, receipt.ID)
	waitForObservation(t, second, receipt.ID)

	got, _ := manager.Get(receipt.ID)
	if got.State != task.Finalizing || got.Permission != nil || got.Input != nil {
		t.Fatalf("unexpected restored receipt: %+v", got)
	}
	first.events.Publish(gateway.Event{TaskID: string(receipt.ID), SessionID: "project-a", Kind: gateway.EvTool, ToolTitle: "Checking the result"})
	got, _ = manager.Get(receipt.ID)
	if got.Activity != "Checking the result" {
		t.Fatalf("recovered target activity = %q", got.Activity)
	}
	result := make(chan task.Task, 1)
	defer manager.Subscribe(func(event task.Event) {
		if event.Kind == "result" {
			result <- event.Task
		}
	})()
	second.outcome <- gateway.Outcome{SessionID: "project-b", StopReason: "end_turn", Text: "Second result."}
	got, _ = manager.Get(receipt.ID)
	if got.State != task.Finalizing {
		t.Fatalf("task finished before every target: %+v", got)
	}
	first.outcome <- gateway.Outcome{SessionID: "project-a", StopReason: "end_turn", Text: "First result.",
		Artifacts: []string{"/work/report.md"}}
	select {
	case got := <-result:
		if got.State != task.Completed || got.Result != "First result.\n\nSecond result." ||
			len(got.Artifacts) != 1 || got.Artifacts[0].Ref != "/work/report.md" {
			t.Fatalf("unexpected recovered result: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("recovered task did not finish")
	}
	saved, err := st.LoadTasks(ctx)
	if err != nil || len(saved) != 1 || saved[0].State != task.Completed {
		t.Fatalf("persisted receipts = %+v, %v", saved, err)
	}
	if first.submissions.Load() != 0 || second.submissions.Load() != 0 {
		t.Fatal("recovery submitted a new agent turn")
	}
}

func TestReattachRejectsUnverifiableWork(t *testing.T) {
	for _, name := range []string{"missing-session", "wrong-owner", "suppressed", "no-load-or-resume", "no-observer", "native-run-missing", "partial-checkpoint", "queued"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			st := openRecoveryStore(t, t.TempDir())
			binding := recoveryBinding("agent", "project")
			receipt := task.Task{ID: "original", Owner: owner, State: task.Delegated,
				Agents: []string{binding.AgentID}, Sessions: []string{binding.ID}}
			port := newRecoveryPort("agent", gateway.Capabilities{LoadSession: true}, binding)
			var mounted gateway.Port = port
			switch name {
			case "missing-session":
				receipt.Sessions = []string{"missing"}
			case "wrong-owner":
				receipt.Owner = "another-owner"
			case "suppressed":
				if err := st.SaveAgentPref(domain.AgentID(binding.AgentID), false); err != nil {
					t.Fatal(err)
				}
			case "no-load-or-resume":
				port.descriptor.Capabilities = gateway.Capabilities{}
			case "no-observer":
				// The port still advertises session reload and has a binding.
				mounted = struct{ gateway.Port }{port}
			case "native-run-missing":
				port.binding.RemoteID = "different-native-session"
			case "partial-checkpoint":
				receipt.Sessions = append(receipt.Sessions, "missing")
			case "queued":
				receipt.State = task.Queued
			}
			if err := st.SaveSession(ctx, binding); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveTask(ctx, receipt); err != nil {
				t.Fatal(err)
			}
			sessions, err := gateway.NewSessionRegistry(ctx, st)
			if err != nil {
				t.Fatal(err)
			}
			manager := openRecoveryManager(t, st, sessions, openRecoveryCatalog(t, mounted))
			const message = "Orb restarted before this task could be recovered."
			got, _ := manager.Get(receipt.ID)
			if got.State != task.Failed || got.Error != message {
				t.Fatalf("restored receipt = %+v", got)
			}
			saved, err := st.LoadTasks(ctx)
			if err != nil || len(saved) != 1 || saved[0].State != task.Failed || saved[0].Error != message {
				t.Fatalf("persisted receipts = %+v, %v", saved, err)
			}
			if len(port.observing) != 0 || port.submissions.Load() != 0 {
				t.Fatal("unverifiable work was observed or submitted")
			}
		})
	}
}

type recoveryPort struct {
	gateway.Port
	descriptor  gateway.Descriptor
	binding     gateway.SessionBinding
	events      gateway.Events
	observing   chan task.ID
	outcome     chan gateway.Outcome
	submissions atomic.Int32
}

func newRecoveryPort(agent string, caps gateway.Capabilities, binding gateway.SessionBinding) *recoveryPort {
	return &recoveryPort{descriptor: gateway.Descriptor{ID: agent, Capabilities: caps, ProbedAt: time.Now()},
		binding: binding, observing: make(chan task.ID, 1), outcome: make(chan gateway.Outcome, 1)}
}

func (p *recoveryPort) Describe() gateway.Descriptor            { return p.descriptor }
func (p *recoveryPort) Subscribe(fn func(gateway.Event)) func() { return p.events.Subscribe(fn) }
func (p *recoveryPort) Close() error                            { return nil }

func (p *recoveryPort) Submit(context.Context, gateway.Work) (gateway.Outcome, error) {
	p.submissions.Add(1)
	return gateway.Outcome{}, errors.New("recovery unexpectedly submitted a prompt")
}

func (p *recoveryPort) VerifyTask(_ context.Context, id task.ID, binding gateway.SessionBinding) error {
	if id != "original" || binding != p.binding {
		return fmt.Errorf("native run does not match: %w", gateway.ErrSession)
	}
	return nil
}

func (p *recoveryPort) WaitTask(ctx context.Context, id task.ID, binding gateway.SessionBinding) (gateway.Outcome, error) {
	if err := p.VerifyTask(ctx, id, binding); err != nil {
		return gateway.Outcome{}, err
	}
	p.observing <- id
	select {
	case <-ctx.Done():
		return gateway.Outcome{}, ctx.Err()
	case outcome := <-p.outcome:
		return outcome, nil
	}
}

func recoveryBinding(agent, session string) gateway.SessionBinding {
	return gateway.SessionBinding{AgentID: agent, Owner: owner, Role: gateway.Project,
		SessionInfo: gateway.SessionInfo{ID: session, RemoteID: "native-" + session, Cwd: "/work"}}
}

func waitForObservation(t *testing.T, port *recoveryPort, want task.ID) {
	t.Helper()
	select {
	case got := <-port.observing:
		if got != want {
			t.Fatalf("observed task = %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("verified task did not start observation")
	}
}

func openRecoveryStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func openRecoveryCatalog(t *testing.T, ports ...gateway.Port) *gateway.Registry {
	t.Helper()
	catalog, err := gateway.NewRegistry(ports...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close() })
	return catalog
}

func openRecoveryManager(t *testing.T, st *store.Store, sessions *gateway.SessionRegistry, registry *gateway.Registry) *task.Runtime {
	t.Helper()
	catalog := enabledCatalog{Registry: registry, prefs: st.AgentPrefs}
	manager, err := task.NewManager(t.Context(), task.Config{Gateway: catalog, Store: st, Reattach: reattachTask(sessions, catalog)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	return manager
}
