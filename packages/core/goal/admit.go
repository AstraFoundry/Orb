package goal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"orb.local/core/domain"
)

// Verdict is what Admit decided for one branch assignment.
type Verdict string

const (
	VerdictStart  Verdict = "start"
	VerdictReplay Verdict = "replay"
	VerdictAttach Verdict = "attach"
	VerdictWait   Verdict = "wait"
)

// BranchRequest is one dispatch_agent assignment the gate admits.
// A nil DependsOn keeps the dependencies already stored on the branch.
type BranchRequest struct {
	TaskID       domain.GoalTaskID
	Title        string
	ParentID     domain.GoalTaskID
	DependsOn    []domain.GoalTaskID
	Agent        domain.AgentID
	SessionID    domain.SessionID
	NewSessionID domain.SessionID
	Model        string
	Instruction  string
	Rerun        bool
	// Receipt is the outer runtime task that carries this attempt.
	Receipt string
}

// Admission is the gate's decision. Task is the branch it names.
// Blockers is set when Verdict is wait. Reason is a sentence for the model.
type Admission struct {
	Verdict  Verdict
	Task     domain.GoalTask
	Blockers []domain.GoalTaskID
	Reason   string
}

// DispatchKey fingerprints an assignment: the agent and the instruction after
// TrimSpace and collapsing internal whitespace. The same key on a settled
// branch replays; a different key is a different assignment.
func DispatchKey(agent domain.AgentID, instruction string) string {
	sum := sha256.Sum256([]byte(string(agent) + "\n" + normalizeSpace(instruction)))
	return hex.EncodeToString(sum[:])
}

// Admit decides whether a branch assignment may be submitted, and records
// that decision on the goal. live reports whether a runtime receipt is still
// in flight. A nil live treats every receipt as finished.
//
// An attempt that never settled (queued or running, with an empty receipt or
// one live rejects) starts again, so a crashed branch does not stay running.
// A settled failure or cancellation replays until the instruction changes or
// Rerun is set. A branch that still has blockers is saved as queued with no
// new attempt and an empty receipt, so the plan is visible and nothing is submitted.
func Admit(g domain.Goal, req BranchRequest, live func(string) bool, now time.Time) (domain.Goal, Admission, error) {
	if g.ID == "" {
		return domain.Goal{}, Admission{}, fmt.Errorf("%w: goal id is required", ErrInvalid)
	}
	if UserArchived(g) {
		return domain.Goal{}, Admission{}, fmt.Errorf("%w: %s", ErrArchived, g.ID)
	}
	now = utc(now)
	existing, found, err := findBranch(g, req)
	if err != nil {
		return domain.Goal{}, Admission{}, err
	}
	if req.SessionID != "" && req.NewSessionID != "" {
		return domain.Goal{}, Admission{}, fmt.Errorf("%w: conflicting session requests", ErrInvalid)
	}
	if req.SessionID != "" && (!found || req.TaskID == "" || req.Rerun ||
		existing.SessionID != req.SessionID || existing.AgentID != req.Agent) {
		return domain.Goal{}, Admission{}, fmt.Errorf("%w: session does not belong to this branch", ErrInvalid)
	}
	if req.SessionID != "" && req.Model != "" && req.Model != existing.Model {
		return domain.Goal{}, Admission{}, fmt.Errorf("%w: model differs from the branch session", ErrInvalid)
	}
	if req.Model == "" && (req.SessionID != "" || (req.Rerun && existing.AgentID == req.Agent)) {
		req.Model = existing.Model
	}
	key := DispatchKey(req.Agent, req.Instruction)
	if req.Model != "" {
		sum := sha256.Sum256([]byte(key + "\n" + req.Model))
		key = hex.EncodeToString(sum[:])
	}
	if !found {
		task := domain.GoalTask{ID: NewTaskID(), GoalID: g.ID, CreatedAt: now}
		return commitStart(g, task, req, key, now)
	}
	switch existing.Status {
	case domain.GoalTaskNeedsYou:
		if existing.Receipt != "" && (live == nil || !live(existing.Receipt)) {
			return commitStart(g, existing, req, key, now)
		}
		return unchanged(g, Admission{Verdict: VerdictAttach, Task: existing, Reason: "This branch is waiting on the user."})
	case domain.GoalTaskWaitingExternal:
		return unchanged(g, Admission{Verdict: VerdictAttach, Task: existing, Reason: "This branch is waiting outside Orb."})
	case domain.GoalTaskQueued, domain.GoalTaskRunning:
		if existing.Receipt != "" && live != nil && live(existing.Receipt) {
			reason := "This branch is already running."
			if existing.Status == domain.GoalTaskQueued {
				reason = "This branch is already queued."
			}
			return unchanged(g, Admission{Verdict: VerdictAttach, Task: existing, Reason: reason})
		}
		// Interrupted: the receipt is empty or no longer live. Start again.
		return commitStart(g, existing, req, key, now)
	case domain.GoalTaskDone:
		if req.Rerun {
			return commitStart(g, existing, req, key, now)
		}
		if existing.DispatchKey == key {
			return unchanged(g, Admission{Verdict: VerdictReplay, Task: existing, Reason: "This branch already finished this assignment."})
		}
		if req.TaskID != "" {
			return commitStart(g, existing, req, key, now)
		}
		return unchanged(g, Admission{Verdict: VerdictReplay, Task: existing, Reason: "This branch already finished. Pass task_id to continue it, or set rerun to redo it."})
	case domain.GoalTaskFailed, domain.GoalTaskCancelled:
		if existing.DispatchKey == key && !req.Rerun {
			reason := "This assignment already failed. Change the instruction or set rerun to retry."
			if existing.Status == domain.GoalTaskCancelled {
				reason = "This assignment was cancelled. Change the instruction or set rerun to retry."
			}
			return unchanged(g, Admission{Verdict: VerdictReplay, Task: existing, Reason: reason})
		}
		return commitStart(g, existing, req, key, now)
	default:
		return commitStart(g, existing, req, key, now)
	}
}

