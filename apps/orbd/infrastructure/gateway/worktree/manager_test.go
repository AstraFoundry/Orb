package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir,
		"-c", "user.name=Orb Test", "-c", "user.email=orb@example.test", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func testRepo(t *testing.T, withHead bool) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "--quiet", "--template=")
	if withHead {
		tree := runGit(t, root, "write-tree")
		commit := runGit(t, root, "commit-tree", tree, "-m", "Initial tree")
		runGit(t, root, "update-ref", "HEAD", commit)
	}
	return root
}

func TestEnsureConcurrentWorktreesAndRemove(t *testing.T) {
	ctx := t.Context()
	root := testRepo(t, true)
	common := runGit(t, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err := os.MkdirAll(filepath.Join(common, "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	exclude := filepath.Join(common, "info", "exclude")
	if err := os.WriteFile(exclude, []byte("# keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitignore := filepath.Join(root, ".gitignore")
	if err := os.WriteFile(gitignore, []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", ".gitignore")
	commit := runGit(t, root, "commit-tree", runGit(t, root, "write-tree"), "-p", "HEAD", "-m", "Add tracked ignore file")
	runGit(t, root, "update-ref", "HEAD", commit)
	var group sync.WaitGroup
	var allocs [2]Allocation
	for i, id := range []string{"AAAA-1111", "BBBB-2222"} {
		group.Go(func() {
			alloc, err := (&Manager{}).Ensure(ctx, root, "../ Check Tests!", id)
			if err != nil {
				t.Errorf("allocate worktree: %v", err)
			}
			allocs[i] = alloc
		})
	}
	group.Wait()
	if t.Failed() {
		return
	}
	if allocs[0].Path == allocs[1].Path || allocs[0].Branch == allocs[1].Branch {
		t.Fatalf("allocations overlap: %+v", allocs)
	}
	for _, alloc := range allocs {
		if !alloc.Isolated || filepath.Dir(alloc.Path) != filepath.Join(alloc.RepoRoot, worktreeDir) ||
			!strings.HasPrefix(alloc.Branch, "orb/check-tests-") {
			t.Fatalf("invalid allocation: %+v", alloc)
		}
		if branch := runGit(t, alloc.Path, "branch", "--show-current"); branch != alloc.Branch {
			t.Fatalf("checkout branch = %q, want %q", branch, alloc.Branch)
		}
	}
	assertFile(t, exclude, "# keep\n.orb/worktrees/\n")
	assertFile(t, gitignore, "*.log\n")
	if ignored := runGit(t, root, "check-ignore", ".orb/worktrees"); ignored == "" {
		t.Fatal("the worktree directory is not ignored")
	}
	first, second := allocs[0], allocs[1]
	if err := os.WriteFile(filepath.Join(first.Path, "untracked"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// Keep the second branch's independent commit even after the checkout is gone.
	commit = runGit(t, second.Path, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "Work in progress")
	runGit(t, second.Path, "update-ref", "HEAD", commit)
	manager := &Manager{}
	for _, alloc := range allocs {
		for range 2 {
			if err := manager.Remove(ctx, alloc); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(alloc.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("worktree still exists: %v", err)
		}
	}
	if branches := runGit(t, root, "branch", "--list", "orb/*"); strings.TrimSpace(branches) != second.Branch {
		t.Fatalf("remaining branches: %q", branches)
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v; want %q", path, data, err, want)
	}
}

func TestEnsureConcurrentFallback(t *testing.T) {
	manager := &Manager{}
	for _, cwd := range []string{t.TempDir(), testRepo(t, false)} {
		var group sync.WaitGroup
		for range 4 {
			group.Go(func() {
				alloc, err := manager.Ensure(t.Context(), cwd, "project", "sample")
				if err != nil || alloc != (Allocation{Path: cwd}) {
					t.Errorf("fallback = %+v, %v", alloc, err)
				}
			})
		}
		group.Wait()
		if _, err := os.Stat(filepath.Join(cwd, ".orb")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("fallback created a worktree parent: %v", err)
		}
	}
}

func TestEnsureReportsInvalidDirectory(t *testing.T) {
	_, err := (&Manager{}).Ensure(t.Context(), filepath.Join(t.TempDir(), "missing"), "project", "sample")
	if err == nil {
		t.Fatalf("missing directory error = %v", err)
	}
}

func TestRemoveMissingLinkedWorktree(t *testing.T) {
	root := testRepo(t, true)
	manager := &Manager{}
	alloc, err := manager.Ensure(t.Context(), root, "test", "sample")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(alloc.Path, filepath.Join(t.TempDir(), "missing-checkout")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Remove(t.Context(), alloc); err != nil {
		t.Fatal(err)
	}
	if list := runGit(t, root, "worktree", "list", "--porcelain"); strings.Contains(list, alloc.Path) {
		t.Fatalf("worktree is still registered: %s", list)
	}
}
