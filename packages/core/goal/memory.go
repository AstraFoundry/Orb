package goal

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/project"
)

// Book is the port the Main Agent uses to keep goals.
type Book interface {
	ListActive(ctx context.Context, owner string) ([]domain.Goal, error)
	// ListRecent returns settled goals updated at or after since, newest
	// first. Settled means completed, or needs-you with a failed branch.
	// Muted and user-archived goals stay hidden.
	ListRecent(ctx context.Context, owner string, since time.Time) ([]domain.Goal, error)
	Get(ctx context.Context, owner string, id domain.GoalID) (domain.Goal, error)
	OpenRequest(ctx context.Context, owner, title, brief string, request domain.GoalRequest) (domain.Goal, error)
	Attach(ctx context.Context, owner string, id domain.GoalID, request domain.GoalRequest) error
	Merge(ctx context.Context, owner string, into domain.GoalID, from []domain.GoalID) (domain.Goal, error)
	UpsertTask(ctx context.Context, owner string, task domain.GoalTask) (domain.GoalTask, error)
	// Admit decides one branch assignment under the book's lock and persists
	// a start or a wait. Replay and attach do not write.
	Admit(ctx context.Context, owner string, goalID domain.GoalID, req BranchRequest, live func(string) bool) (Admission, error)
	ApplySession(ctx context.Context, owner string, sess domain.Session) error
}

// Memory is an in-memory Book for tests and for the rules themselves.
type Memory struct {
	mu       sync.Mutex
	now      func() time.Time
	goals    map[string]map[domain.GoalID]domain.Goal
	registry project.Registry
}

// NewMemory returns an empty book.
func NewMemory() *Memory {
	return &Memory{goals: map[string]map[domain.GoalID]domain.Goal{}, now: time.Now, registry: project.New()}
}

func (m *Memory) clock() time.Time {
	if m.now != nil {
		return m.now().UTC()
	}
	return time.Now().UTC()
}

func (m *Memory) ownerMap(owner string) map[domain.GoalID]domain.Goal {
	goals := m.goals[owner]
	if goals == nil {
		goals = map[domain.GoalID]domain.Goal{}
		m.goals[owner] = goals
	}
	return goals
}

// ListActive returns goals that are still in play for owner, with every
// branch and the most recent requests.
func (m *Memory) ListActive(_ context.Context, owner string) ([]domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Goal
	for _, g := range m.goals[owner] {
		if !active(g) {
			continue
		}
		g = cloneGoal(g)
		g.Requests = RecentRequests(g.Requests, RecentRequestCap)
		m.registry.Apply(&g)
		out = append(out, g)
	}
	sortNewest(out)
	return out, nil
}

// ListRecent returns settled goals for owner updated at or after since.
func (m *Memory) ListRecent(_ context.Context, owner string, since time.Time) ([]domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Goal
	for _, g := range m.goals[owner] {
		if !RecentSettled(g, since) {
			continue
		}
		g = cloneGoal(g)
		g.Requests = RecentRequests(g.Requests, RecentRequestCap)
		m.registry.Apply(&g)
		out = append(out, g)
	}
	sortNewest(out)
	return out, nil
}

// Get returns one goal, including an archived one.
func (m *Memory) Get(_ context.Context, owner string, id domain.GoalID) (domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][id]
	if !ok {
		return domain.Goal{}, ErrNotFound
	}
	g = cloneGoal(g)
	m.registry.Apply(&g)
	return g, nil
}

// Open records a new goal whose first request is the current objective.
func (m *Memory) Open(ctx context.Context, owner, title, brief, request string) (domain.Goal, error) {
	return m.OpenRequest(ctx, owner, title, brief, domain.GoalRequest{Text: request})
}

