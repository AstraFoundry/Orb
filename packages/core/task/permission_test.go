package task

import (
	"context"
	"errors"
	"slices"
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

func startPermissionTask(t *testing.T, cfg Config) (*Runtime, *fakePort, ID) {
	t.Helper()
	port := &fakePort{desc: gateway.Descriptor{ID: "codex"}}
	registry, err := gateway.NewRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	cfg.Gateway = registry
	cfg.Worker = func(ctx context.Context, _ *Execution) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}
	manager := testManager(t, cfg)
	submitted, err := manager.Submit(context.Background(), "work", FromVoice, SubmitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	port.publish(gateway.Event{TaskID: string(submitted.ID), SessionID: "sess", Kind: gateway.EvSession})
	return manager, port, submitted.ID
}

func requestPermission(t *testing.T, manager *Runtime, port *fakePort, id ID, requestID string) string {
	t.Helper()
	port.publish(permissionEvent(string(id), requestID))
	task, _ := manager.Get(id)
	if task.Permission == nil {
		t.Fatalf("request %q did not ask for permission", requestID)
	}
	return task.Permission.ID
}

func TestPermissionCeiling(t *testing.T) {
	for _, tc := range []struct {
		ceiling Grant
		grant   Grant
		want    string
	}{
		{GrantTask, GrantAlways, ""},
		{GrantTask, GrantTask, "allow"},
		{GrantOnce, GrantTask, ""},
		{GrantOnce, GrantOnce, "allow"},
		{GrantTask, GrantReject, "no"},
		{GrantReject, GrantTask, ""},
		{GrantReject, GrantAlways, ""},
		{GrantReject, GrantReject, "no"},
		{GrantAlways, GrantAlways, "allow"},
	} {
		t.Run(string(tc.ceiling)+"/"+string(tc.grant), func(t *testing.T) {
			manager, port, id := startPermissionTask(t, Config{PermissionCeiling: tc.ceiling})
			permissionID := requestPermission(t, manager, port, id, "one")
			err := manager.RespondPermission(context.Background(), id, permissionID, tc.grant)
			task, _ := manager.Get(id)
			if tc.want == "" {
				if !errors.Is(err, ErrCeiling) {
					t.Fatalf("decision error = %v, want %v", err, ErrCeiling)
				}
				if task.Permission == nil || task.Permission.ID != permissionID || len(port.auths()) != 0 {
					t.Fatalf("blocked decision changed the request or reached the agent: %+v, %v", task.Permission, port.auths())
				}
				return
			}
			if err != nil || task.Permission != nil || !slices.Equal(port.auths(), []string{tc.want}) {
				t.Fatalf("decision error = %v, pending = %+v, authorizations = %v; want %q", err, task.Permission, port.auths(), tc.want)
			}
		})
	}
}

func TestOneTimePermissionLeavesSiblingRequestPending(t *testing.T) {
	manager, port, id := startPermissionTask(t, Config{})
	first := requestPermission(t, manager, port, id, "read")
	port.publish(gateway.Event{TaskID: string(id), SessionID: "sibling", Kind: gateway.EvSession})
	write := permissionEvent(string(id), "write")
	write.SessionID = "sibling"
	port.publish(write)

	if err := manager.RespondPermission(t.Context(), id, first, GrantOnce); err != nil {
		t.Fatal(err)
	}
	after, _ := manager.Get(id)
	if after.Permission == nil || after.Permission.SessionID != "sibling" || after.Permission.ID == first {
		t.Fatalf("sibling did not keep its own pending permission: %+v", after.Permission)
	}
	manager.mu.Lock()
	granted := manager.taskGrantActive(manager.tasks[id])
	manager.mu.Unlock()
	if granted || !slices.Equal(port.auths(), []string{"allow"}) {
		t.Fatalf("single approval escaped to the receipt: granted=%t, authorizations=%v", granted, port.auths())
	}
}

func TestInvalidPermissionCeiling(t *testing.T) {
	manager, err := NewManager(context.Background(), Config{PermissionCeiling: "invalid"})
	if manager != nil {
		manager.Close()
	}
	if manager != nil || err == nil {
		t.Fatalf("invalid permission ceiling returned manager = %t, error = %v", manager != nil, err)
	}
}

func TestTaskGrantTTL(t *testing.T) {
	const ttl = time.Minute
	clock := newClock()
	manager, port, id := startPermissionTask(t, Config{Now: clock.Now, TaskGrantTTL: ttl, PermissionCeiling: GrantTask})
	permissionID := requestPermission(t, manager, port, id, "one")
	if err := manager.RespondPermission(context.Background(), id, permissionID, GrantTask); err != nil {
		t.Fatal(err)
	}

	clock.Advance(ttl - time.Nanosecond)
	port.publish(permissionEvent(string(id), "two"))
	waitUntil(t, func() bool { return len(port.auths()) == 2 })
	clock.Advance(time.Nanosecond)
	requestPermission(t, manager, port, id, "three")
	if got := port.auths(); !slices.Equal(got, []string{"allow", "allow"}) {
		t.Fatalf("authorizations at task grant expiry = %v", got)
	}
}

func TestFailedTaskGrantRestoresPreviousTimestamp(t *testing.T) {
	const ttl = time.Minute
	clock := newClock()
	manager, port, id := startPermissionTask(t, Config{Now: clock.Now, TaskGrantTTL: ttl})
	issued := clock.Now()
	permissionID := requestPermission(t, manager, port, id, "one")
	if err := manager.RespondPermission(context.Background(), id, permissionID, GrantTask); err != nil {
		t.Fatal(err)
	}

	clock.Advance(ttl)
	permissionID = requestPermission(t, manager, port, id, "two")
	authErr := errors.New("agent closed the request")
	port.mu.Lock()
	port.authErr = authErr
	port.mu.Unlock()
	if err := manager.RespondPermission(context.Background(), id, permissionID, GrantTask); !errors.Is(err, authErr) {
		t.Fatalf("decision error = %v, want %v", err, authErr)
	}

	manager.mu.Lock()
	task := manager.tasks[id]
	allowed, allowedAt, active := task.allowed, task.allowedAt, manager.taskGrantActive(task)
	manager.mu.Unlock()
	if !allowed || !allowedAt.Equal(issued) || active {
		t.Fatalf("restored grant allowed = %t, timestamp = %v, active = %t; want true, %v, false", allowed, allowedAt, active, issued)
	}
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
	manager.mu.Lock()
	runtime := manager.tasks[submitted.ID]
	allowed, allowedAt := runtime.allowed, runtime.allowedAt
	manager.mu.Unlock()
	if allowed || !allowedAt.IsZero() {
		t.Fatalf("failed decision left a task grant: allowed = %t, timestamp = %v", allowed, allowedAt)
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