func commitStart(g domain.Goal, task domain.GoalTask, req BranchRequest, key string, now time.Time) (domain.Goal, Admission, error) {
	req.DependsOn = resolveDepends(g.Tasks, req.DependsOn)
	task, err := applyRequest(task, req, now)
	if err != nil {
		return domain.Goal{}, Admission{}, err
	}
	if err := validateLinks(withoutID(g.Tasks, task.ID), task); err != nil {
		return domain.Goal{}, Admission{}, err
	}
	view := withTask(g.Tasks, task)
	blockers := Blockers(view, task)
	if len(blockers) > 0 {
		task.Status = domain.GoalTaskQueued
		task.Receipt = ""
		task.Activity = ""
		if task.SessionID == "" && req.Agent != "" {
			task.AgentID = req.Agent
		}
		task.UpdatedAt = now
		if task.CreatedAt.IsZero() {
			task.CreatedAt = now
		}
		next := writeBranch(g, task, now)
		return next, Admission{
			Verdict: VerdictWait, Task: task, Blockers: append([]domain.GoalTaskID(nil), blockers...),
			Reason: blockerReason(view, blockers),
		}, nil
	}
	task.Status = domain.GoalTaskRunning
	task.Activity = "Working"
	task.AgentID = req.Agent
	task.Model = req.Model
	if req.NewSessionID != "" {
		task.SessionID = req.NewSessionID
	} else if req.SessionID != "" {
		task.SessionID = req.SessionID
	}
	task.DispatchKey = key
	task.Attempt++
	task.Receipt = req.Receipt
	task.Outcome = ""
	task.Artifacts = nil
	task.UpdatedAt = now
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	next := writeBranch(g, task, now)
	saved := branchByID(next, task.ID)
	return next, Admission{Verdict: VerdictStart, Task: saved}, nil
}

func applyRequest(task domain.GoalTask, req BranchRequest, now time.Time) (domain.GoalTask, error) {
	if title := strings.TrimSpace(req.Title); title != "" {
		task.Title = limit(title, maxTitleRunes)
	}
	if strings.TrimSpace(task.Title) == "" {
		return domain.GoalTask{}, fmt.Errorf("%w: a branch needs a title", ErrInvalid)
	}
	if req.ParentID != "" {
		task.ParentID = req.ParentID
	}
	if req.DependsOn != nil {
		task.DependsOn = append([]domain.GoalTaskID(nil), req.DependsOn...)
	}
	task.UpdatedAt = now
	return task, nil
}