// OpenRequest binds the first receipt in the initial write, just like an attached request.
func (m *Memory) OpenRequest(ctx context.Context, owner, title, brief string, request domain.GoalRequest) (domain.Goal, error) {
	g, err := Open(NewGoalID(), title, brief, request.Text, m.clock())
	if len(g.Requests) > 0 {
		g.Requests[0].TaskID = request.TaskID
		g.Requests[0].Conversation = request.Conversation
	}
	if err != nil {
		return domain.Goal{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ownerMap(owner)[g.ID] = g
	return cloneGoal(g), nil
}

// Attach folds a request into an existing goal.
func (m *Memory) Attach(_ context.Context, owner string, id domain.GoalID, request domain.GoalRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][id]
	if !ok {
		return ErrNotFound
	}
	next, err := Attach(g, request, m.clock())
	if err != nil {
		return err
	}
	m.goals[owner][id] = next
	return nil
}

// Merge moves sources into into and archives the sources.
func (m *Memory) Merge(_ context.Context, owner string, into domain.GoalID, from []domain.GoalID) (domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	goals := m.goals[owner]
	dst, ok := goals[into]
	if !ok {
		return domain.Goal{}, ErrNotFound
	}
	sources := make([]domain.Goal, 0, len(from))
	for _, id := range from {
		src, ok := goals[id]
		if !ok {
			return domain.Goal{}, ErrNotFound
		}
		sources = append(sources, src)
	}
	merged, archived, err := Merge(dst, sources, m.clock())
	if err != nil {
		return domain.Goal{}, err
	}
	goals[merged.ID] = merged
	for _, src := range archived {
		goals[src.ID] = src
	}
	return cloneGoal(merged), nil
}

// Admit applies the dispatch gate to one branch and stores a start or a wait.
func (m *Memory) Admit(_ context.Context, owner string, id domain.GoalID, req BranchRequest, live func(string) bool) (Admission, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][id]
	if !ok {
		return Admission{}, ErrNotFound
	}
	next, adm, err := Admit(g, req, live, m.clock())
	if err != nil {
		return Admission{}, err
	}
	if adm.Verdict == VerdictStart || adm.Verdict == VerdictWait {
		m.goals[owner][id] = next
	}
	return adm, nil
}

// UpsertTask creates or updates a branch and refreshes the goal's status.
func (m *Memory) UpsertTask(_ context.Context, owner string, task domain.GoalTask) (domain.GoalTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.goals[owner][task.GoalID]
	if !ok {
		return domain.GoalTask{}, ErrNotFound
	}
	next, saved, err := UpsertTask(g, task, m.clock())
	if err != nil {
		return domain.GoalTask{}, err
	}
	m.goals[owner][task.GoalID] = next
	return saved, nil
}

// ApplySession updates every branch of owner that this session carries out.
func (m *Memory) ApplySession(_ context.Context, owner string, sess domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	goals := m.goals[owner]
	for id, g := range goals {
		if next, ok := ApplySession(g, sess, m.clock()); ok {
			goals[id] = next
		}
	}
	return nil
}

