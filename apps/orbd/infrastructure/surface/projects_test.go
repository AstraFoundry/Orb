package surface

import (
	"os"
	"path/filepath"
	"testing"

	"orb.local/core/goal"
)

func TestWorkFolderResolvesALinkedWorktree(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	main := filepath.Join(root, "orb")
	if err := os.MkdirAll(filepath.Join(main, ".git", "worktrees", "feat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, ".git", "worktrees", "feat", "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, "wt", "feat")
	if err := os.MkdirAll(filepath.Join(wt, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitdir := "gitdir: " + filepath.Join(main, ".git", "worktrees", "feat") + "\n"
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte(gitdir), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := WorkFolder(filepath.Join(wt, "apps")); got != main {
		t.Fatalf("worktree folder = %q, want %q", got, main)
	}
	if got := WorkFolder(filepath.Join(main, "x")); got != main {
		t.Fatalf("repo folder = %q, want %q", got, main)
	}
	plain := filepath.Join(root, "notes")
	if got := WorkFolder(plain); got != plain {
		t.Fatalf("plain folder = %q", got)
	}
}

func TestFilingPersistsAndFollowsTheSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "code", "trip")
	if err := os.MkdirAll(filepath.Join(repo, "art"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	repo, _ = filepath.EvalSymlinks(repo)
	icon := filepath.Join(repo, "art", "mark.svg")
	if err := os.WriteFile(icon, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(t.TempDir(), StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	book := NewGoalBook(store, nil)
	ctx := t.Context()
	a, err := book.Open(ctx, "owner", "Compare flights", "Pick one.", "flights")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SeeGoalFolder(a.ID, filepath.Join(repo, "art")); err != nil {
		t.Fatal(err)
	}
	v, _ := book.Vocabulary(ctx, "owner")
	if v.Unfiled[a.ID] != repo {
		t.Fatalf("unfiled = %v", v.Unfiled)
	}
	if _, err := book.FileGoal(ctx, "owner", a.ID, goal.FileRequest{Project: "Tokyo trip", Icon: "/etc/hosts"}); err == nil {
		t.Fatal("an icon outside home was accepted")
	}
	filed, err := book.FileGoal(ctx, "owner", a.ID, goal.FileRequest{Project: "Tokyo trip", Source: repo, Icon: icon, Tags: []string{"Travel"}})
	if err != nil {
		t.Fatal(err)
	}
	if filed.Project != "Tokyo trip" || len(filed.Tags) != 1 {
		t.Fatalf("filed = %+v", filed)
	}
	b, _ := book.Open(ctx, "owner", "Book hotel", "Pick one.", "hotel")
	if err := store.SeeGoalFolder(b.ID, repo); err != nil {
		t.Fatal(err)
	}
	got, _ := book.Get(ctx, "owner", b.ID)
	if got.Project != "Tokyo trip" {
		t.Fatalf("second goal = %+v", got)
	}
	view, err := store.ProjectsView()
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Projects) != 1 || view.Projects[0].Icon == "" || view.Goals[b.ID].Project != view.Projects[0].ID {
		t.Fatalf("view = %+v", view)
	}
}
