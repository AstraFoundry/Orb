package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/agent"
	"orb.local/core/gateway"
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/core/task"
)

type modelFunc func(context.Context, llm.Request) (<-chan llm.Delta, error)

func (fn modelFunc) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	return fn(ctx, req)
}

func completion(deltas ...llm.Delta) <-chan llm.Delta {
	out := make(chan llm.Delta, len(deltas))
	for _, delta := range deltas {
		out <- delta
	}
	close(out)
	return out
}

type memory struct{}

func (memory) Retrieve(context.Context, string) (string, error) {
	return "Prefer concise summaries.", nil
}

type mounted struct {
	gateway.Port
	id     string
	events gateway.Events
	work   func(context.Context, gateway.Work) (gateway.Outcome, error)
}

func (m *mounted) Describe() gateway.Descriptor {
	return gateway.Descriptor{ID: m.id, Name: m.id, Availability: gateway.Ready}
}

func (m *mounted) Subscribe(fn func(gateway.Event)) func() { return m.events.Subscribe(fn) }
func (*mounted) Close() error                              { return nil }
func (*mounted) Cancel(context.Context, string) error      { return nil }

func (m *mounted) Submit(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
	sid := w.SessionID
	if sid == "" {
		sid = "session-" + m.id
	}
	m.events.Publish(gateway.Event{Kind: gateway.EvSession, SessionID: sid, TaskID: w.TaskID})
	out, err := m.work(ctx, w)
	out.SessionID = sid
	m.events.Publish(gateway.Event{Kind: gateway.EvTurnEnded, SessionID: sid, TaskID: w.TaskID})
	return out, err
}

func get[T any](t *testing.T, ctx context.Context, c <-chan T) T {
	t.Helper()
	select {
	case value := <-c:
		return value
	case <-ctx.Done():
		t.Fatalf("timed out waiting for work: %v", ctx.Err())
		var zero T
		return zero
	}
}

func call(id, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Name: "dispatch_agent", Arguments: args}
}

