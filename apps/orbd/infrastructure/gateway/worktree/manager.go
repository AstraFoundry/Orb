// Package worktree manages isolated Git checkouts for Orb project sessions.
package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	worktreeDir  = ".orb/worktrees"
	branchPrefix = "orb/"
)

type Allocation struct {
	Path, Branch, RepoRoot string
	Isolated               bool
}

// Manager's zero value is ready to use. Locks are shared across adapters that
// may work in different checkouts of the same repository.
type Manager struct{}

var repoLocks sync.Map // canonical Git common directory → *sync.Mutex

func (m *Manager) Ensure(ctx context.Context, cwd, slug, id string) (Allocation, error) {
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return Allocation{}, fmt.Errorf("resolve project directory: %w", err)
	}
	shared := Allocation{Path: cwd}
	root, err := git(ctx, cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository") {
			return shared, nil
		}
		return Allocation{}, err
	}
	common, unlock, err := lockRepo(ctx, root)
	if err != nil {
		return Allocation{}, err
	}
	defer unlock()
	head, err := repositoryHead(ctx, root)
	if err != nil {
		return Allocation{}, err
	}
	if head == "" {
		return shared, nil
	}
	name := gitName(slug, 48)
	if name == "" {
		name = "project"
	}
	shortID := gitName(id, 12)
	if shortID == "" {
		return Allocation{}, errors.New("a worktree requires a session ID")
	}
	name += "-" + shortID
	dir := filepath.Join(root, worktreeDir)
	alloc := Allocation{Path: filepath.Join(dir, name), Branch: branchPrefix + name, RepoRoot: root, Isolated: true}
	if err := prepareDirectory(dir); err != nil {
		return Allocation{}, err
	}
	if err := ensureExclude(common); err != nil {
		return Allocation{}, err
	}
	if err := add(ctx, alloc, head); err != nil {
		return Allocation{}, err
	}
	return alloc, nil
}

// Remove deletes the allocated checkout and drops its branch when merged into
// the repository checkout. Branches with independent commits remain accessible.
// RepoRoot may be omitted when the allocation was restored from a session.
func (m *Manager) Remove(ctx context.Context, alloc Allocation) error {
	if !alloc.Isolated {
		return nil
	}
	parent := filepath.Dir(alloc.Path)
	root := filepath.Dir(filepath.Dir(parent))
	if !filepath.IsAbs(alloc.Path) || filepath.Clean(alloc.Path) != alloc.Path ||
		parent != filepath.Join(root, worktreeDir) || alloc.Branch != branchPrefix+filepath.Base(alloc.Path) ||
		(alloc.RepoRoot != "" && alloc.RepoRoot != root) {
		return errors.New("invalid Orb worktree allocation")
	}
	alloc.RepoRoot = root
	_, unlock, err := lockRepo(ctx, root)
	if err != nil {
		return err
	}
	defer unlock()
	return remove(ctx, alloc)
}

func add(ctx context.Context, alloc Allocation, head string) error {
	if _, err := os.Lstat(alloc.Path); err == nil {
		return fmt.Errorf("worktree path already exists: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect worktree path: %w", err)
	}
	registered, err := registeredPath(ctx, alloc)
	if err != nil {
		return err
	}
	if registered {
		return fmt.Errorf("worktree path is already registered: %w", os.ErrExist)
	}
	exists, err := refExists(ctx, alloc.RepoRoot, "refs/heads/"+alloc.Branch)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("worktree branch already exists: %w", os.ErrExist)
	}
	_, err = git(ctx, alloc.RepoRoot, "worktree", "add", "-b", alloc.Branch, "--", alloc.Path, head)
	if err == nil {
		return nil
	}
	// A checkout hook or cancellation can fail after Git registers the tree.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return errors.Join(err, remove(cleanup, alloc))
}

