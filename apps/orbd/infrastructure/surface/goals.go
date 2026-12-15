package surface

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/goal"
	contract "orb.local/core/surface"
	"orb.local/core/task"
)

// GoalBook stores the superagent's goals in the surface directories.
// Branch tasks and requests live in .state/tasks.json. Session ids of those
// branches are mirrored to .state/sessions.json. Agents cannot write .state/.
type GoalBook struct {
	// mu is held across Get, compute, and save so two runs cannot both admit
	// the same branch.
	mu    sync.Mutex
	Store *Store
	Index contextindex.Index
	Now   func() time.Time
	// Session reads a persisted session, when the daemon has one.
	Session func(domain.SessionID) (domain.Session, bool)
	// Agent resolves the mounted agent that owns a session id.
	Agent func(sessionID string) string
}

func NewGoalBook(store *Store, index contextindex.Index) *GoalBook {
	return &GoalBook{Store: store, Index: index, Now: time.Now}
}

func (b *GoalBook) now() time.Time {
	if b == nil || b.Now == nil {
		return time.Now().UTC()
	}
	return b.Now().UTC()
}

func (b *GoalBook) ListActive(ctx context.Context, owner string) ([]domain.Goal, error) {
	owned, err := b.listOwned(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.Goal
	for _, g := range owned {
		if !goalActive(g) {
			continue
		}
		g.Requests = goal.RecentRequests(g.Requests, goal.RecentRequestCap)
		out = append(out, g)
	}
	return out, nil
}

// ListRecent returns settled goals updated at or after since, newest first.
func (b *GoalBook) ListRecent(ctx context.Context, owner string, since time.Time) ([]domain.Goal, error) {
	owned, err := b.listOwned(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.Goal
	for _, g := range owned {
		if !goal.RecentSettled(g, since) {
			continue
		}
		g.Requests = goal.RecentRequests(g.Requests, goal.RecentRequestCap)
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, c domain.Goal) int {
		if cmp := c.UpdatedAt.Compare(a.UpdatedAt); cmp != 0 {
			return cmp
		}
		if a.ID < c.ID {
			return -1
		}
		if a.ID > c.ID {
			return 1
		}
		return 0
	})
	return out, nil
}

func (b *GoalBook) listOwned(ctx context.Context, owner string) ([]domain.Goal, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	summaries, err := b.Store.List(contract.Goal)
	if err != nil {
		return nil, err
	}
	var out []domain.Goal
	for _, summary := range summaries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		g, err := b.Store.loadGoal(domain.GoalID(summary.ID))
		if err != nil {
			return nil, err
		}
		if g.goalOwner != "" && g.goalOwner != owner {
			continue
		}
		out = append(out, g.Goal)
	}
	b.Store.applyFiling(out)
	return out, nil
}

func (b *GoalBook) Get(ctx context.Context, owner string, id domain.GoalID) (domain.Goal, error) {
	if err := ctx.Err(); err != nil {
		return domain.Goal{}, err
	}
	g, err := b.Store.loadGoal(id)
	if err != nil {
		return domain.Goal{}, err
	}
	if g.goalOwner != "" && owner != "" && g.goalOwner != owner {
		return domain.Goal{}, goal.ErrNotFound
	}
	out := []domain.Goal{g.Goal}
	b.Store.applyFiling(out)
	return out[0], nil
}

func (b *GoalBook) Open(ctx context.Context, owner, title, brief, request string) (domain.Goal, error) {
	return b.OpenRequest(ctx, owner, title, brief, domain.GoalRequest{Text: request})
}

// OpenRequest binds the first receipt in the initial write, just like an attached request.
func (b *GoalBook) OpenRequest(ctx context.Context, owner, title, brief string, request domain.GoalRequest) (domain.Goal, error) {
	if err := ctx.Err(); err != nil {
		return domain.Goal{}, err
	}
	g, err := goal.Open(goal.NewGoalID(), title, brief, request.Text, b.now())
	if len(g.Requests) > 0 {
		g.Requests[0].TaskID = request.TaskID
		g.Requests[0].Conversation = request.Conversation
	}
	if err != nil {
		return domain.Goal{}, err
	}
	source, err := goalSource(g)
	if err != nil {
		return domain.Goal{}, err
	}
	if err := b.Store.createGoal(string(g.ID), source, goalFile(owner, g)); err != nil {
		return domain.Goal{}, err
	}
	b.reindex(ctx, g)
	return g, nil
}

