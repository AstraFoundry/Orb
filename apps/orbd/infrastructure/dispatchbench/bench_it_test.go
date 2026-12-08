// Benchmark for the Main Agent dispatch gate.
//
// Copy this file into a HEAD worktree and run it as the "before" baseline.
// It uses only APIs that exist at HEAD: agent.New, task.NewManager, goal.Memory,
// and a fake gateway. Duplicate detection reads gateway submits
// (agent + normalized instruction + branch title), not ledger fields added
// by the gate. Set ORB_IT=1. The label comes from ORB_BENCH_LABEL (default "after").
// The API key is DEEPSEEK_API_KEY, otherwise the macOS keychain item the
// daemon uses. The key is never printed or logged.
package dispatchbench_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/agent"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

const trials = 5

func TestDispatchGateBenchmark(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to benchmark the Main Agent against deepseek-flash")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	key, err := deepseekKey(ctx)
	if err != nil || key == "" {
		t.Fatal("deepseek key is unavailable")
	}
	registry, err := models.NewRegistry([]llm.Profile{{
		ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com",
		Model: "deepseek-flash", KeyRef: "brain/deepseek",
	}}, staticSecrets{key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := registry.Model("deepseek")
	if err != nil {
		t.Fatal(err)
	}

	label := os.Getenv("ORB_BENCH_LABEL")
	if label == "" {
		label = "after"
	}
	scenarios := []struct {
		name string
		run  func(context.Context, llm.Model) trial
	}{
		{"same request twice", func(ctx context.Context, model llm.Model) trial {
			return runSequential(ctx, model, []string{
				"add retries to the payment client and run tests",
				"add retries to the payment client and run tests",
			})
		}},
		{"follow-up restates finished work", func(ctx context.Context, model llm.Model) trial {
			return runSequential(ctx, model, []string{
				"add retries to the payment client and run tests",
				"is the retry change done? make sure tests pass",
			})
		}},
		{"plan with dependencies", func(ctx context.Context, model llm.Model) trial {
			return runSequential(ctx, model, []string{
				"Plan this as three branches of one goal: research the payment client, then implement retries, then verify with tests. Dispatch them together. implement depends on research, and verify depends on implement.",
			})
		}},
		{"two concurrent tasks", func(ctx context.Context, model llm.Model) trial {
			return runConcurrent(ctx, model, []string{
				"add retries to the payment client and run tests",
				"add retries to the payment client and run tests",
			})
		}},
		{"explicit redo", func(ctx context.Context, model llm.Model) trial {
			return runSequential(ctx, model, []string{
				"add retries to the payment client and run tests",
				"run the tests again",
			})
		}},
	}

	report := benchReport{Label: label, Model: "deepseek-flash", Trials: trials}
	n := trials
	if v, err := strconv.Atoi(os.Getenv("ORB_BENCH_TRIALS")); err == nil && v > 0 {
		n = v
	}
	report.Trials = n
	for _, sc := range scenarios {
		if only := os.Getenv("ORB_BENCH_ONLY"); only != "" && only != sc.name {
			continue
		}
		summary := scenarioSummary{Name: sc.name}
		for n := 1; n <= report.Trials; n++ {
			trialCtx, stop := context.WithTimeout(ctx, 4*time.Minute)
			one := sc.run(trialCtx, model)
			stop()
			one.N = n
			if one.Error != "" {
				t.Logf("%s trial %d: %s", sc.name, n, one.Error)
			}
			summary.Trials = append(summary.Trials, one)
		}
		summary.Mean = meanOf(summary.Trials)
		report.Scenarios = append(report.Scenarios, summary)
		t.Logf("%s: submits %.2f duplicates %.2f dep %.2f replay %.2f attach %.2f wait %.2f",
			sc.name, summary.Mean.Submits, summary.Mean.Duplicates, summary.Mean.DependencyViolations,
			summary.Mean.Replays, summary.Mean.Attaches, summary.Mean.Waits)
	}
	if err := writeReport(report); err != nil {
		t.Fatal(err)
	}
}

type benchReport struct {
	Label     string            `json:"label"`
	Model     string            `json:"model"`
	Trials    int               `json:"trials"`
	Scenarios []scenarioSummary `json:"scenarios"`
	Notes     string            `json:"notes"`
}

type scenarioSummary struct {
	Name   string  `json:"name"`
	Trials []trial `json:"trials"`
	Mean   metrics `json:"mean"`
}

type trial struct {
	N int `json:"n"`
	metrics
	Error string `json:"error,omitempty"`
}

type metrics struct {
	Submits              float64 `json:"submits"`
	Duplicates           float64 `json:"duplicates"`
	DependencyViolations float64 `json:"dependencyViolations"`
	Replays              float64 `json:"replays"`
	Attaches             float64 `json:"attaches"`
	Waits                float64 `json:"waits"`
	// FollowupSubmits are submits made while the second sequential request
	// ran: 0 is right when it restates finished work, >0 for an explicit redo.
	FollowupSubmits float64 `json:"followupSubmits"`
	// GoalsOpened counts open_goal calls; a repeated request that opens a new
	// goal escapes a per-goal gate.
	GoalsOpened float64 `json:"goalsOpened"`
	WallMS      float64 `json:"wallMs"`
	Tokens      float64 `json:"tokens"`
}

func meanOf(trials []trial) metrics {
	if len(trials) == 0 {
		return metrics{}
	}
	var sum metrics
	for _, trial := range trials {
		sum.Submits += trial.Submits
		sum.Duplicates += trial.Duplicates
		sum.DependencyViolations += trial.DependencyViolations
		sum.Replays += trial.Replays
		sum.Attaches += trial.Attaches
		sum.Waits += trial.Waits
		sum.FollowupSubmits += trial.FollowupSubmits
		sum.GoalsOpened += trial.GoalsOpened
		sum.WallMS += trial.WallMS
		sum.Tokens += trial.Tokens
	}
	n := float64(len(trials))
	sum.Submits /= n
	sum.Duplicates /= n
	sum.DependencyViolations /= n
	sum.Replays /= n
	sum.Attaches /= n
	sum.Waits /= n
	sum.FollowupSubmits /= n
	sum.GoalsOpened /= n
	sum.WallMS /= n
	sum.Tokens /= n
	return sum
}

func runSequential(ctx context.Context, model llm.Model, objectives []string) trial {
	return drive(ctx, model, 1, false, objectives)
}

func runConcurrent(ctx context.Context, model llm.Model, objectives []string) trial {
	return drive(ctx, model, 2, true, objectives)
}

func drive(ctx context.Context, model llm.Model, slots int, parallel bool, objectives []string) (out trial) {
	started := time.Now()
	defer func() { out.WallMS = float64(time.Since(started).Milliseconds()) }()
	book := goal.NewMemory()
	if _, err := book.Open(ctx, "owner", "Payment client retries", "Make the payment client reliable.", "add retries"); err != nil {
		out.Error = err.Error()
		return out
	}
	tap := &tapModel{inner: model}
	coder := &fakePort{id: "coder"}
	tester := &fakePort{id: "tester"}
	ports := gatewayPorts{coder, tester}
	registry, err := gateway.NewRegistry(coder, tester)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer registry.Close()
	main, err := agent.New(agent.Config{Gateway: registry, Model: tap, Goals: book})
	if err != nil {
		out.Error = err.Error()
		return out
	}
	manager, err := task.NewManager(ctx, task.Config{
		Gateway: registry, Worker: main.Run, MaxActive: slots, MaxPerOwner: slots, Store: memStore{},
	})
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer manager.Close()

	runOne := func(objective string) error {
		accepted, err := manager.Submit(ctx, objective, task.FromTyped, task.SubmitOptions{Owner: "owner"})
		if err != nil {
			return err
		}
		deadline := time.NewTimer(3 * time.Minute)
		defer deadline.Stop()
		for {
			if got, ok := manager.Get(accepted.ID); ok && got.State.Terminal() {
				if got.State == task.Failed && got.Error != "" {
					return errors.New(got.Error)
				}
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline.C:
				return errors.New("timed out waiting for the task")
			case <-time.After(15 * time.Millisecond):
			}
		}
	}
	var runErr error
	var boundary time.Time
	if parallel {
		var wg sync.WaitGroup
		errs := make(chan error, len(objectives))
		for _, objective := range objectives {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- runOne(objective)
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil && runErr == nil {
				runErr = err
			}
		}
	} else {
		for i, objective := range objectives {
			if i == 1 {
				boundary = time.Now()
			}
			if err := runOne(objective); err != nil {
				runErr = err
				break
			}
		}
	}
	if runErr != nil {
		out.Error = runErr.Error()
	}
	calls, tools := tap.snapshot()
	submits := ports.snapshot()
	out.metrics = score(calls, tools, submits)
	if !boundary.IsZero() {
		for _, sub := range submits {
			if !sub.Start.Before(boundary) {
				out.FollowupSubmits++
			}
		}
	}
	out.GoalsOpened = float64(tap.openGoals())
	out.Tokens = 0
	return out
}

type callRec struct {
	ID          string
	Agent       string
	Instruction string
	Title       string
	TaskID      string
	Depends     []string
}

type submitRec struct {
	Agent       string
	Instruction string
	Title       string
	CallID      string
	Depends     []string
	Start       time.Time
	End         time.Time
	OK          bool
}

type toolRec struct {
	CallID  string
	TaskID  string
	Content string
}

func score(calls []callRec, results []toolRec, submits []submitRec) metrics {
	used := map[int]bool{}
	for i := range submits {
		for j, call := range calls {
			if used[j] {
				continue
			}
			if call.Agent == submits[i].Agent && normalize(call.Instruction) == normalize(submits[i].Instruction) {
				submits[i].Title = call.Title
				if submits[i].Title == "" {
					submits[i].Title = call.TaskID
				}
				submits[i].CallID = call.ID
				submits[i].Depends = call.Depends
				used[j] = true
				break
			}
		}
	}
	var m metrics
	m.Submits = float64(len(submits))
	for i, sub := range submits {
		keyTitle := sub.Title
		if keyTitle == "" {
			continue
		}
		for _, prev := range submits[:i] {
			if prev.Agent != sub.Agent || normalize(prev.Instruction) != normalize(sub.Instruction) || prev.Title != keyTitle {
				continue
			}
			running := prev.End.IsZero() || prev.End.After(sub.Start)
			afterDone := prev.OK && !prev.End.After(sub.Start)
			if running || afterDone {
				m.Duplicates++
				break
			}
		}
	}
	byTask := map[string]submitRec{}
	taskOfCall := map[string]string{}
	for _, result := range results {
		if result.TaskID != "" {
			taskOfCall[result.CallID] = result.TaskID
		}
		switch {
		case strings.Contains(result.Content, `"replayed":true`):
			m.Replays++
		case strings.Contains(result.Content, `"waiting_on"`):
			m.Waits++
		case strings.Contains(result.Content, `"status":`) && strings.Contains(result.Content, `"reason":`):
			m.Attaches++
		}
	}
	for _, sub := range submits {
		if id := taskOfCall[sub.CallID]; id != "" {
			byTask[id] = sub
		}
	}
	for _, sub := range submits {
		violated := false
		for _, dep := range sub.Depends {
			prev, ok := byTask[dep]
			if !ok {
				continue
			}
			if !prev.OK || prev.End.IsZero() || !prev.End.Before(sub.Start) {
				violated = true
				break
			}
		}
		if violated {
			m.DependencyViolations++
		}
	}
	return m
}

type tapModel struct {
	inner llm.Model
	mu    sync.Mutex
	calls []callRec
	tools []toolRec
	seen  map[string]bool
	// opened counts open_goal calls.
	opened int
}

func (m *tapModel) openGoals() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opened
}

func (m *tapModel) Stream(ctx context.Context, request llm.Request) (<-chan llm.Delta, error) {
	m.note(request)
	stream, err := m.inner.Stream(ctx, request)
	if err != nil {
		return nil, err
	}
	out := make(chan llm.Delta, 16)
	go func() {
		defer close(out)
		for delta := range stream {
			m.noteCalls(delta.ToolCalls)
			out <- delta
		}
	}()
	return out, nil
}

func (m *tapModel) note(request llm.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	for _, message := range request.Messages {
		if message.Role != "tool" || message.ToolCallID == "" || m.seen["tool:"+message.ToolCallID] {
			continue
		}
		m.seen["tool:"+message.ToolCallID] = true
		var payload struct {
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal([]byte(message.Content), &payload)
		m.tools = append(m.tools, toolRec{CallID: message.ToolCallID, TaskID: payload.TaskID, Content: message.Content})
	}
}

func (m *tapModel) noteCalls(calls []llm.ToolCall) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	for _, call := range calls {
		if os.Getenv("ORB_BENCH_TRACE") == "1" && call.ID != "" && !m.seen["trace:"+call.ID] {
			m.seen["trace:"+call.ID] = true
			fmt.Fprintf(os.Stderr, "TRACE %s %s\n", call.Name, call.Arguments)
		}
		if call.Name == "open_goal" && call.ID != "" && !m.seen["open:"+call.ID] {
			m.seen["open:"+call.ID] = true
			m.opened++
		}
		if call.Name != "dispatch_agent" || call.ID == "" || m.seen["call:"+call.ID] {
			continue
		}
		m.seen["call:"+call.ID] = true
		var input struct {
			Agent       string `json:"agent"`
			Instruction string `json:"instruction"`
			Branch      struct {
				Title     string   `json:"title"`
				TaskID    string   `json:"task_id"`
				DependsOn []string `json:"depends_on"`
			} `json:"branch"`
		}
		if json.Unmarshal([]byte(call.Arguments), &input) != nil {
			continue
		}
		m.calls = append(m.calls, callRec{
			ID: call.ID, Agent: input.Agent, Instruction: input.Instruction,
			Title: strings.TrimSpace(input.Branch.Title), TaskID: strings.TrimSpace(input.Branch.TaskID),
			Depends: input.Branch.DependsOn,
		})
	}
}

func (m *tapModel) snapshot() ([]callRec, []toolRec) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]callRec(nil), m.calls...), append([]toolRec(nil), m.tools...)
}