func TestSpawnThinkingRunsPlanAcrossAgentsAndReturnsFinalReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	works := make(chan gateway.Work, 4)
	release := make(chan struct{})
	left := &mounted{id: "left", work: func(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
		works <- w
		if w.SessionID == "" {
			select {
			case <-release:
			case <-ctx.Done():
				return gateway.Outcome{}, ctx.Err()
			}
			return gateway.Outcome{StopReason: "end_turn", Text: "Left report", Artifacts: []string{"/tmp/report.md"}, Continuation: []byte("keep")}, nil
		}
		return gateway.Outcome{StopReason: "end_turn", Text: "Refined report", Artifacts: []string{"/tmp/report.md", "https://example.test/report"}}, nil
	}}
	right := &mounted{id: "right", work: func(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
		works <- w
		select {
		case <-release:
		case <-ctx.Done():
			return gateway.Outcome{}, ctx.Err()
		}
		return gateway.Outcome{StopReason: "end_turn", Text: "Right report"}, nil
	}}
	n := 0
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		n++
		switch n {
		case 1:
			prompt := request.Messages[1].Content
			for _, text := range []string{"Prepare the combined report", "Prefer concise summaries.", "a visible observation", "owned-session", "past receipt"} {
				if !strings.Contains(prompt, text) {
					t.Errorf("model context lacked %q", text)
				}
			}
			for _, text := range []string{"other-session", "native-secret", "other receipt"} {
				if strings.Contains(prompt, text) {
					t.Errorf("model context included %q", text)
				}
			}
			return completion(llm.Delta{Text: "Private intermediate text", ProviderState: []byte("opaque"), ToolCalls: []llm.ToolCall{
				call("a", `{"agent":"left","instruction":"Read left source"}`),
				call("b", `{"agent":"right","instruction":"Read right source"}`),
				call("duplicate", `{"agent":"left","instruction":"Read left source"}`),
				call("bad", `{"agent":"left","instruction":"Reuse foreign session","session_id":"other-session"}`),
			}, Done: true}), nil
		case 2:
			if string(request.Messages[2].ProviderState) != "opaque" || request.Messages[3].ToolCallID != "a" ||
				!strings.Contains(request.Messages[3].Content, "Left report") || !strings.Contains(request.Messages[4].Content, "Right report") ||
				!strings.Contains(request.Messages[6].Content, "unavailable") {
				t.Error("the assistant turn or ordered tool reports were lost")
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				call("refine", `{"agent":"left","instruction":"Refine using the right report","session_id":"session-left"}`),
			}, Done: true}), nil
		case 3:
			if !strings.Contains(request.Messages[len(request.Messages)-1].Content, "Refined report") {
				t.Error("the dependent report was not available to synthesis")
			}
			return completion(llm.Delta{Text: "The combined report is ready.", Done: true}), nil
		default:
			return nil, errors.New("unexpected completion")
		}
	})
	registry, err := gateway.NewRegistry(left, right)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	sessions, err := gateway.NewSessionRegistry(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for owner, id := range map[string]string{"owner": "owned-session", "other": "other-session"} {
		err := sessions.Save(ctx, gateway.SessionBinding{
			SessionInfo: gateway.SessionInfo{ID: id, RemoteID: "native-secret-" + owner, Cwd: "/tmp"},
			Owner:       owner, AgentID: "left", Role: gateway.Project,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	main, err := agent.New(agent.Config{Gateway: registry, Model: model, Sessions: sessions, Memory: memory{},
		Perception: func(owner, conversation string) string {
			if owner != "owner" || conversation != "call" {
				t.Errorf("perception scope = %q/%q", owner, conversation)
			}
			return "a visible observation"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	store := taskStore{tasks: []task.Task{
		{ID: "past", Owner: "owner", Objective: "past receipt", State: task.Completed, Heard: true},
		{ID: "foreign", Owner: "other", Objective: "other receipt", State: task.Completed, Heard: true},
	}}
	manager, err := task.NewManager(ctx, task.Config{Gateway: registry, Worker: main.Run, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	results := make(chan task.Task, 1)
	defer manager.Subscribe(func(e task.Event) {
		if e.Kind == "result" {
			results <- e.Task
		}
	})()
	voice := &voiceSession{events: make(chan realtime.Event, 8), receipt: make(chan string, 1)}
	runtime, err := realtime.OpenRuntime(ctx, voiceProvider{voice}, realtime.Config{}, manager,
		realtime.RuntimeOptions{Owner: "owner", ConversationID: "call", Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if err := runtime.SendText("Please prepare the combined report"); err != nil {
		t.Fatal(err)
	}
	voice.events <- realtime.Event{Kind: realtime.ResponseStarted, ResponseID: "voice-turn"}
	voice.events <- realtime.Event{Kind: realtime.ToolCall, ResponseID: "voice-turn", Tool: realtime.ToolSpawnThinking, CallID: "admit",
		Arguments: `{"objective":"Prepare the combined report"}`}
	var ack struct {
		ID    task.ID    `json:"task_id"`
		State task.State `json:"state"`
	}
	if err := json.Unmarshal([]byte(get(t, ctx, voice.receipt)), &ack); err != nil || ack.ID == "" || ack.State != task.Queued {
		t.Fatalf("admission: %+v, %v", ack, err)
	}
	first, second := get(t, ctx, works), get(t, ctx, works)
	if first.TaskID != string(ack.ID) || second.TaskID != string(ack.ID) || first.Owner != "owner" ||
		second.Cwd != "/tmp" || first.Instruction == second.Instruction {
		t.Fatalf("first assignments: %+v %+v", first, second)
	}
	if err := runtime.Interrupt(); err != nil {
		t.Fatal(err)
	}
	close(release)
	next := get(t, ctx, works)
	if next.SessionID != "session-left" || string(next.Continuation) != "keep" || next.Conversation != "" {
		t.Fatalf("dependent assignment: %+v", next)
	}
	result := get(t, ctx, results)
	if result.ID != ack.ID || result.State != task.Completed || result.Result != "The combined report is ready." ||
		len(result.Artifacts) != 2 || result.Artifacts[0].Kind != "file" || result.Artifacts[1].Kind != "link" || result.Heard {
		t.Fatalf("task receipt: %+v", result)
	}
	select {
	case extra := <-works:
		t.Fatalf("extra assignment: %+v", extra)
	default:
	}
}

func TestDispatchReleasesAdmissionForLaterTasks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	left := &mounted{id: "left", work: func(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
		once.Do(func() { close(entered) })
		select {
		case <-release:
		case <-ctx.Done():
			return gateway.Outcome{}, ctx.Err()
		}
		return gateway.Outcome{StopReason: "end_turn", Text: "left done"}, nil
	}}
	rightStarted := make(chan struct{}, 1)
	right := &mounted{id: "right", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		rightStarted <- struct{}{}
		return gateway.Outcome{StopReason: "end_turn", Text: "right done"}, nil
	}}
	step := 0
	model := modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
		step++
		if step == 1 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("1", `{"agent":"left","instruction":"Do the long job"}`)}, Done: true}), nil
		}
		return completion(llm.Delta{Text: "Left finished.", Done: true}), nil
	})
	manager := startMain(t, ctx, model, 1, left, right)
	defer manager.Close()
	if _, err := manager.Submit(ctx, "Do the long job", task.FromVoice, task.SubmitOptions{Owner: "owner"}); err != nil {
		t.Fatal(err)
	}
	get(t, ctx, entered)
	second, err := manager.Submit(ctx, "Do the short job", task.FromTyped, task.SubmitOptions{Owner: "owner", Agent: "right"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := manager.Get(second.ID); got.State == task.Queued {
		t.Fatal("a submitted subordinate turn kept the admission slot")
	}
	close(release)
	get(t, ctx, rightStarted)
	waitState(t, ctx, manager, second.ID, task.Completed)
}

func TestDirectAnswerKeepsAdmissionUntilItReturns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	model := modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
		once.Do(func() { close(entered) })
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return completion(llm.Delta{Text: "Answered from context.", Done: true}), nil
	})
	right := &mounted{id: "right", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "end_turn", Text: "followed up"}, nil
	}}
	manager := startMain(t, ctx, model, 1, right)
	defer manager.Close()
	first, err := manager.Submit(ctx, "What did we decide?", task.FromTyped, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	get(t, ctx, entered)
	second, err := manager.Submit(ctx, "Pinned follow-up", task.FromTyped, task.SubmitOptions{Owner: "owner", Agent: "right"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := manager.Get(second.ID); got.State != task.Queued {
		t.Fatalf("direct answer state %s released admission early", got.State)
	}
	close(release)
	waitState(t, ctx, manager, first.ID, task.Completed)
	waitState(t, ctx, manager, second.ID, task.Completed)
}

func TestFailedDispatchIsNotAFinalResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		return gateway.Outcome{StopReason: "refusal", Text: "partial"}, nil
	}}
	sawFailure := false
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		if len(request.Messages) == 2 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("1", `{"agent":"left","instruction":"Try"}`)}, Done: true}), nil
		}
		last := request.Messages[len(request.Messages)-1].Content
		sawFailure = strings.Contains(last, "did not produce a final result")
		return completion(llm.Delta{Text: "The work succeeded.", Done: true}), nil
	})
	manager := startMain(t, ctx, model, 1, left)
	defer manager.Close()
	id := submitAndWait(t, ctx, manager, "Try", task.Failed)
	if !sawFailure {
		t.Fatal("the model was not shown the failed dispatch")
	}
	if got, _ := manager.Get(id); got.Result != "" || got.Error == "" {
		t.Fatalf("failed receipt: %+v", got)
	}
}

func TestCancellationAbortsTheDispatchedTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	left := &mounted{id: "left", work: func(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
		close(entered)
		<-ctx.Done()
		return gateway.Outcome{}, ctx.Err()
	}}
	model := modelFunc(func(context.Context, llm.Request) (<-chan llm.Delta, error) {
		return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("1", `{"agent":"left","instruction":"Keep going"}`)}, Done: true}), nil
	})
	manager := startMain(t, ctx, model, 1, left)
	defer manager.Close()
	accepted, err := manager.Submit(ctx, "Keep going", task.FromVoice, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	get(t, ctx, entered)
	if err := manager.Cancel(ctx, accepted.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, ctx, manager, accepted.ID, task.Cancelled)
}

type failingMemory struct{}

func (failingMemory) Retrieve(context.Context, string) (string, error) {
	return "", errors.New("memory store unavailable")
}

func TestMemoryFailureStillAnswersFromTheObjective(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		if strings.Contains(request.Messages[1].Content, "memory store") {
			t.Error("memory failure text entered the model context")
		}
		return completion(llm.Delta{Text: "Use the objective itself.", Done: true}), nil
	})
	registry, err := gateway.NewRegistry(&mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		t.Error("memory failure dispatched an agent")
		return gateway.Outcome{}, errors.New("unexpected")
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	main, err := agent.New(agent.Config{Gateway: registry, Model: model, Memory: failingMemory{}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := task.NewManager(ctx, task.Config{Gateway: registry, Worker: main.Run, Store: taskStore{}})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	id := submitAndWait(t, ctx, manager, "Summarize the decision", task.Completed)
	if got, _ := manager.Get(id); got.Result != "Use the objective itself." {
		t.Fatalf("result: %+v", got)
	}
}

func TestPlanningStopsAtSynthesis(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var calls atomic.Int32
	left := &mounted{id: "left", work: func(context.Context, gateway.Work) (gateway.Outcome, error) {
		n := calls.Add(1)
		return gateway.Outcome{StopReason: "end_turn", Text: fmt.Sprintf("report %d", n)}, nil
	}}
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		if len(request.Tools) == 0 {
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{call("late", `{"agent":"left","instruction":"after the cap"}`)}, Done: true}), nil
		}
		instruction := fmt.Sprintf("step %d", calls.Load()+1)
		return completion(llm.Delta{ToolCalls: []llm.ToolCall{call(instruction, fmt.Sprintf(`{"agent":"left","instruction":%q}`, instruction))}, Done: true}), nil
	})
	manager := startMain(t, ctx, model, 2, left)
	defer manager.Close()
	id := submitAndWait(t, ctx, manager, "Keep stepping", task.Failed)
	if calls.Load() != 8 {
		t.Fatalf("dispatches = %d, want the eight planning rounds and no synthesis dispatch", calls.Load())
	}
	if got, _ := manager.Get(id); got.Result != "" {
		t.Fatalf("synthesis tool call became a result: %+v", got)
	}
}