func (b *GoalBook) Attach(ctx context.Context, owner string, id domain.GoalID, request domain.GoalRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	g, err := b.Get(ctx, owner, id)
	if err != nil {
		return err
	}
	b.Store.admission.Lock()
	defer b.Store.admission.Unlock()
	if db := b.Store.options.Journal; db != nil {
		current, err := db.Board(id, 0)
		if err != nil {
			return err
		}
		if !current.AcceptsWork() {
			return goal.ErrArchived
		}
	}
	next, err := goal.Attach(g, request, b.now())
	if err != nil {
		return err
	}
	return b.save(ctx, owner, next)
}

func (b *GoalBook) Merge(ctx context.Context, owner string, into domain.GoalID, from []domain.GoalID) (domain.Goal, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Goal{}, err
	}
	dst, err := b.Get(ctx, owner, into)
	if err != nil {
		return domain.Goal{}, err
	}
	sources := make([]domain.Goal, 0, len(from))
	for _, id := range from {
		src, err := b.Get(ctx, owner, id)
		if err != nil {
			return domain.Goal{}, err
		}
		sources = append(sources, src)
	}
	merged, archived, err := goal.Merge(dst, sources, b.now())
	if err != nil {
		return domain.Goal{}, err
	}
	saving := make([]domain.Goal, 0, 1+len(archived))
	saving = append(saving, merged)
	saving = append(saving, archived...)
	if err := b.Store.saveGoals(owner, saving); err != nil {
		return domain.Goal{}, err
	}
	for _, g := range saving {
		b.reindex(ctx, g)
	}
	return merged, nil
}

func (b *GoalBook) UpsertTask(ctx context.Context, owner string, task domain.GoalTask) (domain.GoalTask, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.upsertTask(ctx, owner, task)
}

// Admit applies the dispatch gate and persists a start or a wait under b.mu.
func (b *GoalBook) Admit(ctx context.Context, owner string, id domain.GoalID, req goal.BranchRequest, live func(string) bool) (goal.Admission, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Store.admission.Lock()
	defer b.Store.admission.Unlock()
	if err := ctx.Err(); err != nil {
		return goal.Admission{}, err
	}
	g, err := b.Get(ctx, owner, id)
	if err != nil {
		return goal.Admission{}, err
	}
	if b.Store.options.Journal != nil {
		board, err := b.Store.options.Journal.Board(id, 0)
		if err != nil {
			return goal.Admission{}, err
		}
		if !board.AcceptsWork() {
			return goal.Admission{}, goal.ErrArchived
		}
	}
	next, adm, err := goal.Admit(g, req, live, b.now())
	if err != nil {
		return goal.Admission{}, err
	}
	if adm.Verdict == goal.VerdictStart || adm.Verdict == goal.VerdictWait {
		if err := b.save(ctx, owner, next); err != nil {
			return goal.Admission{}, err
		}
	}
	return adm, nil
}

func (b *GoalBook) upsertTask(ctx context.Context, owner string, task domain.GoalTask) (domain.GoalTask, error) {
	if err := ctx.Err(); err != nil {
		return domain.GoalTask{}, err
	}
	g, err := b.Get(ctx, owner, task.GoalID)
	if err != nil {
		return domain.GoalTask{}, err
	}
	next, saved, err := goal.UpsertTask(g, task, b.now())
	if err != nil {
		return domain.GoalTask{}, err
	}
	if err := b.save(ctx, owner, next); err != nil {
		return domain.GoalTask{}, err
	}
	return saved, nil
}

func (b *GoalBook) ApplySession(ctx context.Context, owner string, sess domain.Session) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.touchSession(ctx, owner, "", "", sess)
}