func sortNewest(goals []domain.Goal) {
	slices.SortFunc(goals, func(a, b domain.Goal) int {
		if c := b.UpdatedAt.Compare(a.UpdatedAt); c != 0 {
			return c
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
}

func active(g domain.Goal) bool {
	if g.Muted || UserArchived(g) {
		return false
	}
	switch g.Status {
	case domain.GoalArchived, domain.GoalCompleted:
		return false
	default:
		return true
	}
}

func cloneGoal(g domain.Goal) domain.Goal {
	g.Requests = cloneRequests(g.Requests)
	g.Tasks = cloneTasks(g.Tasks)
	g.SessionIDs = append([]domain.SessionID(nil), g.SessionIDs...)
	g.TriggerIDs = append([]domain.TriggerID(nil), g.TriggerIDs...)
	g.Corrections = append([]string(nil), g.Corrections...)
	g.Tags = append([]string(nil), g.Tags...)
	return g
}

var _ Filer = (*Memory)(nil)

var _ Book = (*Memory)(nil)

// FileRequest is how the superagent files a goal. Empty fields leave that
// part as it is; Tags replaces the goal's tags when not nil.
type FileRequest struct {
	// Project names the project (made when none has that name).
	Project string
	Tags    []string
	// Icon is the absolute path of an image file the superagent found that
	// marks the project.
	Icon string
	// Source is an absolute folder the project's work happens in, added to
	// the project so later goals there are filed with it.
	Source string
	// Glyph and Color mark a project no image marks: an icon from
	// project.Glyphs and a #RRGGBB color the superagent chose.
	Glyph string
	Color string
}

// Filer files goals into projects and tags them (ADR 023). A Book may
// implement it; the Main Agent offers its filing tools only then.
type Filer interface {
	// FileGoal files a goal and returns it as filed.
	FileGoal(ctx context.Context, owner string, id domain.GoalID, req FileRequest) (domain.Goal, error)
	// MergeTag folds one tag into another for every goal.
	MergeTag(ctx context.Context, owner, from, into string) error
	// Vocabulary lists the project names, the tags in use, and the goals
	// not yet filed with the folder each one's work runs in.
	Vocabulary(ctx context.Context, owner string) (Vocabulary, error)
}

// Vocabulary is what the superagent reuses when it files goals.
type Vocabulary struct {
	Projects []string
	Tags     []string
	Unfiled  map[domain.GoalID]string
}

// FileGoal files a goal in the in-memory registry.
func (m *Memory) FileGoal(_ context.Context, owner string, id domain.GoalID, req FileRequest) (domain.Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.ownerMap(owner)[id]
	if !ok {
		return domain.Goal{}, ErrNotFound
	}
	if err := FileInto(&m.registry, id, req, m.clock()); err != nil {
		return domain.Goal{}, err
	}
	m.registry.Apply(&g)
	return g, nil
}

// FileInto applies a file request to a registry: the project, its source
// and icon, then the tags. Adapters check the icon and source paths before.
func FileInto(r *project.Registry, id domain.GoalID, req FileRequest, now time.Time) error {
	f, _ := r.Filing(id)
	pid := f.Project
	if strings.TrimSpace(req.Project) != "" {
		p, err := r.Ensure(req.Project, "", now)
		if err != nil {
			return err
		}
		pid = p.ID
		r.File(id, pid, true)
	}
	if (req.Icon != "" || req.Source != "" || req.Glyph != "") && pid == "" {
		return fmt.Errorf("%w: name the project first", project.ErrInvalid)
	}
	if req.Source != "" {
		if err := r.AddSource(pid, domain.ProjectSource{Kind: domain.SourceFolder, Ref: req.Source}, now); err != nil {
			return err
		}
	}
	if req.Icon != "" {
		r.SetIcon(pid, req.Icon, now)
	}
	if req.Glyph != "" || req.Color != "" {
		if err := r.SetGlyph(pid, req.Glyph, req.Color, now); err != nil {
			return err
		}
	}
	if req.Tags != nil {
		if _, err := r.Tag(id, req.Tags); err != nil {
			return err
		}
	}
	return nil
}

// MergeTag folds one tag into another.
func (m *Memory) MergeTag(_ context.Context, _ string, from, into string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.registry.MergeTag(from, into)
}

// Vocabulary lists project names, tags in use and unfiled goals.
func (m *Memory) Vocabulary(context.Context, string) (Vocabulary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return VocabularyOf(&m.registry), nil
}

// VocabularyOf reads a registry's vocabulary.
func VocabularyOf(r *project.Registry) Vocabulary {
	v := Vocabulary{Tags: r.InUse(), Unfiled: r.Unfiled()}
	for _, p := range r.Projects {
		v.Projects = append(v.Projects, p.Name)
	}
	return v
}

// SeeFolder records where a goal's work runs, as its sessions report it;
// tests use it as orbd's goal book does.
func (m *Memory) SeeFolder(id domain.GoalID, folder string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.registry.SeeFolder(id, folder)
}
