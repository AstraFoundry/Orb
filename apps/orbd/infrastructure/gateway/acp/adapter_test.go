package acp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
)

type pipeProc struct {
	in   io.WriteCloser
	out  io.ReadCloser
	stop func()
	once sync.Once
}

func (p *pipeProc) stdin() io.WriteCloser { return p.in }
func (p *pipeProc) stdout() io.ReadCloser { return p.out }
func (p *pipeProc) kill()                 { p.once.Do(p.stop) }

type transcript struct {
	mu       sync.Mutex
	prompts  []string
	sessions int
	mcp      []string
	cwds     map[string]string
	loaded   []sdk.LoadSessionRequest
}

func (t *transcript) addPrompt(text string) {
	t.mu.Lock()
	t.prompts = append(t.prompts, text)
	t.mu.Unlock()
}

func (t *transcript) snapshot() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.prompts...)
}

type scripted struct {
	rec          *transcript
	conn         *sdk.AgentSideConnection
	delegate     bool
	version      string
	sessionDelay time.Duration
	projectTools func(context.Context, string, string) error
	load         bool
	onPrompt     func(context.Context, sdk.PromptRequest) error
	onCancel     func(sdk.SessionId)
	config       []sdk.SessionConfigOption
	onSetConfig  func(sdk.SetSessionConfigOptionRequest) (sdk.SetSessionConfigOptionResponse, error)
}

func (s *scripted) Authenticate(context.Context, sdk.AuthenticateRequest) (sdk.AuthenticateResponse, error) {
	return sdk.AuthenticateResponse{}, nil
}
func (s *scripted) Logout(context.Context, sdk.LogoutRequest) (sdk.LogoutResponse, error) {
	return sdk.LogoutResponse{}, nil
}
func (s *scripted) Cancel(_ context.Context, n sdk.CancelNotification) error {
	if s.onCancel != nil {
		s.onCancel(n.SessionId)
	}
	return nil
}
func (s *scripted) CloseSession(context.Context, sdk.CloseSessionRequest) (sdk.CloseSessionResponse, error) {
	return sdk.CloseSessionResponse{}, nil
}
func (s *scripted) DeleteSession(context.Context, sdk.DeleteSessionRequest) (sdk.DeleteSessionResponse, error) {
	return sdk.DeleteSessionResponse{}, nil
}
func (s *scripted) ListSessions(context.Context, sdk.ListSessionsRequest) (sdk.ListSessionsResponse, error) {
	return sdk.ListSessionsResponse{}, nil
}
func (s *scripted) ResumeSession(context.Context, sdk.ResumeSessionRequest) (sdk.ResumeSessionResponse, error) {
	return sdk.ResumeSessionResponse{ConfigOptions: s.config}, nil
}
func (s *scripted) LoadSession(_ context.Context, req sdk.LoadSessionRequest) (sdk.LoadSessionResponse, error) {
	s.rec.mu.Lock()
	defer s.rec.mu.Unlock()
	s.rec.loaded = append(s.rec.loaded, req)
	if _, ok := s.rec.cwds[string(req.SessionId)]; !ok {
		return sdk.LoadSessionResponse{}, sdk.NewMethodNotFound("unknown session")
	}
	return sdk.LoadSessionResponse{ConfigOptions: s.config}, nil
}
func (s *scripted) SetSessionConfigOption(_ context.Context, req sdk.SetSessionConfigOptionRequest) (sdk.SetSessionConfigOptionResponse, error) {
	if s.onSetConfig != nil {
		return s.onSetConfig(req)
	}
	return sdk.SetSessionConfigOptionResponse{}, nil
}
func (s *scripted) SetSessionMode(context.Context, sdk.SetSessionModeRequest) (sdk.SetSessionModeResponse, error) {
	return sdk.SetSessionModeResponse{}, nil
}