// ObserveTask maps a task receipt onto the branches whose sessions it lists.
func (b *GoalBook) ObserveTask(ctx context.Context, owner string, ev task.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if ev.Task.State.Terminal() {
		if err := b.Store.ProjectReceipt(owner, string(ev.Task.ID)); err != nil {
			return err
		}
	}
	for _, id := range ev.Task.Sessions {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if ev.SessionID != "" && ev.SessionID != id &&
			(ev.Task.Permission == nil || ev.Task.Permission.SessionID != id) &&
			(ev.Task.Input == nil || ev.Task.Input.SessionID != id) {
			continue
		}
		sessionID := domain.SessionID(id)
		var stored domain.Session
		if b.Session != nil {
			stored, _ = b.Session(sessionID)
		}
		sess := sessionFromTask(ev, sessionID, stored)
		if sess.Status == "" {
			continue
		}
		var agent domain.AgentID
		if ev.Task.ID == "" && b.Agent != nil {
			agent = domain.AgentID(b.Agent(id))
		}
		if err := b.touchSession(ctx, owner, string(ev.Task.ID), agent, sess); err != nil {
			return err
		}
	}
	return nil
}

func (b *GoalBook) touchSession(ctx context.Context, owner, receipt string, agent domain.AgentID, sess domain.Session) error {
	summaries, err := b.Store.List(contract.Goal)
	if err != nil {
		return err
	}
	for _, summary := range summaries {
		if err := ctx.Err(); err != nil {
			return err
		}
		loaded, err := b.Store.loadGoal(domain.GoalID(summary.ID))
		if err != nil {
			return err
		}
		if loaded.goalOwner != "" && loaded.goalOwner != owner {
			continue
		}
		next, ok := goal.ApplyReceiptSession(loaded.Goal, receipt, sess, b.now())
		if receipt == "" && agent != "" {
			next, ok = goal.ClaimSession(loaded.Goal, agent, sess, b.now())
		}
		if !ok {
			continue
		}
		if err := b.save(ctx, owner, next); err != nil {
			return err
		}
		// Where the session works is a signal for the goal's project.
		if err := b.Store.SeeGoalFolder(next.ID, sess.Cwd); err != nil {
			return err
		}
	}
	return nil
}

func (b *GoalBook) save(ctx context.Context, owner string, g domain.Goal) error {
	if err := b.Store.saveGoals(owner, []domain.Goal{g}); err != nil {
		return err
	}
	b.reindex(ctx, g)
	return nil
}

func (b *GoalBook) reindex(ctx context.Context, g domain.Goal) {
	if b.Index == nil || ctx.Err() != nil {
		return
	}
	for _, task := range g.Tasks {
		if task.ID == "" {
			continue
		}
		var files []string
		for _, ref := range task.Artifacts {
			if ref != "" && !strings.Contains(ref, "://") {
				files = append(files, ref)
			}
		}
		err := b.Index.Upsert(ctx, contextindex.Record{
			ID:    "goal-task:" + string(g.ID) + ":" + string(task.ID),
			Kind:  contextindex.KindGoal,
			Title: task.Title,
			Body:  task.Outcome,
			Files: files,
			Evidence: contextindex.EvidenceRef{
				GoalID: string(g.ID), SessionID: string(task.SessionID), FilePaths: files,
			},
			UpdatedAt: task.UpdatedAt,
		})
		if err != nil {
			slog.Warn("index goal branch", "err", err)
			return
		}
	}
}

func sessionFromTask(ev task.Event, id domain.SessionID, stored domain.Session) domain.Session {
	sess := domain.Session{ID: id, Activity: ev.Task.Activity, AgentID: stored.AgentID}
	switch {
	case ev.Task.Permission != nil && (ev.Task.Permission.SessionID == "" || ev.Task.Permission.SessionID == string(id)):
		sess.Status = domain.SessionWaiting
		if ev.Task.Permission.Title != "" {
			sess.Activity = ev.Task.Permission.Title
		}
	case ev.Task.Input != nil && (ev.Task.Input.SessionID == "" || ev.Task.Input.SessionID == string(id)):
		sess.Status = domain.SessionWaiting
		if ev.Task.Input.Question != "" {
			sess.Activity = ev.Task.Input.Question
		}
	case ev.Task.State == task.Failed:
		sess.Status = domain.SessionFailed
		sess.Problem = ev.Task.Error
	case stored.Status == domain.SessionWaitingExternal &&
		(ev.Task.State == task.Running || ev.Task.State == task.Delegated || ev.Task.State == task.Finalizing):
		sess.Status = domain.SessionWaitingExternal
		if stored.Activity != "" {
			sess.Activity = stored.Activity
		}
	case ev.Task.State == task.Running || ev.Task.State == task.Delegated || ev.Task.State == task.Finalizing:
		sess.Status = domain.SessionWorking
	default:
		sess.Status = ""
	}
	return sess
}

