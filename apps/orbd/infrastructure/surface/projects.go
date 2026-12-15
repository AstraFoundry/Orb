package surface

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/goal"
	"orb.local/core/project"
	contract "orb.local/core/surface"
)

// The project registry (ADR 023) lives beside the goals in projects.json:
// which project and tags each goal carries, and the tag vocabulary. The
// superagent decides projects, names and icons; orbd only keeps them, checks
// the paths it is handed, and files a goal whose work runs in a folder some
// project already counts as its own.

const (
	projectsFile    = "projects.json"
	maxIconBytes    = 1 << 20
	maxIconDataURLs = 64
)

var projectsMu sync.Mutex

func (s *Store) projectsPath() string { return filepath.Join(s.dataDir, projectsFile) }

// readProjects loads the registry. The caller holds projectsMu.
func (s *Store) readProjects() (project.Registry, error) {
	r := project.New()
	data, err := os.ReadFile(s.projectsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, fmt.Errorf("read projects: %w", err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return project.New(), fmt.Errorf("decode projects: %w", err)
	}
	r.Normalize()
	return r, nil
}

// writeProjects saves the registry atomically. The caller holds projectsMu.
func (s *Store) writeProjects(r project.Registry) error {
	r.Prune()
	data, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return fmt.Errorf("encode projects: %w", err)
	}
	tmp, err := os.CreateTemp(s.dataDir, ".projects-*.json")
	if err != nil {
		return fmt.Errorf("write projects: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write projects: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write projects: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.projectsPath()); err != nil {
		return fmt.Errorf("write projects: %w", err)
	}
	return nil
}

// editProjects changes the registry under its lock and tells watchers about
// the goals whose filing moved.
func (s *Store) editProjects(fn func(*project.Registry) ([]domain.GoalID, error)) error {
	projectsMu.Lock()
	r, err := s.readProjects()
	if err != nil {
		projectsMu.Unlock()
		return err
	}
	changed, err := fn(&r)
	if err == nil && len(changed) > 0 {
		err = s.writeProjects(r)
	}
	projectsMu.Unlock()
	if err != nil {
		return err
	}
	s.mu.Lock()
	for _, id := range changed {
		s.publish(Update{Target: Target{Kind: contract.Goal, ID: string(id)}, Type: "state"})
	}
	s.mu.Unlock()
	return nil
}

// Projects returns a copy of the registry.
func (s *Store) Projects() (project.Registry, error) {
	projectsMu.Lock()
	defer projectsMu.Unlock()
	return s.readProjects()
}

// SeeGoalFolder records the folder a goal's work runs in, resolved to the
// main working tree of its repository when it is in one.
func (s *Store) SeeGoalFolder(id domain.GoalID, cwd string) error {
	folder := WorkFolder(cwd)
	if folder == "" {
		return nil
	}
	return s.editProjects(func(r *project.Registry) ([]domain.GoalID, error) {
		if r.SeeFolder(id, folder) {
			return []domain.GoalID{id}, nil
		}
		return nil, nil
	})
}

// WorkFolder is the folder a session's working directory belongs to: the
// main working tree of the git repository it is in (a linked worktree
// resolves to its main one), else the directory itself. This is the
// repository's structure, not a guess about what the project is.
func WorkFolder(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" || !filepath.IsAbs(cwd) {
		return ""
	}
	dir := filepath.Clean(cwd)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for d := dir; ; {
		git := filepath.Join(d, ".git")
		info, err := os.Lstat(git)
		if err == nil {
			if info.IsDir() {
				return d
			}
			if main := mainWorktree(git); main != "" {
				return main
			}
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}

// mainWorktree reads a linked worktree's .git file ("gitdir: <repo>/.git/
// worktrees/<name>") and returns the main working tree.
func mainWorktree(gitFile string) string {
	data, err := os.ReadFile(gitFile)
	if err != nil || len(data) > 4096 {
		return ""
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return ""
	}
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(filepath.Dir(gitFile), dir)
	}
	common := filepath.Join(dir, "commondir")
	if data, err := os.ReadFile(common); err == nil {
		c := strings.TrimSpace(string(data))
		if !filepath.IsAbs(c) {
			c = filepath.Join(dir, c)
		}
		dir = filepath.Clean(c)
	} else if i := strings.LastIndex(dir, string(filepath.Separator)+"worktrees"+string(filepath.Separator)); i > 0 {
		dir = dir[:i]
	}
	if filepath.Base(dir) != ".git" {
		return ""
	}
	return filepath.Dir(dir)
}

// checkIcon accepts an image file the superagent found: an existing regular
// image file, small enough to show, in the user's home.
func checkIcon(path string) error {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || !project.IconExt(path) {
		return fmt.Errorf("%w: give the absolute path of an image file you saw", project.ErrInvalid)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%w: %s does not exist", project.ErrInvalid, path)
	}
	if !InHome(real) {
		return fmt.Errorf("%w: the icon must be in the user's folders", project.ErrInvalid)
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a file", project.ErrInvalid, path)
	}
	if info.Size() > maxIconBytes {
		return fmt.Errorf("%w: that image is over 1 MB; pick a smaller one", project.ErrInvalid)
	}
	return nil
}

// checkSource accepts an existing folder in the user's home.
func checkSource(path string) (string, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: give the absolute path of the folder", project.ErrInvalid)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s does not exist", project.ErrInvalid, path)
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() || !InHome(real) {
		return "", fmt.Errorf("%w: the source must be a folder in the user's folders", project.ErrInvalid)
	}
	return WorkFolder(path), nil
}