func (s *scripted) Initialize(context.Context, sdk.InitializeRequest) (sdk.InitializeResponse, error) {
	caps := sdk.AgentCapabilities{LoadSession: s.load}
	if s.delegate {
		caps.McpCapabilities.Http = true
	}
	var info *sdk.Implementation
	if s.version != "" {
		info = &sdk.Implementation{Name: "fake", Version: s.version}
	}
	return sdk.InitializeResponse{ProtocolVersion: sdk.ProtocolVersionNumber, AgentCapabilities: caps, AgentInfo: info}, nil
}

func (s *scripted) NewSession(ctx context.Context, req sdk.NewSessionRequest) (sdk.NewSessionResponse, error) {
	if s.sessionDelay > 0 {
		select {
		case <-ctx.Done():
			return sdk.NewSessionResponse{}, ctx.Err()
		case <-time.After(s.sessionDelay):
		}
	}
	s.rec.mu.Lock()
	s.rec.sessions++
	id := "sess-" + itoa(s.rec.sessions)
	if s.rec.cwds == nil {
		s.rec.cwds = make(map[string]string)
	}
	s.rec.cwds[id] = req.Cwd
	if len(req.McpServers) > 0 && req.McpServers[0].Http != nil {
		s.rec.mcp = append(s.rec.mcp, req.McpServers[0].Http.Url)
	}
	s.rec.mu.Unlock()
	return sdk.NewSessionResponse{SessionId: sdk.SessionId(id), ConfigOptions: s.config}, nil
}