func remove(ctx context.Context, alloc Allocation) error {
	registered, err := registeredPath(ctx, alloc)
	if err != nil {
		return err
	}
	if registered {
		if _, err := git(ctx, alloc.RepoRoot, "worktree", "remove", "--force", "--", alloc.Path); err != nil {
			return err
		}
	}
	ref := "refs/heads/" + alloc.Branch
	exists, err := refExists(ctx, alloc.RepoRoot, ref)
	if err != nil || !exists {
		return err
	}
	_, err = git(ctx, alloc.RepoRoot, "merge-base", "--is-ancestor", ref, "HEAD")
	if exitCode(err, 1) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = git(ctx, alloc.RepoRoot, "branch", "-d", "--", alloc.Branch)
	return err
}

func registeredPath(ctx context.Context, alloc Allocation) (bool, error) {
	list, err := git(ctx, alloc.RepoRoot, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return false, err
	}
	for field := range strings.SplitSeq(list, "\x00") {
		if field == "worktree "+alloc.Path {
			return true, nil
		}
	}
	return false, nil
}

func lockRepo(ctx context.Context, root string) (common string, unlock func(), err error) {
	common, err = git(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", nil, err
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return "", nil, fmt.Errorf("resolve Git common directory: %w", err)
	}
	entry, _ := repoLocks.LoadOrStore(common, &sync.Mutex{})
	mu := entry.(*sync.Mutex)
	mu.Lock()
	if err := ctx.Err(); err != nil {
		mu.Unlock()
		return "", nil, fmt.Errorf("wait for Git repository: %w", err)
	}
	return common, mu.Unlock, nil
}

func repositoryHead(ctx context.Context, root string) (string, error) {
	head, err := git(ctx, root, "rev-parse", "--verify", "HEAD")
	if err == nil {
		return head, nil
	}
	// Only a missing branch ref behind a symbolic HEAD is an unborn checkout.
	ref, refErr := git(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if refErr == nil {
		exists, refErr := refExists(ctx, root, ref)
		if refErr == nil && !exists {
			return "", nil
		}
	}
	return "", err
}

func refExists(ctx context.Context, root, ref string) (bool, error) {
	_, err := git(ctx, root, "show-ref", "--verify", "--quiet", ref)
	if exitCode(err, 1) {
		return false, nil
	}
	return err == nil, err
}

func prepareDirectory(dir string) error {
	for _, path := range []string{filepath.Dir(dir), dir} {
		if err := os.Mkdir(path, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("create worktree parent: %w", err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("inspect worktree parent: %w", err)
		}
		if !info.IsDir() {
			return errors.New("the Orb worktree directory must be inside the repository")
		}
	}
	return nil
}

func ensureExclude(common string) error {
	const rule = worktreeDir + "/"
	repo, err := os.OpenRoot(common)
	if err != nil {
		return fmt.Errorf("open Git common directory: %w", err)
	}
	defer repo.Close()
	path := filepath.Join("info", "exclude")
	info, err := repo.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read Git excludes: %w", err)
	}
	for line := range strings.SplitSeq(string(info), "\n") {
		if strings.TrimSuffix(line, "\r") == rule {
			return nil
		}
	}
	if err := repo.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create Git info directory: %w", err)
	}
	file, err := repo.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("open Git excludes: %w", err)
	}
	line := rule + "\n"
	if len(info) != 0 && info[len(info)-1] != '\n' {
		line = "\n" + line
	}
	_, err = file.WriteString(line)
	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("append Git exclude: %w", err)
	}
	return nil
}

func gitName(input string, limit int) string {
	var name strings.Builder
	for _, part := range strings.FieldsFunc(strings.ToLower(input), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if name.Len() != 0 {
			name.WriteByte('-')
		}
		name.WriteString(part)
		if name.Len() >= limit {
			break
		}
	}
	return strings.TrimRight(name.String()[:min(name.Len(), limit)], "-")
}

func exitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

func git(ctx context.Context, cwd string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", cwd}, args...)...)
	// Inherited checkout overrides can point Git away from the requested cwd.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES":
		default:
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("git %s: %w", args[0], ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s: %w", args[0], strings.TrimSpace(string(exit.Stderr)), err)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSuffix(string(output), "\n"), nil
}