type loadedGoal struct {
	domain.Goal
	goalOwner string
}

func goalActive(g domain.Goal) bool {
	if g.Muted || goal.UserArchived(g) {
		return false
	}
	switch g.Status {
	case domain.GoalArchived, domain.GoalCompleted:
		return false
	default:
		return true
	}
}

func goalFile(owner string, g domain.Goal) goalTasksFile {
	tasks := g.Tasks
	if tasks == nil {
		tasks = []domain.GoalTask{}
	}
	requests := g.Requests
	if requests == nil {
		requests = []domain.GoalRequest{}
	}
	return goalTasksFile{
		GoalTasksState: GoalTasksState{Tasks: tasks, Requests: requests},
		Owner:          owner,
		Archived:       goal.UserArchived(g),
		Muted:          g.Muted,
		TriggerIDs:     g.TriggerIDs,
	}
}

func goalSource(g domain.Goal) ([]byte, error) {
	status := string(g.Status)
	if status == "" {
		status = string(domain.GoalActive)
	}
	doc := contract.Document{
		Kind:  contract.Goal,
		Attrs: map[string]string{"version": "1", "id": string(g.ID), "status": status},
		Blocks: []contract.Block{
			{Tag: "headline", Text: g.Title},
			{Tag: "why", Text: g.Brief},
		},
	}
	data, err := contract.Serialize(doc)
	if err != nil {
		return nil, fmt.Errorf("compose goal document: %w", err)
	}
	parsed, err := contract.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("compose goal document: %w", err)
	}
	if issues := contract.Validate(parsed, contract.ValidateOptions{}); len(issues) != 0 {
		return nil, &CheckError{Issues: issues}
	}
	return data, nil
}

func (s *Store) createGoal(id string, source []byte, file goalTasksFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := Target{Kind: contract.Goal, ID: id}
	if _, err := s.createDocument(target, source); err != nil {
		return err
	}
	return s.writeGoalFile(domain.GoalID(id), file)
}