type fakePort struct {
	id string
	mu sync.Mutex
	gateway.Events
	submits []submitRec
}

func (p *fakePort) Describe() gateway.Descriptor {
	return gateway.Descriptor{ID: p.id, Name: p.id, Availability: gateway.Ready}
}
func (p *fakePort) Subscribe(fn func(gateway.Event)) func() { return p.Events.Subscribe(fn) }
func (*fakePort) Close() error                              { return nil }
func (*fakePort) Start(context.Context) error               { return nil }
func (p *fakePort) Health(context.Context) gateway.Descriptor {
	return p.Describe()
}
func (*fakePort) Update(context.Context, string, string) error { return gateway.ErrUnsupported }
func (*fakePort) Cancel(context.Context, string) error         { return nil }
func (*fakePort) RespondAuthorization(context.Context, string, string, string) error {
	return gateway.ErrUnsupported
}
func (*fakePort) RespondInput(context.Context, string, string, string) error {
	return gateway.ErrUnsupported
}
func (*fakePort) Sessions(context.Context) ([]gateway.SessionInfo, error) { return nil, nil }

func (p *fakePort) Submit(ctx context.Context, w gateway.Work) (gateway.Outcome, error) {
	rec := submitRec{Agent: p.id, Instruction: w.Instruction, Start: time.Now()}
	if err := ctx.Err(); err != nil {
		rec.End = time.Now()
		p.record(rec)
		return gateway.Outcome{}, err
	}
	rec.End = time.Now()
	rec.OK = true
	p.record(rec)
	return gateway.Outcome{StopReason: "end_turn", SessionID: "session-" + p.id, Text: report(p.id)}, nil
}

