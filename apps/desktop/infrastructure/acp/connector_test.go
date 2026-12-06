package acp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/acp-go-sdk"
	"orb.local/core/application"
	"orb.local/core/domain"
)

func TestCatalogAndResolve(t *testing.T) {
	c := New()
	t.Cleanup(c.Shutdown)
	known := c.Known()
	if len(known) != 8 {
		t.Fatalf("catalog = %d, want 8", len(known))
	}
	want := []struct {
		id   domain.AgentID
		name string
	}{
		{"cursor", "Cursor"},
		{"agy", "Antigravity"},
		{"claude", "Claude Code"},
		{"codex", "Codex"},
		{"opencode", "OpenCode"},
		{"kimi", "Kimi"},
		{"qwen", "Qwen"},
		{"gemini", "Gemini"},
	}
	for i, w := range want {
		if known[i].ID != w.id || known[i].Name != w.name {
			t.Fatalf("known[%d] = %s %q", i, known[i].ID, known[i].Name)
		}
		if known[i].Availability != domain.AgentUnknown {
			t.Fatalf("%s availability %s", w.id, known[i].Availability)
		}
	}

	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(bin, "cursor-agent")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.home = home
	got, ok := c.look("cursor-agent")
	if !ok || got != tool {
		t.Fatalf("look = %q %v, want %s", got, ok, tool)
	}
	argv, err := c.resolveArgv([]string{"cursor-agent", "acp"})
	if err != nil || argv[0] != tool || argv[1] != "acp" {
		t.Fatalf("resolve = %v %v", argv, err)
	}
	if _, err := c.resolveArgv([]string{"not-a-real-orb-agent"}); !os.IsNotExist(err) && err != errMissing {
		t.Fatalf("missing err = %v", err)
	}
}

func TestScrubEnv(t *testing.T) {
	c := New()
	t.Cleanup(c.Shutdown)
	env := c.childEnv([]string{
		"CLAUDECODE=1",
		"CLAUDE_CODE_SESSION_ID=abc",
		"CLAUDE_CODE_MESSAGING_TOKEN=secret",
		"ELECTRON_RUN_AS_NODE=1",
		"FOO=bar",
		"PATH=/usr/bin",
	})
	got := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		if _, dup := got[k]; dup && k != "PATH" {
			t.Fatalf("duplicate %s", k)
		}
		got[k] = v
	}
	for _, k := range []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_MESSAGING_TOKEN", "ELECTRON_RUN_AS_NODE"} {
		if _, ok := got[k]; ok {
			t.Fatalf("%s was not scrubbed", k)
		}
	}
	if got["FOO"] != "bar" {
		t.Fatalf("FOO = %q", got["FOO"])
	}
	if !strings.Contains(got["PATH"], filepath.Join(c.home, ".local", "bin")) {
		t.Fatalf("PATH %s missing install dir", got["PATH"])
	}
	if strings.Contains(got["PATH"], "CLAUDECODE") {
		t.Fatal(got["PATH"])
	}
}

