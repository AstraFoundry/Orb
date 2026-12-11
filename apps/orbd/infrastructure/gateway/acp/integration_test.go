package acp

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/gateway"
)

// TestLiveCursor prompts a local Cursor ACP agent. It is the same check as
// the desktop connector's live matrix, against the gateway port.
func TestLiveCursor(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to prompt the local Cursor agent")
	}
	var command Command
	for _, candidate := range Commands() {
		if candidate.ID == "cursor" {
			command = candidate
		}
	}
	adapter, err := New(Config{Command: command, DefaultCwd: t.TempDir(), SessionLockDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	got := adapter.Health(ctx)
	if got.Availability != gateway.Ready {
		t.Fatalf("cursor health = %+v", got)
	}
	var model string
	for i, candidate := range got.Capabilities.Models {
		if i > 0 && !strings.HasPrefix(candidate, "default") {
			model = candidate
			break
		}
	}
	out, err := adapter.Submit(ctx, gateway.Work{Owner: "orb-it", BranchID: "cursor-check",
		NewSessionID: "cursor-session", Model: model, Instruction: "Reply with exactly: pong", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if out.SessionID != "cursor-session" || out.StopReason != "end_turn" || !strings.Contains(strings.ToLower(out.Text), "pong") {
		t.Fatalf("stop=%s text=%q", out.StopReason, out.Text)
	}
	if binding, ok := adapter.sessions.Get("cursor", "orb-it", out.SessionID); !ok || binding.Model != model {
		t.Fatalf("cursor did not persist its requested model: %+v", binding)
	}
	t.Logf("confirmed Cursor model %q", model)
	if got.Capabilities.LoadSession || got.Capabilities.ResumeSession {
		continued, err := adapter.Submit(ctx, gateway.Work{Owner: "orb-it", BranchID: "cursor-check",
			SessionID: out.SessionID, Instruction: "Reply with exactly: resumed"})
		if err != nil {
			t.Fatal(err)
		}
		if continued.SessionID != out.SessionID || continued.StopReason != "end_turn" ||
			!strings.Contains(strings.ToLower(continued.Text), "resumed") {
			t.Fatalf("cursor continuation: %+v", continued)
		}
	}
}

// TestLiveCodex checks the installed codex-acp answers initialize and
// session/new. It does not send a prompt.
func TestLiveCodex(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to probe the local Codex agent")
	}
	var command Command
	for _, candidate := range Commands() {
		if candidate.ID == "codex" {
			command = candidate
		}
	}
	adapter, err := New(Config{Command: command, DefaultCwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	got := adapter.Health(ctx)
	if got.Availability != gateway.Ready {
		t.Fatalf("codex health = %+v", got)
	}
}
