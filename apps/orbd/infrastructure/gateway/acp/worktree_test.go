package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/gateway"
)

func projectRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", root,
			"-c", "user.name=Orb Test", "-c", "user.email=orb@example.test", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSuffix(string(out), "\n")
	}
	run("init", "--quiet", "--template=")
	commit := run("commit-tree", run("write-tree"), "-m", "Initial tree")
	run("update-ref", "HEAD", commit)
	return run("rev-parse", "--show-toplevel")
}

func TestDirectProjectWorktree(t *testing.T) {
	rec := &transcript{}
	a := newTestAdapter(t, &scripted{rec: rec})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := a.Submit(ctx, gateway.Work{Owner: "owner", Instruction: "Open coordinator"}); err != nil {
		t.Fatal(err)
	}
	root := projectRepo(t)
	stop := a.Subscribe(func(event gateway.Event) {
		if event.Kind == gateway.EvSession && event.TaskID == "project" {
			if err := a.ArchiveSession(ctx, "owner", event.SessionID); !errors.Is(err, gateway.ErrBusy) {
				t.Errorf("archive while project is active: %v", err)
			}
		}
	})
	defer stop()
	for _, readOnly := range []bool{false, true} {
		out, err := a.Submit(ctx, gateway.Work{TaskID: "project", Owner: "owner", Cwd: root, ReadOnly: readOnly, Instruction: "Run project"})
		if err != nil {
			t.Fatal(err)
		}
		b := assertProjectDirectory(t, a, rec, out.SessionID, root, readOnly)
		if err := a.ArchiveSession(ctx, "other", b.ID); !errors.Is(err, gateway.ErrSession) {
			t.Fatalf("archive by other owner: %v", err)
		}
		for range 2 {
			if err := a.ArchiveSession(ctx, b.Owner, b.ID); err != nil {
				t.Fatal(err)
			}
		}
		_, statErr := os.Stat(b.Cwd)
		if readOnly && statErr != nil || !readOnly && !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("working directory after archive (read-only=%v): %v", readOnly, statErr)
		}
		if _, err := a.Submit(ctx, gateway.Work{Owner: b.Owner, SessionID: b.ID, Instruction: "Continue"}); !errors.Is(err, gateway.ErrSession) {
			t.Fatalf("archived project accepted a follow-up: %v", err)
		}
	}
}

type failingProjectStore struct{ err error }

func (s failingProjectStore) LoadSessions(context.Context) ([]gateway.SessionBinding, error) {
	return nil, nil
}

func (s failingProjectStore) SaveSession(context.Context, gateway.SessionBinding) error {
	return s.err
}

func TestProjectWorktreeIsRemovedWhenBindingFails(t *testing.T) {
	root := projectRepo(t)
	a := newTestAdapter(t, &scripted{rec: &transcript{}})
	storeErr := errors.New("session store unavailable")
	registry, err := gateway.NewSessionRegistry(t.Context(), failingProjectStore{err: storeErr})
	if err != nil {
		t.Fatal(err)
	}
	a.sessions = registry
	_, err = a.newProject(t.Context(), gateway.Work{Owner: "owner", Instruction: "Start project"}, root, "Project")
	if !errors.Is(err, storeErr) {
		t.Fatalf("project creation error = %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".orb", "worktrees"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("worktree entries after binding failure = %v, %v", entries, err)
	}
}

func TestDelegatedProjectWorktreesAndSessionSend(t *testing.T) {
	root := projectRepo(t)
	rec := &transcript{}
	firstProject := make(chan string, 1)
	tools := func(ctx context.Context, url, text string) error {
		if strings.Contains(text, "Follow up") {
			select {
			case id := <-firstProject:
				_, err := callSessionTool(ctx, url, "session_send", map[string]string{"session_id": id, "prompt": "project-body follow-up"})
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		count := 2
		if strings.Contains(text, "Review only") {
			count = 1
		}
		for i := range count {
			id, err := callSessionTool(ctx, url, "session_start", map[string]string{"prompt": "project-body", "title": "Same title"})
			if err != nil {
				return err
			}
			if count == 2 && i == 0 {
				firstProject <- id
			}
		}
		return nil
	}
	a := newTestAdapter(t, &scripted{rec: rec, delegate: true, projectTools: tools})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	submit := func(work gateway.Work) (gateway.Outcome, continuation) {
		t.Helper()
		work.Owner, work.Cwd = "owner", root
		out, err := a.Submit(ctx, work)
		var data continuation
		if err != nil || json.Unmarshal(out.Continuation, &data) != nil || out.Text != "summary" {
			t.Fatalf("ACP outcome = %+v, continuation = %+v, err = %v", out, data, err)
		}
		return out, data
	}
	out, projects := submit(gateway.Work{Instruction: "Start two projects"})
	if len(projects.Projects) != 2 {
		t.Fatalf("delegated sessions = %v", projects.Projects)
	}
	first := assertProjectDirectory(t, a, rec, projects.Projects[0], root, false)
	second := assertProjectDirectory(t, a, rec, projects.Projects[1], root, false)
	if first.Cwd == second.Cwd || first.WorktreeBranch == second.WorktreeBranch {
		t.Fatalf("project worktrees overlap: %+v, %+v", first, second)
	}
	_, followed := submit(gateway.Work{Instruction: "Follow up", Continuation: out.Continuation, ReadOnly: true})
	after := assertProjectDirectory(t, a, rec, first.ID, root, false)
	if len(followed.Projects) != 2 || after.SessionInfo.RemoteID != first.RemoteID || after.Cwd != first.Cwd || after.WorktreeBranch != first.WorktreeBranch {
		t.Fatalf("follow-up rebound the existing worktree: %+v, %+v", followed, after)
	}
	rec.mu.Lock()
	opened := rec.sessions
	rec.mu.Unlock()
	if opened != 3 {
		t.Fatalf("follow-up opened an extra native session: %d", opened)
	}
	_, review := submit(gateway.Work{Instruction: "Review only", ReadOnly: true})
	if len(review.Projects) != 1 {
		t.Fatalf("review sessions = %v", review.Projects)
	}
	assertProjectDirectory(t, a, rec, review.Projects[0], root, true)
}

func assertProjectDirectory(t *testing.T, a *Adapter, rec *transcript, id, root string, readOnly bool) gateway.SessionBinding {
	t.Helper()
	b, ok := a.sessions.Get("codex", "owner", id)
	if !ok || b.Role != gateway.Project {
		t.Fatalf("project binding = %+v, found = %v", b, ok)
	}
	rec.mu.Lock()
	cwd := rec.cwds[b.RemoteID]
	rec.mu.Unlock()
	if cwd != b.Cwd {
		t.Fatalf("agent opened %q, binding recorded %q", cwd, b.Cwd)
	}
	if readOnly {
		if cwd != root || b.WorktreePath != "" || b.WorktreeBranch != "" {
			t.Fatalf("read-only project binding = %+v", b)
		}
	} else if b.WorktreePath != cwd || filepath.Dir(cwd) != filepath.Join(root, ".orb", "worktrees") || !strings.HasPrefix(b.WorktreeBranch, "orb/") {
		t.Fatalf("isolated project binding = %+v", b)
	}
	return b
}

func callSessionTool(ctx context.Context, url, tool string, args map[string]string) (string, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var reply struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return "", err
	}
	if len(reply.Result.Content) != 1 {
		return "", fmt.Errorf("%s returned no tool result", tool)
	}
	content := reply.Result.Content[0].Text
	if reply.Result.IsError {
		return "", fmt.Errorf("%s failed: %s", tool, content)
	}
	var result struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return "", err
	}
	return result.SessionID, nil
}
