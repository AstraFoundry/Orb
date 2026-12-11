package acp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/store"
)

func TestBranchSessionsRunIndependentlyAndResumeAfterRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root := projectRepo(t)
	disk, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	rec := &transcript{}
	release := make(chan struct{})
	started := make(chan string, 2)
	agent := &scripted{rec: rec, load: true, onPrompt: func(_ context.Context, req sdk.PromptRequest) error {
		if req.SessionId == "sess-1" && len(req.Prompt) != 0 && req.Prompt[0].Text.Text == "First" {
			started <- string(req.SessionId)
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}}
	first := newTestAdapter(t, agent)
	first.sessions, err = gateway.NewSessionRegistry(ctx, disk)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := first.Submit(ctx, gateway.Work{Owner: "owner", BranchID: "one", NewSessionID: "first", Cwd: root, Instruction: "First"})
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first project never entered its prompt")
	}
	original := assertProjectDirectory(t, first, rec, "first", root, false)
	second := newTestAdapter(t, agent)
	second.cfg.SessionLockDir = first.cfg.SessionLockDir
	second.sessions, err = gateway.NewSessionRegistry(ctx, disk)
	if err != nil {
		t.Fatal(err)
	}
	resume := gateway.Work{Owner: "owner", BranchID: "one", SessionID: "first", Instruction: "Continue"}
	if _, err := second.Submit(ctx, resume); !errors.Is(err, gateway.ErrBusy) {
		t.Fatalf("another runtime resumed a live session: %v", err)
	}
	if err := second.ArchiveSession(ctx, "owner", "first"); !errors.Is(err, gateway.ErrBusy) {
		t.Fatalf("another runtime archived a live session: %v", err)
	}
	check, err := first.Submit(ctx, gateway.Work{Owner: "owner", BranchID: "two", NewSessionID: "second", Cwd: root, Instruction: "Second"})
	if err != nil || check.SessionID != "second" {
		t.Fatalf("independent same-agent project failed to finish while the first was blocked: %+v, %v", check, err)
	}
	other := assertProjectDirectory(t, first, rec, "second", root, false)
	if original.RemoteID == other.RemoteID || original.Cwd == other.Cwd {
		t.Fatalf("branch projects share execution state: %+v and %+v", original, other)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	foreign := resume
	foreign.BranchID = "two"
	if _, err := second.Submit(ctx, foreign); !errors.Is(err, gateway.ErrSession) {
		t.Fatalf("cross-branch resume: %v", err)
	}
	foreign.BranchID = ""
	if _, err := second.Submit(ctx, foreign); !errors.Is(err, gateway.ErrSession) {
		t.Fatalf("unscoped resume of branch session: %v", err)
	}
	continued, err := second.Submit(ctx, resume)
	if err != nil || continued.SessionID != original.ID {
		t.Fatalf("restart resume: %+v, %v", continued, err)
	}
	rec.mu.Lock()
	if rec.sessions != 2 || len(rec.loaded) != 1 ||
		string(rec.loaded[0].SessionId) != original.RemoteID || rec.loaded[0].Cwd != original.Cwd {
		t.Errorf("restart did not load exactly the original native session and worktree: %+v", rec.loaded)
	}
	rec.mu.Unlock()
	if err := second.ArchiveSession(ctx, "owner", original.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Submit(ctx, resume); !errors.Is(err, gateway.ErrSession) {
		t.Fatalf("archived branch resumed: %v", err)
	}
}

func TestBranchSessionLeaseSurvivesAbruptOwnerExit(t *testing.T) {
	const helperEnv = "ORB_TEST_BRANCH_LOCK_DIR"
	if dir := os.Getenv(helperEnv); dir != "" {
		a := &Adapter{cfg: Config{SessionLockDir: dir}}
		lease, err := a.lockSession("branch")
		if err != nil {
			t.Fatal(err)
		}
		// Close the child's lock descriptor to exercise the watcher's lease.
		proc, err := startChild(t.Context(), []string{"/usr/bin/perl", "-e",
			`open my $lease, '<&=4' or die $!; close $lease; $SIG{TERM} = sub { select undef, undef, undef, 0.35; exit 0 }; $|=1; print "$$\n"; sleep 20;`,
		}, dir, os.Environ(), lease)
		if err != nil {
			t.Fatal(err)
		}
		defer proc.kill()
		defer lease.Close()
		line, err := bufio.NewReader(proc.stdout()).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		fmt.Print(line)
		time.Sleep(20 * time.Second)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	a := &Adapter{cfg: Config{SessionLockDir: dir}}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBranchSessionLeaseSurvivesAbruptOwnerExit$")
	cmd.Env = append(os.Environ(), helperEnv+"="+dir)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	scan := bufio.NewScanner(stdout)
	if !scan.Scan() {
		t.Fatalf("helper did not start its child: %v", scan.Err())
	}
	pid, err := strconv.Atoi(scan.Text())
	if err != nil || pid <= 1 {
		t.Fatalf("invalid provider PID from helper: %q", scan.Text())
	}
	t.Cleanup(func() {
		if syscall.Kill(pid, 0) == nil {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if lease, err := a.lockSession("branch"); !errors.Is(err, gateway.ErrBusy) {
		if lease != nil {
			lease.Close()
		}
		t.Fatalf("replacement could claim session while original child was exiting: %v", err)
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		lease, err := a.lockSession("branch")
		if err == nil {
			defer lease.Close()
			if !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH) {
				t.Fatal("replacement acquired the lease before the original process group exited")
			}
			break
		}
		if !errors.Is(err, gateway.ErrBusy) {
			t.Fatal(err)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("watcher did not release %s after the provider exited", filepath.Base(dir))
		}
	}
}

func TestCancellingOneBranchLeavesItsSiblingRunning(t *testing.T) {
	ctx, timeout := context.WithTimeout(t.Context(), 8*time.Second)
	defer timeout()
	firstCtx, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	started := make(chan sdk.SessionId, 2)
	stopped := make(chan sdk.SessionId, 2)
	firstRelease, secondRelease := make(chan struct{}), make(chan struct{})
	a := newTestAdapter(t, &scripted{rec: &transcript{},
		onCancel: func(id sdk.SessionId) { stopped <- id },
		onPrompt: func(_ context.Context, req sdk.PromptRequest) error {
			started <- req.SessionId
			release := firstRelease
			if req.SessionId == "sess-2" {
				release = secondRelease
			}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	launch := func(ctx context.Context, id string) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := a.Submit(ctx, gateway.Work{Owner: "owner", BranchID: id, NewSessionID: id, Instruction: id})
			done <- err
		}()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatalf("branch %s did not start", id)
		}
		return done
	}
	first, second := launch(firstCtx, "first"), launch(ctx, "second")
	cancelFirst()
	select {
	case id := <-stopped:
		if id != "sess-1" {
			t.Fatalf("cancellation was sent to %s", id)
		}
	case <-ctx.Done():
		t.Fatal("first branch never received cancellation")
	}
	close(firstRelease)
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first branch cancel result: %v", err)
	}
	if a.running("second") == nil {
		t.Fatal("sibling stopped with the first branch")
	}
	close(secondRelease)
	if err := <-second; err != nil {
		t.Fatalf("sibling failed after cancellation: %v", err)
	}
}
