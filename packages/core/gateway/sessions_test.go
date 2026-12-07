package gateway

import (
	"context"
	"errors"
	"testing"
	"time"
)

type memSessions struct {
	items []SessionBinding
	err   error
}

func (s *memSessions) LoadSessions(context.Context) ([]SessionBinding, error) {
	return append([]SessionBinding(nil), s.items...), s.err
}

func (s *memSessions) SaveSession(_ context.Context, binding SessionBinding) error {
	if s.err != nil {
		return s.err
	}
	for i, previous := range s.items {
		if previous.ID == binding.ID {
			s.items[i] = binding
			return nil
		}
	}
	s.items = append(s.items, binding)
	return nil
}

func binding(id, agent, owner, remote string, role SessionRole) SessionBinding {
	return SessionBinding{
		SessionInfo: SessionInfo{ID: id, RemoteID: remote, Cwd: "/work", UpdatedAt: time.Unix(10, 0)},
		AgentID:     agent, Owner: owner, Role: role,
	}
}

func TestSessionRegistryRejectsReassignment(t *testing.T) {
	store := &memSessions{}
	registry, err := NewSessionRegistry(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	original := binding("orb-1", "codex", "owner", "remote-1", Coordinator)
	if err := registry.Save(context.Background(), original); err != nil {
		t.Fatal(err)
	}
	moved := original
	moved.Owner = "other"
	if err := registry.Save(context.Background(), moved); !errors.Is(err, ErrSession) {
		t.Fatalf("reassign owner = %v", err)
	}
	duplicateRemote := binding("orb-2", "codex", "owner", "remote-1", Project)
	if err := registry.Save(context.Background(), duplicateRemote); !errors.Is(err, ErrSession) {
		t.Fatalf("duplicate remote = %v", err)
	}
	secondCoordinator := binding("orb-3", "codex", "owner", "remote-2", Coordinator)
	if err := registry.Save(context.Background(), secondCoordinator); !errors.Is(err, ErrSession) {
		t.Fatalf("second coordinator = %v", err)
	}
	if _, ok := registry.Get("codex", "other", "orb-1"); ok {
		t.Fatal("binding was visible to another owner")
	}
	got, ok := registry.Coordinator("codex", "owner")
	if !ok || got.RemoteID != "remote-1" || len(store.items) != 1 {
		t.Fatalf("coordinator = %+v stored %d", got, len(store.items))
	}
}

func TestSessionRegistryUpdatesAndRestores(t *testing.T) {
	store := &memSessions{}
	registry, err := NewSessionRegistry(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	first := binding("b", "codex", "owner", "remote-b", Project)
	second := binding("a", "codex", "owner", "remote-a", Project)
	second.UpdatedAt = first.UpdatedAt.Add(time.Minute)
	if err := registry.Save(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if err := registry.Save(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	renamed := second
	renamed.Title = "Notes"
	renamed.PromptTurns = 4
	if err := registry.Save(context.Background(), renamed); err != nil {
		t.Fatal(err)
	}
	listed := registry.Sessions("codex")
	if len(listed) != 2 || listed[0].ID != "a" || listed[0].Title != "Notes" || listed[0].PromptTurns != 4 {
		t.Fatalf("sessions = %+v", listed)
	}

	store.err = errors.New("full")
	if err := registry.Save(context.Background(), renamed); err == nil {
		t.Fatal("store failure was ignored")
	}
	restored, err := NewSessionRegistry(context.Background(), &memSessions{items: store.items})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := restored.Get("codex", "owner", "a")
	if !ok || got.PromptTurns != 4 {
		t.Fatalf("restored = %+v %v", got, ok)
	}
	broken := first
	broken.RemoteID = ""
	if _, err := NewSessionRegistry(context.Background(), &memSessions{items: []SessionBinding{broken}}); err == nil {
		t.Fatal("invalid binding was restored")
	}
}

func TestSessionRegistryValidatesProjectWorktrees(t *testing.T) {
	ctx := t.Context()
	r, err := NewSessionRegistry(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	project := binding("project", "codex", "owner", "remote", Project)
	project.Cwd = "/work/.orb/worktrees/project-abc"
	project.WorktreePath = project.Cwd
	if err := r.Save(ctx, project); !errors.Is(err, ErrSession) {
		t.Fatalf("partial worktree metadata: %v", err)
	}
	project.WorktreeBranch = "orb/project-abc"
	if err := r.Save(ctx, project); err != nil {
		t.Fatal(err)
	}
	moved := project
	moved.Cwd, moved.WorktreePath, moved.WorktreeBranch = "/work/.orb/worktrees/new-abc", "/work/.orb/worktrees/new-abc", "orb/new-abc"
	if err := r.Save(ctx, moved); !errors.Is(err, ErrSession) {
		t.Fatalf("worktree reassignment: %v", err)
	}
	archived := project
	archived.Archived = true
	if err := r.Save(ctx, archived); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(ctx, project); !errors.Is(err, ErrSession) {
		t.Fatalf("stale save reopened an archived session: %v", err)
	}
}