// report is a complete, verifiable agent report, so the Main Agent has no
// reason to redo work because a result looked empty.
func report(agent string) string {
	if agent == "tester" {
		return "Ran `go test ./payment/...`: 48 passed, 0 failed, including 6 new tests for retry backoff, " +
			"the attempt cap, and no duplicate charge on retry. Exit status 0."
	}
	return "Added bounded retries to the payment client: up to 3 attempts with exponential backoff (100ms, 200ms, 400ms) " +
		"on network errors, timeouts, 429 and 5xx; 4xx are not retried. Each charge carries an idempotency key, so a retry " +
		"cannot charge twice. Changed payment/client.go and added payment/retry.go. Build passes."
}

func (p *fakePort) record(rec submitRec) {
	p.mu.Lock()
	p.submits = append(p.submits, rec)
	p.mu.Unlock()
}

func (p *fakePort) snapshot() []submitRec {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]submitRec(nil), p.submits...)
}

type gatewayPorts []*fakePort

func (g gatewayPorts) snapshot() []submitRec {
	var all []submitRec
	for _, port := range g {
		all = append(all, port.snapshot()...)
	}
	return all
}

type staticSecrets struct{ key string }

func (s staticSecrets) Lookup(context.Context, string) (string, error) {
	if strings.TrimSpace(s.key) == "" {
		return "", errors.New("model credential is unavailable")
	}
	return s.key, nil
}

