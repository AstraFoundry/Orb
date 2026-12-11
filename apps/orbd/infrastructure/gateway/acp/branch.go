package acp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/gateway/worktree"
)

// Each branch turn owns its peer, as in Orca's structured worker sessions.
// A stalled provider or forced cancellation cannot stop a sibling's peer.
func (a *Adapter) submitBranch(ctx context.Context, work gateway.Work) (gateway.Outcome, error) {
	if (work.SessionID == "") == (work.NewSessionID == "") || len(work.Continuation) != 0 {
		return gateway.Outcome{}, gateway.ErrSession
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return gateway.Outcome{}, gateway.ErrClosed
	}
	a.branches.Add(1)
	a.mu.Unlock()
	defer a.branches.Done()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(a.branchCtx, cancel)
	defer func() {
		stop()
		cancel()
	}()

	id := work.SessionID
	if id == "" {
		id = work.NewSessionID
	}
	lease, err := a.lockSession(id)
	if err != nil {
		return gateway.Outcome{}, err
	}
	defer lease.Close()
	binding, exists := a.sessions.Get(a.cfg.ID, work.Owner, id)
	var alloc worktree.Allocation
	if work.SessionID != "" {
		if !exists || binding.BranchID != work.BranchID || binding.Role != gateway.Project ||
			binding.Archived || (work.Cwd != "" && filepath.Clean(work.Cwd) != binding.Cwd) {
			return gateway.Outcome{}, gateway.ErrSession
		}
		if work.Model != "" && work.Model != binding.Model {
			return gateway.Outcome{}, gateway.ErrModel
		}
	} else {
		if exists {
			return gateway.Outcome{}, gateway.ErrSession
		}
		cwd := a.cfg.DefaultCwd
		if work.Cwd != "" {
			cwd, err = filepath.Abs(work.Cwd)
			if err != nil {
				return gateway.Outcome{}, fmt.Errorf("resolve ACP branch directory: %w", err)
			}
		}
		binding = gateway.SessionBinding{AgentID: a.cfg.ID, Owner: work.Owner, Role: gateway.Project,
			BranchID: work.BranchID, Model: work.Model, SessionInfo: gateway.SessionInfo{ID: id, Cwd: cwd}}
		binding, alloc, err = a.allocateProject(ctx, work, binding)
		if err != nil {
			return gateway.Outcome{}, err
		}
	}
	boot, finishBoot := context.WithTimeout(ctx, controlTimeout)
	p, err := a.boot(boot, binding.Cwd, lease)
	finishBoot()
	if err != nil {
		return gateway.Outcome{}, a.cleanupAllocation(ctx, alloc, err)
	}
	defer p.proc.kill()
	binding, err = a.openNative(ctx, p, binding)
	if err != nil {
		p.proc.kill()
		return gateway.Outcome{}, a.cleanupAllocation(ctx, alloc, err)
	}
	out, err := a.runPrompt(ctx, work, p, binding, false)
	out.SessionID = binding.ID
	return out, err
}

// Like Orca's execution lease, acquire before spawn. The watcher holds the
// same open file description until the process group exits, even if orbd dies.
// A per-user directory also covers another profile restoring a copied binding.
func (a *Adapter) lockSession(id string) (*os.File, error) {
	dir := a.cfg.SessionLockDir
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("locate ACP session locks: %w", err)
		}
		dir = filepath.Join(cache, "Orb", "acp-session-locks")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create ACP session lock directory: %w", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.lock", sha256.Sum256([]byte(id))))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open ACP session lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, gateway.ErrBusy
		}
		return nil, fmt.Errorf("claim ACP session: %w", err)
	}
	return file, nil
}
