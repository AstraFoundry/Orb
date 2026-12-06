package task

import (
	"context"
	"errors"
	"testing"
	"time"

	"orb.local/core/gateway"
)

func permissionEvent(id, request string) gateway.Event {
	return gateway.Event{
		TaskID: id, Agent: "codex", SessionID: "sess", Kind: gateway.EvPermission, RequestID: request,
		ToolTitle: "Run command", Text: "api_key=super-secret rm ./build",
		Options: []gateway.Option{
			{ID: "allow", Kind: "allow_once", Name: "Allow"},
			{ID: "no", Kind: "reject_once", Name: "Reject"},
		},
	}
}

func waitForApproval(ctx context.Context, port *fakePort, before int) error {
	for {
		if len(port.auths()) > before {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestPermissionGrantsStayInTheRuntimeSession(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	clock := newClock()
	manager := testManager(t, Config{
		Gateway: registry, Now: clock.Now, MaxActive: 1,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			id := string(execution.Task.ID)
			port.publish(gateway.Event{TaskID: id, Agent: "codex", SessionID: "sess", Kind: gateway.EvSession})
			before := len(port.auths())
			port.publish(permissionEvent(id, "one"))
			if err := waitForApproval(ctx, port, before); err != nil {
				return Result{}, err
			}
			if execution.Task.Objective == "first" {
				before = len(port.auths())
				port.publish(permissionEvent(id, "two"))
				if err := waitForApproval(ctx, port, before); err != nil {
					return Result{}, err
				}
			}
			return Result{Text: "done"}, nil
		},
	})
	first, err := manager.Submit(context.Background(), "first", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "talk"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(first.ID)
		return task.Permission != nil && !containsSecret(task.Permission.Detail)
	})
	pending, _ := manager.Get(first.ID)
	if err := manager.RespondPermission(context.Background(), first.ID, pending.Permission.ID, GrantTask); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(first.ID)
		return task.State == Completed && len(port.auths()) == 2
	})
	if port.auths()[1] != "allow" {
		t.Fatalf("same-task follow-up was not auto-approved: %v", port.auths())
	}

	other, err := manager.Submit(context.Background(), "other", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "talk"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(other.ID)
		return task.Permission != nil
	})
	visible, _ := manager.Get(other.ID)
	if err := manager.RespondPermission(context.Background(), other.ID, visible.Permission.ID, GrantAlways); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(other.ID)
		return task.State == Completed
	})

	third, err := manager.Submit(context.Background(), "third", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "talk"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(third.ID)
		return task.State == Completed
	})
	if len(port.auths()) != 4 {
		t.Fatalf("session grant approvals = %v", port.auths())
	}

	manager.EndConversation("owner", "talk")
	fourth, err := manager.Submit(context.Background(), "fourth", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "talk"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(fourth.ID)
		return task.Permission != nil
	})
	fourthPermission, _ := manager.Get(fourth.ID)
	if err := manager.RespondPermission(context.Background(), fourth.ID, fourthPermission.Permission.ID, GrantAlways); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(fourth.ID)
		return task.State == Completed
	})

	clock.Advance(6 * time.Hour)
	fifth, err := manager.Submit(context.Background(), "fifth", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "talk"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(fifth.ID)
		return task.Permission != nil
	})
	if task, _ := manager.Get(fifth.ID); task.State == Completed {
		t.Fatal("an expired always grant auto-approved a later task")
	}
}

func containsSecret(text string) bool {
	return len(text) == 0 || text == "api_key=super-secret rm ./build"
}

func TestRejectedPermissionRollsBack(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}, authErr: errors.New("agent closed the request")}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	manager := testManager(t, Config{
		Gateway: registry,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			id := string(execution.Task.ID)
			port.publish(gateway.Event{TaskID: id, Agent: "codex", SessionID: "sess", Kind: gateway.EvSession})
			port.publish(permissionEvent(id, "one"))
			<-ctx.Done()
			return Result{}, ctx.Err()
		},
	})
	submitted, err := manager.Submit(context.Background(), "work", FromVoice, SubmitOptions{Owner: "owner", ConversationID: "talk"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(submitted.ID)
		return task.Permission != nil
	})
	pending, _ := manager.Get(submitted.ID)
	if err := manager.RespondPermission(context.Background(), submitted.ID, pending.Permission.ID, GrantAlways); err == nil {
		t.Fatal("failed authorization was treated as granted")
	}
	again, _ := manager.Get(submitted.ID)
	if again.Permission == nil || again.Permission.ID != pending.Permission.ID {
		t.Fatalf("request was dropped after a failed vote: %+v", again.Permission)
	}
}

func TestInputAnswer(t *testing.T) {
	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	manager := testManager(t, Config{
		Gateway: registry,
		Worker: func(ctx context.Context, execution *Execution) (Result, error) {
			id := string(execution.Task.ID)
			port.publish(gateway.Event{TaskID: id, Agent: "codex", SessionID: "sess", Kind: gateway.EvSession})
			port.publish(gateway.Event{TaskID: id, Agent: "codex", SessionID: "sess", Kind: gateway.EvInput, RequestID: "ask", Text: "Pick one", Options: []gateway.Option{{ID: "a", Name: "Alpha"}}})
			<-ctx.Done()
			return Result{}, ctx.Err()
		},
	})
	submitted, err := manager.Submit(context.Background(), "ask", FromVoice, SubmitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		task, _ := manager.Get(submitted.ID)
		return task.Input != nil && len(task.Input.Options) == 1
	})
	pending, _ := manager.Get(submitted.ID)
	if err := manager.RespondInput(context.Background(), submitted.ID, pending.Input.ID, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if len(port.inputs) != 1 || port.inputs[0] != "Alpha" {
		t.Fatalf("inputs = %v", port.inputs)
	}
	if err := manager.RespondInput(context.Background(), submitted.ID, pending.Input.ID, "again"); !errors.Is(err, ErrRequest) {
		t.Fatalf("second answer = %v", err)
	}
}