type memStore struct{}

func (memStore) LoadTasks(context.Context) ([]task.Task, error) { return nil, nil }
func (memStore) SaveTask(context.Context, task.Task) error      { return nil }

func deepseekKey(ctx context.Context) (string, error) {
	if key := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")); key != "" {
		return key, nil
	}
	store := &keychain.Store{}
	if key, err := store.Lookup(ctx, "brain/deepseek"); err == nil && strings.TrimSpace(key) != "" {
		return strings.TrimSpace(key), nil
	}
	key, err := store.ReadService(ctx, keychain.DeepSeekService)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(key), nil
}

func normalize(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func oneLine(text string) string {
	text = normalize(text)
	if len(text) > 160 {
		return text[:160]
	}
	return text
}

func writeReport(report benchReport) error {
	report.Notes = "Tokens are 0 because the Main Agent stream does not report usage. Duplicates are a second gateway submit of the same agent, normalized instruction, and branch title while that submit was in flight or after it succeeded."
	root, err := repoRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".workspace", "research", "orchestration", "bench")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	base := filepath.Join(dir, report.Label)
	if err := os.WriteFile(base+".json", append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(base+".md", []byte(markdown(report)), 0o644)
}

func markdown(report benchReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Dispatch gate benchmark (%s)\n\n", report.Label)
	fmt.Fprintf(&b, "Model: `%s`. Trials per scenario: %d.\n\n", report.Model, report.Trials)
	b.WriteString("| Scenario | Mean submits | Follow-up submits | Goals opened | Mean duplicates | Mean dependency violations | Mean replays | Mean attaches | Mean waits | Mean wall |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, sc := range report.Scenarios {
		fmt.Fprintf(&b, "| %s | %.2f | %.2f | %.2f | %.2f | %.2f | %.2f | %.2f | %.2f | %.0f ms |\n",
			sc.Name, sc.Mean.Submits, sc.Mean.FollowupSubmits, sc.Mean.GoalsOpened, sc.Mean.Duplicates, sc.Mean.DependencyViolations,
			sc.Mean.Replays, sc.Mean.Attaches, sc.Mean.Waits, sc.Mean.WallMS)
	}
	b.WriteString("\n")
	b.WriteString(report.Notes)
	b.WriteString("\n")
	return b.String()
}

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("repo root was not found")
		}
		dir = parent
	}
}