func (s *Store) saveGoals(owner string, goals []domain.Goal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range goals {
		file := goalFile(owner, g)
		if err := s.writeGoalFile(g.ID, file); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) loadGoal(id domain.GoalID) (loadedGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	detail, err := s.detail(Target{Kind: contract.Goal, ID: string(id)})
	if err != nil {
		return loadedGoal{}, err
	}
	if err := s.boardDetail(&detail); err != nil {
		return loadedGoal{}, err
	}
	g := domain.Goal{
		ID: id, Title: detail.Headline, Brief: blockText(detail.Document, "why"),
		Status: detail.Status, Muted: detail.goalMuted,
		CreatedAt: detail.UpdatedAt, UpdatedAt: detail.UpdatedAt,
		Tasks: []domain.GoalTask{}, Requests: []domain.GoalRequest{},
	}
	if detail.Board != nil {
		g.Brief = detail.Board.Criteria
		if detail.Board.State == "retired" || detail.Board.State == "paused" {
			g.Muted = true
		}
	}
	if detail.Tasks != nil {
		g.Tasks = append([]domain.GoalTask{}, detail.Tasks.Tasks...)
		g.Requests = append([]domain.GoalRequest{}, detail.Tasks.Requests...)
	}
	if detail.Sessions != nil {
		g.SessionIDs = append([]domain.SessionID{}, detail.Sessions.SessionIDs...)
		g.TriggerIDs = append([]domain.TriggerID{}, detail.Sessions.TriggerIDs...)
	}
	if detail.Worktree != nil {
		g.WorktreePath = detail.Worktree.Path
		g.WorktreeBranch = detail.Worktree.Branch
	}
	if detail.goalArchived {
		g.Status = domain.GoalArchived
		if len(g.Tasks) == 0 {
			g.Tasks = []domain.GoalTask{}
		}
	}
	if strings.EqualFold(strings.TrimSpace(detail.Document.Attrs["muted"]), "true") {
		g.Muted = true
	}
	for _, task := range g.Tasks {
		if task.UpdatedAt.After(g.UpdatedAt) {
			g.UpdatedAt = task.UpdatedAt
		}
		if g.CreatedAt.IsZero() || (!task.CreatedAt.IsZero() && task.CreatedAt.Before(g.CreatedAt)) {
			g.CreatedAt = task.CreatedAt
		}
	}
	if g.StatusDetail == "" {
		g.StatusDetail = detail.Document.Attrs["status-detail"]
	}
	return loadedGoal{Goal: g, goalOwner: detail.goalOwner}, nil
}

func (s *Store) writeGoalFile(id domain.GoalID, file goalTasksFile) error {
	target := Target{Kind: contract.Goal, ID: string(id)}
	root, err := s.openTarget(target, false)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, _, err := readDocument(root, target); err != nil {
		return err
	}
	if file.Tasks == nil {
		file.Tasks = []domain.GoalTask{}
	}
	if file.Requests == nil {
		file.Requests = []domain.GoalRequest{}
	}
	var previous goalTasksFile
	if _, err := readStatePresent(root, "tasks.json", &previous); err != nil {
		return err
	}
	if previous.Owner != "" && file.Owner != "" && previous.Owner != file.Owner {
		return fmt.Errorf("%w: goal belongs to another owner", goal.ErrNotFound)
	}
	if file.Owner == "" {
		file.Owner = previous.Owner
	}
	// A goal save rebuilds tasks.json from the domain goal, which has no
	// delete mark. Keep a soft delete until the user restores it.
	if file.DeletedAt.IsZero() {
		file.DeletedAt = previous.DeletedAt
	}
	// Nor does it know a goal the user archived while it still had tasks
	// (goal.UserArchived sees only empty ones); only the user unarchives.
	if !file.Archived {
		file.Archived = previous.Archived
	}
	if s.options.Journal != nil {
		if board, err := s.options.Journal.Board(id, 0); err == nil && (board.State == "paused" || board.State == "retired") {
			file.Muted = previous.Muted
		}
	}
	if err := s.writeGoalStatus(root, target, file); err != nil {
		return err
	}
	if err := writeState(root, "tasks.json", file); err != nil {
		return err
	}
	sessions := GoalSessions{SessionIDs: taskSessionIDs(file.Tasks), TriggerIDs: file.TriggerIDs}
	if err := writeState(root, "sessions.json", sessions); err != nil {
		return err
	}
	if err := s.projectGoal(target); err != nil {
		return err
	}
	s.publish(Update{Target: target, Type: "state"})
	return nil
}

// writeGoalStatus keeps the goal document's status attribute in step with
// its tasks, or archived when the goal is; a muted goal keeps its own.
func (s *Store) writeGoalStatus(root *os.Root, target Target, file goalTasksFile) error {
	doc, _, err := readDocument(root, target)
	if err != nil {
		return err
	}
	muted := file.Muted || strings.EqualFold(strings.TrimSpace(doc.Attrs["muted"]), "true")
	status := string(domain.GoalStatusOf(file.Tasks))
	if file.Archived {
		status = string(domain.GoalArchived)
	}
	if muted || doc.Attrs["status"] == status {
		return nil
	}
	if doc.Attrs == nil {
		doc.Attrs = map[string]string{}
	}
	doc.Attrs["status"] = status
	_, err = s.saveDocument(root, target, doc)
	return err
}

func taskSessionIDs(tasks []domain.GoalTask) []domain.SessionID {
	ids := []domain.SessionID{}
	seen := map[domain.SessionID]bool{}
	for _, task := range tasks {
		if task.SessionID == "" || seen[task.SessionID] {
			continue
		}
		seen[task.SessionID] = true
		ids = append(ids, task.SessionID)
	}
	return ids
}

func blockText(doc contract.Document, tag string) string {
	for _, block := range doc.Blocks {
		if block.Tag == tag {
			return strings.TrimSpace(block.PlainText())
		}
	}
	return ""
}

var _ goal.Book = (*GoalBook)(nil)