func startMain(t *testing.T, ctx context.Context, model llm.Model, slots int, ports ...gateway.Port) *task.Runtime {
	t.Helper()
	registry, err := gateway.NewRegistry(ports...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { registry.Close() })
	main, err := agent.New(agent.Config{Gateway: registry, Model: model})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := task.NewManager(ctx, task.Config{Gateway: registry, Worker: main.Run, MaxActive: slots, MaxPerOwner: slots, Store: taskStore{}})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func submitAndWait(t *testing.T, ctx context.Context, manager *task.Runtime, objective string, state task.State) task.ID {
	t.Helper()
	accepted, err := manager.Submit(ctx, objective, task.FromTyped, task.SubmitOptions{Owner: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, ctx, manager, accepted.ID, state)
	return accepted.ID
}

func waitState(t *testing.T, ctx context.Context, manager *task.Runtime, id task.ID, state task.State) {
	t.Helper()
	for {
		if got, ok := manager.Get(id); ok && got.State == state {
			return
		}
		select {
		case <-ctx.Done():
			got, _ := manager.Get(id)
			t.Fatalf("task %s state %s, want %s: %v", id, got.State, state, ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}

type taskStore struct{ tasks []task.Task }

func (s taskStore) LoadTasks(context.Context) ([]task.Task, error) { return s.tasks, nil }
func (taskStore) SaveTask(context.Context, task.Task) error        { return nil }

type voiceSession struct {
	realtime.Session
	events  chan realtime.Event
	receipt chan string
}

func (*voiceSession) SendText(string) error                { return nil }
func (*voiceSession) Interrupt() error                     { return nil }
func (*voiceSession) Close() error                         { return nil }
func (s *voiceSession) Events() <-chan realtime.Event      { return s.events }
func (s *voiceSession) RespondTool(_, output string) error { s.receipt <- output; return nil }

type voiceProvider struct{ session *voiceSession }

func (*voiceSession) Speak(context.Context, string) (string, error) { return "delivery", nil }

func (voiceProvider) ID() string       { return "fixture" }
func (voiceProvider) Configured() bool { return true }
func (voiceProvider) Capabilities() realtime.Capabilities {
	return realtime.Capabilities{InputSampleRate: 16000, OutputSampleRate: 16000}
}
func (p voiceProvider) Open(context.Context, realtime.Config) (realtime.Session, error) {
	return p.session, nil
}