func findBranch(g domain.Goal, req BranchRequest) (domain.GoalTask, bool, error) {
	if req.TaskID != "" {
		for _, task := range g.Tasks {
			if task.ID == req.TaskID {
				return task, true, nil
			}
		}
		return domain.GoalTask{}, false, fmt.Errorf("%w: branch %s", ErrNotFound, req.TaskID)
	}
	folded := FoldTitle(req.Title)
	if folded == "" {
		return domain.GoalTask{}, false, fmt.Errorf("%w: a branch needs a title", ErrInvalid)
	}
	var best domain.GoalTask
	found := false
	for _, task := range g.Tasks {
		if FoldTitle(task.Title) != folded {
			continue
		}
		if !found || betterBranch(task, best) {
			best = task
			found = true
		}
	}
	return best, found, nil
}

// betterBranch prefers an unsettled branch, then the most recently updated one.
func betterBranch(task, best domain.GoalTask) bool {
	taskOpen := !task.Status.Settled()
	bestOpen := !best.Status.Settled()
	if taskOpen != bestOpen {
		return taskOpen
	}
	return task.UpdatedAt.After(best.UpdatedAt)
}

func blockerReason(tasks []domain.GoalTask, ids []domain.GoalTaskID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		label := string(id)
		for _, task := range tasks {
			if task.ID != id {
				continue
			}
			if task.Status == domain.GoalTaskFailed || task.Status == domain.GoalTaskCancelled {
				label = string(id) + " (" + string(task.Status) + ")"
			}
			break
		}
		parts[i] = label
	}
	return "Waiting on " + strings.Join(parts, ", ") + "."
}

func unchanged(g domain.Goal, adm Admission) (domain.Goal, Admission, error) {
	g = cloneGoal(g)
	if task, ok := branchIn(g, adm.Task.ID); ok {
		adm.Task = task
	}
	return g, adm, nil
}

func writeBranch(g domain.Goal, task domain.GoalTask, now time.Time) domain.Goal {
	g.Requests = cloneRequests(g.Requests)
	g.Tasks = withTask(g.Tasks, task)
	g.SessionIDs = sessionIDs(g.Tasks)
	g = DeriveStatus(g)
	g.UpdatedAt = now
	return g
}

func withTask(tasks []domain.GoalTask, task domain.GoalTask) []domain.GoalTask {
	out := cloneTasks(tasks)
	for i := range out {
		if out[i].ID == task.ID {
			out[i] = task
			out[i].DependsOn = append([]domain.GoalTaskID(nil), task.DependsOn...)
			out[i].Artifacts = append([]string(nil), task.Artifacts...)
			return out
		}
	}
	task.DependsOn = append([]domain.GoalTaskID(nil), task.DependsOn...)
	task.Artifacts = append([]string(nil), task.Artifacts...)
	return append(out, task)
}

func withoutID(tasks []domain.GoalTask, id domain.GoalTaskID) []domain.GoalTask {
	out := make([]domain.GoalTask, 0, len(tasks))
	for _, task := range tasks {
		if task.ID != id {
			out = append(out, task)
		}
	}
	return out
}

func branchByID(g domain.Goal, id domain.GoalTaskID) domain.GoalTask {
	task, _ := branchIn(g, id)
	return task
}

func branchIn(g domain.Goal, id domain.GoalTaskID) (domain.GoalTask, bool) {
	for _, task := range g.Tasks {
		if task.ID == id {
			return task, true
		}
	}
	return domain.GoalTask{}, false
}

// FoldTitle normalizes a goal or branch title for identity: trim, collapse
// internal whitespace, and case-fold.
func FoldTitle(text string) string {
	return strings.ToLower(normalizeSpace(text))
}

// resolveDepends rewrites a dependency that is not a branch id but matches a
// branch title on the goal. An id that already names a branch is left as it is.
func resolveDepends(tasks []domain.GoalTask, ids []domain.GoalTaskID) []domain.GoalTaskID {
	if ids == nil {
		return nil
	}
	out := make([]domain.GoalTaskID, len(ids))
	for i, id := range ids {
		out[i] = resolveBranchRef(tasks, id)
	}
	return out
}

func resolveBranchRef(tasks []domain.GoalTask, id domain.GoalTaskID) domain.GoalTaskID {
	if id == "" {
		return id
	}
	for _, task := range tasks {
		if task.ID == id {
			return id
		}
	}
	folded := FoldTitle(string(id))
	if folded == "" {
		return id
	}
	var best domain.GoalTask
	found := false
	for _, task := range tasks {
		if FoldTitle(task.Title) != folded {
			continue
		}
		if !found || betterBranch(task, best) {
			best = task
			found = true
		}
	}
	if !found {
		return id
	}
	return best.ID
}

func normalizeSpace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