func TestInsideCwd(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a.txt")
	if err := os.WriteFile(file, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := inside(root, file); err != nil {
		t.Fatal(err)
	}
	if _, err := inside(root, "/etc/passwd"); err == nil {
		t.Fatal("path outside cwd was accepted")
	}
	escape := filepath.Join(root, "escape")
	if err := os.Symlink("/etc/passwd", escape); err != nil {
		t.Fatal(err)
	}
	if _, err := inside(root, escape); err == nil {
		t.Fatal("symlink out of cwd was accepted")
	}
	nested := filepath.Join(root, "sub", "new.txt")
	if _, err := inside(root, nested); err != nil {
		t.Fatal(err)
	}
}

func TestKillProcessGroup(t *testing.T) {
	proc, err := startChild(context.Background(), []string{"/bin/sleep", "60"}, t.TempDir(), os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	ch := proc.(*child)
	pid := ch.pgid
	t.Cleanup(func() { ch.kill() })
	ch.kill()
	if !waitDead(pid, 2*time.Second) {
		t.Fatalf("pid %d still running", pid)
	}
}

func TestWatchdogKillsOnParentClose(t *testing.T) {
	proc, err := startChild(context.Background(), []string{"/bin/sleep", "60"}, t.TempDir(), os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	ch := proc.(*child)
	if ch.hold == nil {
		t.Fatal("watchdog did not start")
	}
	pid := ch.pgid
	t.Cleanup(func() { ch.kill() })
	if err := ch.hold.Close(); err != nil {
		t.Fatal(err)
	}
	if !waitDead(pid, 3*time.Second) {
		t.Fatalf("pid %d still running after the liveness pipe closed", pid)
	}
}

func waitDead(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if err != nil {
			return true
		}
		time.Sleep(30 * time.Millisecond)
	}
	return false
}

func TestReadableProblems(t *testing.T) {
	usage := acp.NewRequestError(-32603, "You've hit your usage limit. Try again at 3pm.", map[string]any{
		"codex_error_info": "usage_limit_exceeded",
	})
	if got := readable(usage); !strings.Contains(got, "usage limit") {
		t.Fatalf("usage problem %q", got)
	}
	loc := acp.NewRequestError(-32603, "Internal error", map[string]any{
		"message": "User location is not supported for the API use.",
	})
	if got := readable(loc); !strings.Contains(got, "location is not supported") {
		t.Fatalf("location problem %q", got)
	}
	block := acp.NewRequestError(-32000, "This client is no longer supported. Please migrate to the Antigravity suite.", nil)
	if !geminiBlocked("gemini", block) {
		t.Fatal("expected gemini product block")
	}
	if geminiBlocked("kimi", block) {
		t.Fatal("kimi is not the gemini product block")
	}
}

func TestChunksToolsAndTurn(t *testing.T) {
	ag := &fakeAgent{load: true, version: "9.9.9"}
	ag.onPrompt = func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		send := func(u acp.SessionUpdate) {
			if err := a.connection().SessionUpdate(ctx, acp.SessionNotification{SessionId: params.SessionId, Update: u}); err != nil {
				t.Errorf("update: %v", err)
			}
		}
		send(acp.UpdateAgentThoughtText("hmm"))
		send(acp.UpdateAgentThoughtText("!"))
		send(acp.UpdateAgentMessageText("po"))
		send(acp.UpdateAgentMessageText("ng"))
		send(acp.UpdatePlan(acp.PlanEntry{Content: "Reply", Priority: acp.PlanEntryPriorityHigh, Status: acp.PlanEntryStatusCompleted}))
		send(acp.StartToolCall("t1", "Run tests",
			acp.WithStartKind(acp.ToolKindExecute),
			acp.WithStartStatus(acp.ToolCallStatusPending),
			acp.WithStartRawInput(map[string]any{"command": "go test"}),
		))
		send(acp.UpdateToolCall("t1",
			acp.WithUpdateStatus(acp.ToolCallStatusCompleted),
			acp.WithUpdateLocations([]acp.ToolCallLocation{{Path: "/tmp/a.go"}}),
			acp.WithUpdateContent([]acp.ToolCallContent{
				acp.ToolContent(acp.TextBlock(strings.Repeat("x", excerptLimit+50))),
				acp.ToolDiffContent("/tmp/a.go", "new", "old"),
			}),
		))
		send(acp.SessionUpdate{SessionInfoUpdate: &acp.SessionSessionInfoUpdate{Title: acp.PatchSet("Pong")}})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	c := attach(t, ag)
	dir := t.TempDir()
	id := domain.SessionID("s")
	if _, err := c.Start(context.Background(), domain.Agent{ID: "cursor", Name: "Cursor", Command: []string{"fake"}}, id, dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), id, "hi"); err != nil {
		t.Fatal(err)
	}
	var thought, text string
	var tool *domain.ToolCall
	var plan []domain.PlanStep
	var title string
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			switch ev.Kind {
			case application.AgentEntry:
				switch ev.Entry.Kind {
				case domain.EntryThought:
					thought = ev.Entry.Text
				case domain.EntryAgent:
					text = ev.Entry.Text
				case domain.EntryTool:
					tool = ev.Entry.Tool
				case domain.EntryPlan:
					plan = ev.Entry.Plan
				}
			case application.AgentRenamed:
				title = ev.Entry.Text
			case application.AgentTurnEnded:
				if ev.StopReason != string(acp.StopReasonEndTurn) {
					t.Fatalf("stop %s", ev.StopReason)
				}
				if text != "pong" || thought != "hmm!" {
					t.Fatalf("text %q thought %q", text, thought)
				}
				if title != "Pong" {
					t.Fatalf("title %q", title)
				}
				if len(plan) != 1 || plan[0].Text != "Reply" || plan[0].Status != domain.PlanCompleted {
					t.Fatalf("plan %+v", plan)
				}
				if tool == nil || tool.ID != "t1" || tool.Status != domain.ToolCompleted || tool.Kind != "execute" {
					t.Fatalf("tool %+v", tool)
				}
				if tool.Title != "Run tests" || len(tool.Locations) != 1 || tool.Locations[0] != "/tmp/a.go" {
					t.Fatalf("tool fields %+v", tool)
				}
				if len(tool.Output) != excerptLimit || len(tool.Diffs) != 1 || tool.Diffs[0].NewText != "new" || tool.Diffs[0].OldText != "old" {
					t.Fatalf("tool body %q diffs %+v", tool.Output, tool.Diffs)
				}
				return
			case application.AgentFailed:
				t.Fatal(ev.Err)
			}
		case <-deadline:
			t.Fatalf("timeout text %q thought %q title %q", text, thought, title)
		}
	}
}

func TestPermissionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ag := &fakeAgent{}
	ag.onPrompt = func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		read, err := a.connection().ReadTextFile(ctx, acp.ReadTextFileRequest{
			SessionId: params.SessionId,
			Path:      filepath.Join(a.cwd, "hello.txt"),
		})
		if err != nil || read.Content != "hello\n" {
			return acp.PromptResponse{}, errString("read " + errText(err) + " content " + read.Content)
		}
		_, err = a.connection().WriteTextFile(ctx, acp.WriteTextFileRequest{
			SessionId: params.SessionId,
			Path:      filepath.Join(a.cwd, "note.txt"),
			Content:   "nope",
		})
		if err == nil {
			return acp.PromptResponse{}, errString("write without permission succeeded")
		}
		resp, err := a.connection().RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "w1",
				Title:      acp.PatchSet("Write note"),
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Status:     acp.PatchSet(acp.ToolCallStatusPending),
				RawInput:   acp.PatchSet(json.RawMessage(`{"path":"` + filepath.Join(a.cwd, "note.txt") + `"}`)),
			},
			Options: []acp.PermissionOption{
				{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "deny", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if resp.Outcome.Selected == nil || resp.Outcome.Selected.OptionId != "allow" {
			return acp.PromptResponse{}, errString("option was not allow")
		}
		if _, err := a.connection().WriteTextFile(ctx, acp.WriteTextFileRequest{
			SessionId: params.SessionId,
			Path:      filepath.Join(a.cwd, "note.txt"),
			Content:   "world",
		}); err != nil {
			return acp.PromptResponse{}, err
		}
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	c := attach(t, ag)
	id := domain.SessionID("s")
	if _, err := c.Start(context.Background(), domain.Agent{ID: "opencode", Name: "OpenCode", Command: []string{"fake"}}, id, dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), id, "write"); err != nil {
		t.Fatal(err)
	}
	ev := waitKind(t, c.Events(), application.AgentPermission, 3*time.Second)
	p := ev.Permission
	if p == nil || p.Title != "Write note" || p.Kind != "edit" || !strings.Contains(p.Detail, "note.txt") {
		t.Fatalf("permission %+v", p)
	}
	if len(p.Options) != 2 || p.Options[0].ID != "allow" || p.Options[0].Kind != domain.AllowOnce {
		t.Fatalf("options %+v", p.Options)
	}
	select {
	case early := <-c.Events():
		if early.Kind == application.AgentPermission {
			t.Fatal("second permission was delivered before the first was answered")
		}
	default:
	}
	if err := c.Answer(id, p.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	end := waitKind(t, c.Events(), application.AgentTurnEnded, 3*time.Second)
	if end.StopReason != string(acp.StopReasonEndTurn) {
		t.Fatalf("stop %s", end.StopReason)
	}
	got, err := os.ReadFile(filepath.Join(dir, "note.txt"))
	if err != nil || string(got) != "world" {
		t.Fatalf("note %q %v", got, err)
	}
}

func TestPermissionQueue(t *testing.T) {
	ag := &fakeAgent{}
	ag.onPrompt = func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		ask := func(id, title string) error {
			_, err := a.connection().RequestPermission(ctx, acp.RequestPermissionRequest{
				SessionId: params.SessionId,
				ToolCall: acp.ToolCallUpdate{
					ToolCallId: acp.ToolCallId(id),
					Title:      acp.PatchSet(title),
					Kind:       acp.PatchSet(acp.ToolKindExecute),
				},
				Options: []acp.PermissionOption{{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce}},
			})
			return err
		}
		errCh := make(chan error, 2)
		go func() { errCh <- ask("a", "First") }()
		go func() { errCh <- ask("b", "Second") }()
		if err := <-errCh; err != nil {
			return acp.PromptResponse{}, err
		}
		if err := <-errCh; err != nil {
			return acp.PromptResponse{}, err
		}
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	c := attach(t, ag)
	id := domain.SessionID("s")
	dir := t.TempDir()
	if _, err := c.Start(context.Background(), domain.Agent{ID: "cursor", Name: "Cursor", Command: []string{"fake"}}, id, dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), id, "q"); err != nil {
		t.Fatal(err)
	}
	first := waitKind(t, c.Events(), application.AgentPermission, 3*time.Second)
	time.Sleep(40 * time.Millisecond)
	select {
	case ev := <-c.Events():
		if ev.Kind == application.AgentPermission {
			t.Fatal("queued permission was shown immediately")
		}
	default:
	}
	if err := c.Answer(id, first.Permission.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	second := waitKind(t, c.Events(), application.AgentPermission, 3*time.Second)
	if second.Permission.ID == first.Permission.ID {
		t.Fatal("same permission twice")
	}
	if err := c.Answer(id, second.Permission.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	if ev := waitKind(t, c.Events(), application.AgentTurnEnded, 3*time.Second); ev.StopReason != "end_turn" {
		t.Fatalf("stop %s", ev.StopReason)
	}
}

func TestCancelAnswersPermissionAndStopsTurn(t *testing.T) {
	ag := &fakeAgent{}
	ag.onPrompt = func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		// Detach from the prompt ctx. session/cancel cancels that ctx, and the
		// Go SDK picks at random when the response and the cancellation are
		// both ready, so the cancelled outcome would be discarded.
		resp, err := a.connection().RequestPermission(context.Background(), acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall:  acp.ToolCallUpdate{ToolCallId: "t", Title: acp.PatchSet("Run"), Kind: acp.PatchSet(acp.ToolKindExecute)},
			Options:   []acp.PermissionOption{{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce}},
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if resp.Outcome.Cancelled == nil {
			return acp.PromptResponse{}, errString("permission was not cancelled")
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
	}
	c := attach(t, ag)
	id := domain.SessionID("s")
	if _, err := c.Start(context.Background(), domain.Agent{ID: "cursor", Name: "Cursor", Command: []string{"fake"}}, id, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), id, "stop"); err != nil {
		t.Fatal(err)
	}
	waitKind(t, c.Events(), application.AgentPermission, 3*time.Second)
	if err := c.Cancel(id); err != nil {
		t.Fatal(err)
	}
	ev := waitKind(t, c.Events(), application.AgentTurnEnded, 3*time.Second)
	if ev.StopReason != string(acp.StopReasonCancelled) {
		t.Fatalf("stop %s", ev.StopReason)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if ag.wasCancelled() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session/cancel did not reach the agent")
}

func TestFailureMapping(t *testing.T) {
	ag := &fakeAgent{}
	ag.onPrompt = func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		return acp.PromptResponse{}, acp.NewRequestError(-32603, "You've hit your usage limit. Try again at 3pm.", map[string]any{
			"codex_error_info": "usage_limit_exceeded",
		})
	}
	c := attach(t, ag)
	id := domain.SessionID("s")
	if _, err := c.Start(context.Background(), domain.Agent{ID: "codex", Name: "Codex", Command: []string{"fake"}}, id, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), id, "go"); err != nil {
		t.Fatal(err)
	}
	ev := waitKind(t, c.Events(), application.AgentFailed, 3*time.Second)
	if ev.Err == nil || !strings.Contains(ev.Err.Error(), "usage limit") {
		t.Fatalf("err %v", ev.Err)
	}
}

func TestProbeAuthGeminiAndHang(t *testing.T) {
	t.Run("auth", func(t *testing.T) {
		ag := &fakeAgent{authOnNew: true, terminalAuth: true, load: true}
		c := attach(t, ag)
		got := c.Probe(context.Background(), domain.Agent{ID: "kimi", Name: "Kimi", Command: []string{"fake"}})
		if got.Availability != domain.AgentNeedsAuth {
			t.Fatalf("availability %s problem %s", got.Availability, got.Problem)
		}
		if !strings.Contains(got.Problem, "Sign in to Kimi first") || !strings.Contains(got.Problem, "kimi acp --login") {
			t.Fatalf("problem %q", got.Problem)
		}
	})
	t.Run("gemini", func(t *testing.T) {
		ag := &fakeAgent{geminiBlock: true}
		c := attach(t, ag)
		got := c.Probe(context.Background(), domain.Agent{ID: "gemini", Name: "Gemini", Command: []string{"fake"}})
		if got.Availability != domain.AgentBroken || got.Problem != geminiProblem {
			t.Fatalf("%s %q", got.Availability, got.Problem)
		}
	})
	t.Run("hang", func(t *testing.T) {
		ag := &fakeAgent{hangInit: true}
		c := attach(t, ag)
		c.initializeTimeout = 200 * time.Millisecond
		c.probeTimeout = time.Second
		got := c.Probe(context.Background(), domain.Agent{ID: "qwen", Name: "Qwen", Command: []string{"fake"}})
		if got.Availability != domain.AgentBroken || got.Problem != didntAnswer {
			t.Fatalf("%s %q", got.Availability, got.Problem)
		}
	})
	t.Run("ready", func(t *testing.T) {
		ag := &fakeAgent{load: true, version: "1.2.3"}
		c := attach(t, ag)
		got := c.Probe(context.Background(), domain.Agent{ID: "opencode", Name: "OpenCode", Command: []string{"fake"}})
		if got.Availability != domain.AgentReady {
			t.Fatalf("%s %q", got.Availability, got.Problem)
		}
		if got.Version != "1.2.3" || !got.CanLoadSession {
			t.Fatalf("version %s load %v", got.Version, got.CanLoadSession)
		}
		if len(got.Modes) == 0 || got.Modes[0] != "agent" || len(got.Models) == 0 || got.Models[0] != "demo" {
			t.Fatalf("modes %v models %v", got.Modes, got.Models)
		}
	})
	t.Run("missing", func(t *testing.T) {
		c := New()
		t.Cleanup(c.Shutdown)
		got := c.Probe(context.Background(), domain.Agent{ID: "cursor", Name: "Cursor", Command: []string{"not-a-real-orb-agent-xyz"}})
		if got.Availability != domain.AgentMissing {
			t.Fatalf("%s %q", got.Availability, got.Problem)
		}
	})
}

func TestKimiPrefersResume(t *testing.T) {
	var mu sync.Mutex
	var last *fakeAgent
	c := New()
	c.initializeTimeout = 2 * time.Second
	c.spawn = func(ctx context.Context, argv []string, dir string, env []string) (process, error) {
		ag := &fakeAgent{load: true, resume: true}
		mu.Lock()
		last = ag
		mu.Unlock()
		return pipeTo(ag), nil
	}
	t.Cleanup(c.Shutdown)
	dir := t.TempDir()
	if _, err := c.Start(context.Background(), domain.Agent{ID: "kimi", Name: "Kimi", Command: []string{"fake"}}, "k", dir, "remote-1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	kimi := last
	mu.Unlock()
	if !kimi.flag(&kimi.sawResume) || kimi.flag(&kimi.sawLoad) || kimi.flag(&kimi.sawNew) {
		t.Fatalf("kimi resume=%v load=%v new=%v", kimi.flag(&kimi.sawResume), kimi.flag(&kimi.sawLoad), kimi.flag(&kimi.sawNew))
	}
	if _, err := c.Start(context.Background(), domain.Agent{ID: "cursor", Name: "Cursor", Command: []string{"fake"}}, "c", dir, "remote-2"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	cursor := last
	mu.Unlock()
	if !cursor.flag(&cursor.sawLoad) || cursor.flag(&cursor.sawResume) {
		t.Fatalf("cursor load=%v resume=%v", cursor.flag(&cursor.sawLoad), cursor.flag(&cursor.sawResume))
	}
	ev := waitKind(t, c.Events(), application.AgentEntry, 3*time.Second)
	if ev.Entry.Kind != domain.EntryUser || ev.Entry.Text != "earlier" {
		t.Fatalf("replay %+v", ev.Entry)
	}
}

func TestTerminalAfterGrant(t *testing.T) {
	ag := &fakeAgent{}
	ag.onPrompt = func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		_, err := a.connection().CreateTerminal(ctx, acp.CreateTerminalRequest{
			SessionId: params.SessionId,
			Command:   "/bin/echo",
			Args:      []string{"pong"},
		})
		if err == nil {
			return acp.PromptResponse{}, errString("terminal without permission succeeded")
		}
		resp, err := a.connection().RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "e1",
				Title:      acp.PatchSet("Echo"),
				Kind:       acp.PatchSet(acp.ToolKindExecute),
				RawInput:   acp.PatchSet(json.RawMessage(`{"command":"/bin/echo"}`)),
			},
			Options: []acp.PermissionOption{{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce}},
		})
		if err != nil || resp.Outcome.Selected == nil {
			return acp.PromptResponse{}, errString("permission " + errText(err))
		}
		created, err := a.connection().CreateTerminal(ctx, acp.CreateTerminalRequest{
			SessionId: params.SessionId,
			Command:   "/bin/echo",
			Args:      []string{"pong"},
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if _, err := a.connection().WaitForTerminalExit(ctx, acp.WaitForTerminalExitRequest{
			SessionId: params.SessionId, TerminalId: created.TerminalId,
		}); err != nil {
			return acp.PromptResponse{}, err
		}
		out, err := a.connection().TerminalOutput(ctx, acp.TerminalOutputRequest{
			SessionId: params.SessionId, TerminalId: created.TerminalId,
		})
		if err != nil || !strings.Contains(out.Output, "pong") {
			return acp.PromptResponse{}, errString("output " + out.Output + " " + errText(err))
		}
		_, _ = a.connection().ReleaseTerminal(ctx, acp.ReleaseTerminalRequest{SessionId: params.SessionId, TerminalId: created.TerminalId})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	c := attach(t, ag)
	id := domain.SessionID("s")
	if _, err := c.Start(context.Background(), domain.Agent{ID: "cursor", Name: "Cursor", Command: []string{"fake"}}, id, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), id, "echo"); err != nil {
		t.Fatal(err)
	}
	ev := waitKind(t, c.Events(), application.AgentPermission, 3*time.Second)
	if err := c.Answer(id, ev.Permission.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	end := waitKind(t, c.Events(), application.AgentTurnEnded, 3*time.Second)
	if end.StopReason != "end_turn" {
		t.Fatal(end.StopReason)
	}
}

func TestDropOldestKeepsCritical(t *testing.T) {
	c := New()
	t.Cleanup(c.Shutdown)
	for i := 0; i < 2000; i++ {
		c.bus.push(application.AgentEvent{
			Session: "s",
			Kind:    application.AgentEntry,
			Entry:   domain.Entry{Kind: domain.EntryAgent, Text: "x"},
		})
	}
	c.bus.push(application.AgentEvent{Session: "s", Kind: application.AgentTurnEnded, StopReason: "end_turn"})
	c.bus.push(application.AgentEvent{
		Session:    "s",
		Kind:       application.AgentPermission,
		Permission: &domain.PermissionRequest{ID: "keep"},
	})
	var texts int
	var sawStop, sawPerm bool
	deadline := time.After(3 * time.Second)
	for !sawStop || !sawPerm {
		select {
		case ev := <-c.Events():
			switch ev.Kind {
			case application.AgentEntry:
				texts++
			case application.AgentTurnEnded:
				sawStop = true
			case application.AgentPermission:
				sawPerm = ev.Permission != nil && ev.Permission.ID == "keep"
			}
		case <-deadline:
			t.Fatalf("timeout texts=%d stop=%v perm=%v", texts, sawStop, sawPerm)
		}
	}
	if texts >= 2000 {
		t.Fatalf("dropped no text chunks (%d)", texts)
	}
}

func attach(t *testing.T, ag *fakeAgent) *Connector {
	t.Helper()
	c := New()
	c.initializeTimeout = 2 * time.Second
	c.probeTimeout = 3 * time.Second
	c.spawn = func(ctx context.Context, argv []string, dir string, env []string) (process, error) {
		ag.mu.Lock()
		ag.cwd = dir
		ag.mu.Unlock()
		return pipeTo(ag), nil
	}
	t.Cleanup(c.Shutdown)
	return c
}

func pipeTo(ag *fakeAgent) process {
	agentRead, clientWrite := io.Pipe()
	clientRead, agentWrite := io.Pipe()
	side := acp.NewAgentSideConnection(ag, agentWrite, agentRead)
	side.SetLogger(slog.New(slog.DiscardHandler))
	ag.setConn(side)
	return &pipeProc{
		in:  clientWrite,
		out: clientRead,
		stop: func() {
			_ = clientWrite.Close()
			_ = clientRead.Close()
			_ = agentWrite.Close()
			_ = agentRead.Close()
		},
	}
}

type pipeProc struct {
	in   io.WriteCloser
	out  io.ReadCloser
	once sync.Once
	stop func()
}

func (p *pipeProc) stdin() io.WriteCloser { return p.in }
func (p *pipeProc) stdout() io.ReadCloser { return p.out }
func (p *pipeProc) stderrText() string    { return "" }
func (p *pipeProc) kill()                 { p.once.Do(p.stop) }

func waitKind(t *testing.T, ch <-chan application.AgentEvent, kind application.AgentEventKind, d time.Duration) application.AgentEvent {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case ev := <-ch:
			if ev.Kind == kind {
				return ev
			}
			if ev.Kind == application.AgentFailed && kind != application.AgentFailed {
				t.Fatalf("failed while waiting for %v: %v", kind, ev.Err)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %v", kind)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type fakeAgent struct {
	mu           sync.Mutex
	conn         *acp.AgentSideConnection
	cwd          string
	version      string
	load         bool
	resume       bool
	authOnNew    bool
	terminalAuth bool
	geminiBlock  bool
	hangInit     bool
	sawNew       bool
	sawLoad      bool
	sawResume    bool
	cancelled    bool
	onPrompt     func(ctx context.Context, a *fakeAgent, params acp.PromptRequest) (acp.PromptResponse, error)
}

var (
	_ acp.Agent       = (*fakeAgent)(nil)
	_ acp.AgentLoader = (*fakeAgent)(nil)
)

func (a *fakeAgent) setConn(c *acp.AgentSideConnection) {
	a.mu.Lock()
	a.conn = c
	a.mu.Unlock()
}

func (a *fakeAgent) connection() *acp.AgentSideConnection {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conn
}

func (a *fakeAgent) flag(p *bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return *p
}

func (a *fakeAgent) wasCancelled() bool { return a.flag(&a.cancelled) }

func (a *fakeAgent) Initialize(ctx context.Context, params acp.InitializeRequest) (acp.InitializeResponse, error) {
	if a.hangInit {
		<-ctx.Done()
		return acp.InitializeResponse{}, ctx.Err()
	}
	caps := acp.AgentCapabilities{LoadSession: a.load}
	if a.resume {
		caps.SessionCapabilities.Resume = &acp.SessionResumeCapabilities{}
	}
	var methods []acp.AuthMethod
	if a.terminalAuth {
		methods = []acp.AuthMethod{{Terminal: &acp.AuthMethodTerminalInline{
			Id:   "login",
			Name: "Log in",
			Args: []string{"--login"},
			Type: "terminal",
		}}}
	}
	ver := a.version
	if ver == "" {
		ver = "0"
	}
	return acp.InitializeResponse{
		ProtocolVersion:   acp.ProtocolVersionNumber,
		AgentCapabilities: caps,
		AgentInfo:         &acp.Implementation{Name: "fake", Version: ver},
		AuthMethods:       methods,
	}, nil
}

func (a *fakeAgent) NewSession(ctx context.Context, params acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	a.sawNew = true
	a.cwd = params.Cwd
	a.mu.Unlock()
	if a.geminiBlock {
		return acp.NewSessionResponse{}, acp.NewRequestError(-32000, "This client is no longer supported. Please migrate to the Antigravity suite of products.", nil)
	}
	if a.authOnNew {
		return acp.NewSessionResponse{}, acp.NewAuthRequired(nil)
	}
	models := acp.SessionConfigSelectOptionsUngrouped{{Value: "demo", Name: "Demo"}}
	return acp.NewSessionResponse{
		SessionId: "s1",
		Modes: &acp.SessionModeState{
			CurrentModeId:  "agent",
			AvailableModes: []acp.SessionMode{{Id: "agent", Name: "Agent"}, {Id: "plan", Name: "Plan"}},
		},
		ConfigOptions: []acp.SessionConfigOption{{Select: &acp.SessionConfigOptionSelect{
			Id:           "model",
			Name:         "Model",
			Category:     acp.Ptr(acp.SessionConfigOptionCategoryModel),
			Type:         "select",
			CurrentValue: "demo",
			Options:      acp.SessionConfigSelectOptions{Ungrouped: &models},
		}}},
	}, nil
}

func (a *fakeAgent) LoadSession(ctx context.Context, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	a.mu.Lock()
	a.sawLoad = true
	a.mu.Unlock()
	_ = a.connection().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update:    acp.UpdateUserMessageText("earlier"),
	})
	return acp.LoadSessionResponse{}, nil
}

func (a *fakeAgent) ResumeSession(ctx context.Context, params acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	a.mu.Lock()
	a.sawResume = true
	a.mu.Unlock()
	return acp.ResumeSessionResponse{}, nil
}

func (a *fakeAgent) Prompt(ctx context.Context, params acp.PromptRequest) (acp.PromptResponse, error) {
	if a.onPrompt == nil {
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	return a.onPrompt(ctx, a, params)
}

func (a *fakeAgent) Cancel(ctx context.Context, params acp.CancelNotification) error {
	a.mu.Lock()
	a.cancelled = true
	a.mu.Unlock()
	return nil
}

func (a *fakeAgent) Authenticate(ctx context.Context, params acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakeAgent) Logout(ctx context.Context, params acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakeAgent) CloseSession(ctx context.Context, params acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakeAgent) DeleteSession(ctx context.Context, params acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakeAgent) ListSessions(ctx context.Context, params acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakeAgent) SetSessionConfigOption(ctx context.Context, params acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	return acp.SetSessionConfigOptionResponse{}, nil
}
func (a *fakeAgent) SetSessionMode(ctx context.Context, params acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	return acp.SetSessionModeResponse{}, nil
}