func (s *scripted) Prompt(ctx context.Context, req sdk.PromptRequest) (sdk.PromptResponse, error) {
	if s.onPrompt != nil {
		if err := s.onPrompt(ctx, req); err != nil {
			return sdk.PromptResponse{}, err
		}
	}
	raw, _ := json.Marshal(req.Prompt)
	text := string(raw)
	s.rec.addPrompt(text)
	switch {
	case strings.Contains(text, "Summarize the verified project results"):
		_ = s.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: req.SessionId, Update: sdk.UpdateAgentMessageText("summary")})
	case s.delegate && strings.Contains(text, "project-body"):
		_ = s.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: req.SessionId, Update: sdk.UpdateAgentMessageText("project done")})
	case s.projectTools != nil && len(s.mcpURL()) > 0:
		if err := s.projectTools(ctx, s.mcpURL(), text); err != nil {
			return sdk.PromptResponse{}, err
		}
	case s.delegate && len(s.mcpURL()) > 0:
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"session_start","arguments":{"prompt":"project-body","title":"Demo"}}}`
		resp, err := http.Post(s.mcpURL(), "application/json", strings.NewReader(body))
		if err != nil {
			return sdk.PromptResponse{}, err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return sdk.PromptResponse{}, errStatus(resp.StatusCode)
		}
	default:
		_ = s.conn.SessionUpdate(ctx, sdk.SessionNotification{SessionId: req.SessionId, Update: sdk.UpdateAgentMessageText("direct")})
	}
	return sdk.PromptResponse{StopReason: sdk.StopReasonEndTurn}, nil
}

func (s *scripted) mcpURL() string {
	s.rec.mu.Lock()
	defer s.rec.mu.Unlock()
	if len(s.rec.mcp) == 0 {
		return ""
	}
	return s.rec.mcp[0]
}

type statusErr int

func (e statusErr) Error() string { return http.StatusText(int(e)) }
func errStatus(code int) error    { return statusErr(code) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [8]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

func newTestAdapter(t *testing.T, agent *scripted) *Adapter {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "agent")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	adapter, err := New(Config{
		Command:    Command{ID: "codex", Name: "Codex", Argv: []string{bin}},
		DefaultCwd: dir, Home: dir, SessionLockDir: filepath.Join(dir, "locks"),
	})
	if err != nil {
		t.Fatal(err)
	}
	adapter.spawn = func(context.Context, []string, string, []string, *os.File) (process, error) {
		clientToAgentR, clientToAgentW := io.Pipe()
		agentToClientR, agentToClientW := io.Pipe()
		sessionAgent := *agent
		conn := sdk.NewAgentSideConnection(&sessionAgent, agentToClientW, clientToAgentR)
		conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
		sessionAgent.conn = conn
		return &pipeProc{in: clientToAgentW, out: agentToClientR, stop: func() {
			_ = clientToAgentW.Close()
			_ = agentToClientW.Close()
			_ = clientToAgentR.Close()
			_ = agentToClientR.Close()
		}}, nil
	}
	t.Cleanup(func() { _ = adapter.Close() })
	return adapter
}

func TestDirectSessionReusesCoordinatorAndRefreshesInstructions(t *testing.T) {
	rec := &transcript{}
	adapter := newTestAdapter(t, &scripted{rec: rec})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cwd := t.TempDir()
	first, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "fix the test", Cwd: cwd, Conversation: "earlier note"})
	if err != nil {
		t.Fatal(err)
	}
	if first.StopReason != "end_turn" || first.Text != "direct" || first.SessionID == "" {
		t.Fatalf("first = %+v", first)
	}
	prompts := rec.snapshot()
	if len(prompts) != 1 || !strings.Contains(prompts[0], "Act as Orb's backend agent") || strings.Contains(prompts[0], "Project session routing") || !strings.Contains(prompts[0], "reference only") {
		t.Fatalf("first prompt = %s", prompts)
	}
	second, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "again", Cwd: cwd})
	if err != nil {
		t.Fatal(err)
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("coordinator changed from %s to %s", first.SessionID, second.SessionID)
	}
	prompts = rec.snapshot()
	if len(prompts) != 2 || strings.Contains(prompts[1], "Project session routing") {
		t.Fatalf("second prompt refreshed early: %s", prompts[1])
	}
	binding, ok := adapter.sessions.Coordinator("codex", "owner")
	if !ok || binding.PromptTurns != 2 {
		t.Fatalf("turns = %+v %v", binding, ok)
	}
	binding.PromptTurns = coordinatorRefreshInterval
	if err := adapter.sessions.Save(ctx, binding); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "later", Cwd: cwd}); err != nil {
		t.Fatal(err)
	}
	prompts = rec.snapshot()
	if !strings.Contains(prompts[2], "Act as Orb's backend agent") {
		t.Fatalf("round 21 omitted the prefix: %s", prompts[2])
	}

	other := filepath.Join(cwd, "project")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	project, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "elsewhere", Cwd: other})
	if err != nil {
		t.Fatal(err)
	}
	if project.SessionID == first.SessionID {
		t.Fatal("a different directory reused the coordinator")
	}
	rec.mu.Lock()
	sessions := rec.sessions
	rec.mu.Unlock()
	if sessions != 2 {
		t.Fatalf("native sessions = %d", sessions)
	}
}

func TestCoordinatorDelegatesToAProjectSession(t *testing.T) {
	rec := &transcript{}
	adapter := newTestAdapter(t, &scripted{rec: rec, delegate: true})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var delegated bool
	adapter.Subscribe(func(event gateway.Event) {
		if event.Kind == gateway.EvDelegated {
			delegated = true
		}
	})
	out, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "do the project", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "summary" || !delegated {
		t.Fatalf("outcome = %+v delegated %v prompts %v", out, delegated, rec.snapshot())
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), "summary") {
		t.Fatal(string(raw))
	}
	prompts := rec.snapshot()
	joined := strings.Join(prompts, "\n")
	if !strings.Contains(joined, "project-body") || !strings.Contains(joined, "project done") {
		t.Fatalf("prompts = %s", joined)
	}
}

func TestContinuationMustMatchARecordedCoordinator(t *testing.T) {
	rec := &transcript{}
	adapter := newTestAdapter(t, &scripted{rec: rec})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Continuation: []byte(`{"version":1,"coordinator":"missing"}`)}); err != gateway.ErrSession {
		t.Fatalf("unknown continuation err = %v", err)
	}
	if rec.sessions != 0 {
		t.Fatal("invalid continuation started a process")
	}
}

func TestCodexSessionOpenWaitsOutASlowAdapter(t *testing.T) {
	rec := &transcript{}
	adapter := newTestAdapter(t, &scripted{rec: rec, sessionDelay: 20 * time.Second})
	if adapter.sessionTimeout() != probeTimeout {
		t.Fatalf("codex session timeout = %s", adapter.sessionTimeout())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	out, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "direct" || rec.sessions != 1 {
		t.Fatalf("outcome = %+v sessions %d", out, rec.sessions)
	}
}

func TestOtherAgentsKeepTheShortSessionBudget(t *testing.T) {
	adapter, err := New(Config{Command: Command{ID: "cursor", Name: "Cursor", Argv: []string{"cursor-agent", "acp"}}, DefaultCwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	if adapter.sessionTimeout() != controlTimeout {
		t.Fatalf("cursor session timeout = %s", adapter.sessionTimeout())
	}
}

func TestHealthReportsMissingAndReady(t *testing.T) {
	missing, err := New(Config{Command: Command{ID: "ghost", Argv: []string{"orb-definitely-missing-agent"}}, DefaultCwd: t.TempDir(), Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = missing.Close() })
	if got := missing.Health(context.Background()); got.Availability != gateway.Missing {
		t.Fatalf("missing = %+v", got)
	}

	rec := &transcript{}
	adapter := newTestAdapter(t, &scripted{rec: rec, version: "9.9.9"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := adapter.Health(ctx)
	if got.Availability != gateway.Ready || got.Version != "9.9.9" {
		t.Fatalf("health = %+v", got)
	}
}

func TestCatalogResolveAndChildEnv(t *testing.T) {
	if len(Commands()) != 8 {
		t.Fatalf("catalog = %d", len(Commands()))
	}
	dir := t.TempDir()
	binDir := filepath.Join(dir, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "orb-test-agent")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	adapter, err := New(Config{Command: Command{ID: "cursor", Argv: []string{"orb-test-agent", "acp"}}, DefaultCwd: dir, Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	argv, err := adapter.resolveArgv([]string{"orb-test-agent", "acp"})
	if err != nil || argv[0] != bin {
		t.Fatalf("resolve = %v %v", argv, err)
	}
	env := adapter.childEnv([]string{"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=abc", "FOO=bar", "PATH=/usr/bin"})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "CLAUDECODE") || strings.Contains(joined, "CLAUDE_CODE_") || !strings.Contains(joined, "FOO=bar") {
		t.Fatalf("env = %s", joined)
	}
	if !strings.Contains(joined, filepath.Join(dir, ".local", "bin")) {
		t.Fatalf("PATH lost the user bin: %s", joined)
	}
}

func TestCoordinatorQueueDoesNotOverlap(t *testing.T) {
	queue := &fifo{}
	ctx := context.Background()
	hold, err := queue.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := queue.acquire(cancelled)
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		queue.mu.Lock()
		waiting := len(queue.waiters)
		queue.mu.Unlock()
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second turn did not queue")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled waiter acquired the coordinator")
	}
	hold()
}

func TestBranchPresentationNeedsMountedHTTPTools(t *testing.T) {
	for _, httpMCP := range []bool{false, true} {
		rec := &transcript{}
		adapter := newTestAdapter(t, &scripted{rec: rec, delegate: httpMCP})
		adapter.cfg.ExtraMCP = []sdk.McpServer{{Http: &sdk.McpServerHttpInline{Type: "http", Name: "orb-surface"}}}
		_, err := adapter.Submit(t.Context(), gateway.Work{Owner: "test", BranchID: "branch", NewSessionID: "session", GoalID: "goal-pricing", Instruction: "project-body", ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		prompts := rec.snapshot()
		if len(prompts) != 1 {
			t.Fatal(prompts)
		}
		for _, want := range []string{"goal-pricing", "orb_surface_asset", "orb_surface_open", "orb_surface_patch"} {
			if strings.Contains(prompts[0], want) != httpMCP {
				t.Fatalf("HTTP=%v prompt %s", httpMCP, prompts[0])
			}
		}
	}
}