// InHome reports whether path is inside the user's home folder.
func InHome(path string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	rel, err := filepath.Rel(home, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// FileGoal files a goal (goal.Filer).
func (b *GoalBook) FileGoal(ctx context.Context, owner string, id domain.GoalID, req goal.FileRequest) (domain.Goal, error) {
	if err := ctx.Err(); err != nil {
		return domain.Goal{}, err
	}
	if _, err := b.Get(ctx, owner, id); err != nil {
		return domain.Goal{}, err
	}
	if req.Icon != "" {
		if err := checkIcon(req.Icon); err != nil {
			return domain.Goal{}, err
		}
		req.Icon = filepath.Clean(req.Icon)
	}
	if req.Source != "" {
		folder, err := checkSource(req.Source)
		if err != nil {
			return domain.Goal{}, err
		}
		req.Source = folder
	}
	err := b.Store.editProjects(func(r *project.Registry) ([]domain.GoalID, error) {
		if err := goal.FileInto(r, id, req, b.now()); err != nil {
			return nil, err
		}
		// Goals already seen in the new source join the project too.
		var moved []domain.GoalID
		if req.Source != "" {
			for other, folder := range r.Unfiled() {
				if folder == req.Source && r.SeeFolder(other, folder) {
					moved = append(moved, other)
				}
			}
		}
		return append(moved, id), nil
	})
	if err != nil {
		return domain.Goal{}, err
	}
	return b.Get(ctx, owner, id)
}

// MergeTag folds one tag into another (goal.Filer).
func (b *GoalBook) MergeTag(ctx context.Context, _ string, from, into string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return b.Store.editProjects(func(r *project.Registry) ([]domain.GoalID, error) {
		if err := r.MergeTag(from, into); err != nil {
			return nil, err
		}
		var changed []domain.GoalID
		for id := range r.Goals {
			changed = append(changed, id)
		}
		slices.Sort(changed)
		return changed, nil
	})
}

// Vocabulary lists project names, tags in use and unfiled goals
// (goal.Filer).
func (b *GoalBook) Vocabulary(ctx context.Context, _ string) (goal.Vocabulary, error) {
	if err := ctx.Err(); err != nil {
		return goal.Vocabulary{}, err
	}
	r, err := b.Store.Projects()
	if err != nil {
		return goal.Vocabulary{}, err
	}
	return goal.VocabularyOf(&r), nil
}

var _ goal.Filer = (*GoalBook)(nil)

// ProjectsView is GET /surface/projects: every project with its icon as a
// data URL, each goal's filing, and the tags in use.
type ProjectsView struct {
	Projects []ProjectView                `json:"projects"`
	Goals    map[domain.GoalID]GoalFiling `json:"goals"`
	Tags     []string                     `json:"tags"`
}

// ProjectView is a project as the window shows it.
type ProjectView struct {
	ID      domain.ProjectID       `json:"id"`
	Name    string                 `json:"name"`
	Icon    string                 `json:"icon,omitempty"`
	Glyph   string                 `json:"glyph,omitempty"`
	Color   string                 `json:"color,omitempty"`
	Sources []domain.ProjectSource `json:"sources,omitempty"`
}

// GoalFiling is how one goal is filed.
type GoalFiling struct {
	Project domain.ProjectID `json:"project,omitempty"`
	Tags    []string         `json:"tags,omitempty"`
}

// ProjectsView reads the registry for the window.
func (s *Store) ProjectsView() (ProjectsView, error) {
	r, err := s.Projects()
	if err != nil {
		return ProjectsView{}, err
	}
	out := ProjectsView{Projects: []ProjectView{}, Goals: map[domain.GoalID]GoalFiling{}, Tags: r.InUse()}
	if out.Tags == nil {
		out.Tags = []string{}
	}
	for i, p := range r.Projects {
		view := ProjectView{ID: p.ID, Name: p.Name, Sources: p.Sources, Glyph: p.Glyph, Color: p.Color}
		if i < maxIconDataURLs {
			view.Icon = iconDataURL(p.Icon)
		}
		out.Projects = append(out.Projects, view)
	}
	for id, f := range r.Goals {
		if f.Project != "" || len(f.Tags) > 0 {
			out.Goals[id] = GoalFiling{Project: f.Project, Tags: f.Tags}
		}
	}
	return out, nil
}

// iconDataURL reads a project's icon as a data URL; a file that moved or
// grew past the limit shows no icon.
func iconDataURL(path string) string {
	if path == "" || checkIcon(path) != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	kind := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
	switch strings.ToLower(filepath.Ext(path)) {
	case ".svg":
		kind = "image/svg+xml"
	case ".ico":
		kind = "image/x-icon"
	}
	if kind == "" {
		return ""
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// applyFiling fills goals' project and tags from the registry.
func (s *Store) applyFiling(goals []domain.Goal) {
	r, err := s.Projects()
	if err != nil {
		return
	}
	for i := range goals {
		r.Apply(&goals[i])
	}
}

// SettledAfter is how long a completed goal stays in the Goals before Orb
// archives it. Archived goals stay searchable under Archived.
const SettledAfter = 7 * 24 * time.Hour

// ArchiveSettled archives completed goals nobody touched for SettledAfter,
// so the Goals list holds what is in play. It returns how many it archived.
func (s *Store) ArchiveSettled(now time.Time) (int, error) {
	items, err := s.List(contract.Goal)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, item := range items {
		if item.Status != domain.GoalCompleted || now.Sub(item.UpdatedAt) < SettledAfter {
			continue
		}
		if err := s.SetArchived(item.Target, true); err != nil {
			if errors.Is(err, contract.ErrConflict) {
				continue
			}
			return n, err
		}
		n++
	}
	return n, nil
}
