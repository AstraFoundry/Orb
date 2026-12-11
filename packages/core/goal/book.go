// Package goal is the superagent's book of goals.
//
// Orb's Main Agent opens a goal, folds later requests into it, splits the
// work into branch tasks, and merges goals that turned out to be the same
// outcome. The user talks to Orb about the goal. Branch status follows the
// session that carries the branch out, and a goal's status is derived from
// its branches unless the user archived or muted it.
package goal

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/domain"
)

const (
	maxTitleRunes   = 240
	maxBriefRunes   = 4000
	maxRequestRunes = 8000
	maxOutcomeRunes = 2000
	maxActivityRune = 200
	// RecentRequestCap is how many requests ListActive returns, newest last.
	RecentRequestCap = 8
)

var (
	// ErrNotFound is a missing goal or branch.
	ErrNotFound = errors.New("goal was not found")
	// ErrArchived is a goal that was archived and no longer accepts work.
	ErrArchived = errors.New("goal is archived")
	// ErrInvalid is a goal request that breaks a book rule.
	ErrInvalid = errors.New("invalid goal")
	// ErrStale is a settle write whose attempt is no longer the branch's current one.
	ErrStale = errors.New("stale goal branch attempt")
)

// NewGoalID returns a surface-safe id for a new goal.
func NewGoalID() domain.GoalID { return domain.GoalID("g" + rand.Text()) }

// NewTaskID returns a surface-safe id for a new branch.
func NewTaskID() domain.GoalTaskID { return domain.GoalTaskID("t" + rand.Text()) }

// TaskStatusOfSession maps a live session onto a branch.
// SessionWaiting is a permission (or other user) wait. Idle and closed
// sessions do not move a branch; ok is then false.
func TaskStatusOfSession(status domain.SessionStatus) (domain.GoalTaskStatus, bool) {
	switch status {
	case domain.SessionWaiting:
		return domain.GoalTaskNeedsYou, true
	case domain.SessionWaitingExternal:
		return domain.GoalTaskWaitingExternal, true
	case domain.SessionStarting, domain.SessionWorking:
		return domain.GoalTaskRunning, true
	case domain.SessionFailed:
		return domain.GoalTaskFailed, true
	default:
		return "", false
	}
}

// UserArchived reports a goal archived by a merge or the user: its branches
// were moved or dropped, so an empty task list must not derive back to active.
func UserArchived(g domain.Goal) bool {
	return g.Status == domain.GoalArchived && len(g.Tasks) == 0
}

// RecentSettled reports a goal the recent snapshot may still show. It is
// completed, or needs-you with a failed branch, and it was updated at or
// after since. Muted and user-archived goals stay hidden.
func RecentSettled(g domain.Goal, since time.Time) bool {
	if g.Muted || UserArchived(g) || g.UpdatedAt.Before(since) {
		return false
	}
	if g.Status == domain.GoalCompleted {
		return true
	}
	if g.Status != domain.GoalNeedsYou {
		return false
	}
	for _, task := range g.Tasks {
		if task.Status == domain.GoalTaskFailed {
			return true
		}
	}
	return false
}

// DeriveStatus sets a goal's status from its branches. A user-archived or
// muted goal keeps its status.
func DeriveStatus(g domain.Goal) domain.Goal {
	if UserArchived(g) || g.Muted {
		return g
	}
	g.Status = domain.GoalStatusOf(g.Tasks)
	return g
}

// Open starts a goal. The first request is the objective that caused it,
// when the caller has one.
func Open(id domain.GoalID, title, brief, request string, now time.Time) (domain.Goal, error) {
	title = strings.TrimSpace(title)
	brief = strings.TrimSpace(brief)
	request = strings.TrimSpace(request)
	if id == "" || title == "" || brief == "" {
		return domain.Goal{}, fmt.Errorf("%w: a goal needs an id, a title, and a brief", ErrInvalid)
	}
	now = utc(now)
	g := domain.Goal{
		ID: id, Title: limit(title, maxTitleRunes), Brief: limit(brief, maxBriefRunes),
		Status: domain.GoalActive, CreatedAt: now, UpdatedAt: now,
		Tasks: []domain.GoalTask{}, Requests: []domain.GoalRequest{},
	}
	if request != "" {
		g.Requests = []domain.GoalRequest{{Text: limit(request, maxRequestRunes), At: now}}
	}
	return g, nil
}

// Attach folds one user request into a goal. A completed goal stays
// completed; its status changes only when a branch starts again and
// DeriveStatus runs.
func Attach(g domain.Goal, req domain.GoalRequest, now time.Time) (domain.Goal, error) {
	if UserArchived(g) {
		return domain.Goal{}, fmt.Errorf("%w: %s", ErrArchived, g.ID)
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		return domain.Goal{}, fmt.Errorf("%w: a request needs text", ErrInvalid)
	}
	req.Text = limit(req.Text, maxRequestRunes)
	if req.At.IsZero() {
		req.At = utc(now)
	} else {
		req.At = req.At.UTC()
	}
	g.Requests = append(cloneRequests(g.Requests), req)
	g.Tasks = cloneTasks(g.Tasks)
	g.UpdatedAt = utc(now)
	return g, nil
}

// Merge moves requests and branches from sources into dst and archives each
// source. Sources must be distinct from dst and from each other.
func Merge(dst domain.Goal, sources []domain.Goal, now time.Time) (domain.Goal, []domain.Goal, error) {
	if UserArchived(dst) {
		return domain.Goal{}, nil, fmt.Errorf("%w: %s", ErrArchived, dst.ID)
	}
	if len(sources) == 0 {
		return domain.Goal{}, nil, fmt.Errorf("%w: name the goals to merge", ErrInvalid)
	}
	now = utc(now)
	dst.Requests = cloneRequests(dst.Requests)
	dst.Tasks = cloneTasks(dst.Tasks)
	dst.SessionIDs = append([]domain.SessionID(nil), dst.SessionIDs...)
	dst.TriggerIDs = append([]domain.TriggerID(nil), dst.TriggerIDs...)
	dst.Corrections = append([]string(nil), dst.Corrections...)
	seen := map[domain.GoalID]bool{dst.ID: true}
	taskIDs := map[domain.GoalTaskID]bool{}
	for _, task := range dst.Tasks {
		taskIDs[task.ID] = true
	}
	archived := make([]domain.Goal, 0, len(sources))
	for _, src := range sources {
		if src.ID == "" || seen[src.ID] {
			return domain.Goal{}, nil, fmt.Errorf("%w: merge a different goal", ErrInvalid)
		}
		seen[src.ID] = true
		if UserArchived(src) {
			return domain.Goal{}, nil, fmt.Errorf("%w: %s", ErrArchived, src.ID)
		}
		dst.Requests = append(dst.Requests, cloneRequests(src.Requests)...)
		for _, task := range src.Tasks {
			if task.ID == "" || taskIDs[task.ID] {
				return domain.Goal{}, nil, fmt.Errorf("%w: duplicate branch %s", ErrInvalid, task.ID)
			}
			taskIDs[task.ID] = true
			task.GoalID = dst.ID
			dst.Tasks = append(dst.Tasks, task)
		}
		dst.SessionIDs = unionSessions(dst.SessionIDs, src.SessionIDs)
		dst.TriggerIDs = unionTriggers(dst.TriggerIDs, src.TriggerIDs)
		dst.Corrections = append(dst.Corrections, src.Corrections...)
		src.Requests = []domain.GoalRequest{}
		src.Tasks = []domain.GoalTask{}
		src.SessionIDs = nil
		src.TriggerIDs = nil
		src.Status = domain.GoalArchived
		src.UpdatedAt = now
		archived = append(archived, src)
	}
	dst.SessionIDs = sessionIDs(dst.Tasks)
	dst = DeriveStatus(dst)
	dst.UpdatedAt = now
	return dst, archived, nil
}

// UpsertTask creates a branch or updates the branch with the same id.
// An empty id allocates one. A set id that is not on the goal is an error.
// Empty fields on an update keep the stored value, except a settled status
// clears activity when the update does not set one.
func UpsertTask(g domain.Goal, task domain.GoalTask, now time.Time) (domain.Goal, domain.GoalTask, error) {
	if g.ID == "" {
		return domain.Goal{}, domain.GoalTask{}, fmt.Errorf("%w: goal id is required", ErrInvalid)
	}
	if UserArchived(g) {
		return domain.Goal{}, domain.GoalTask{}, fmt.Errorf("%w: %s", ErrArchived, g.ID)
	}
	now = utc(now)
	if task.GoalID == "" {
		task.GoalID = g.ID
	}
	if task.GoalID != g.ID {
		return domain.Goal{}, domain.GoalTask{}, fmt.Errorf("%w: branch belongs to another goal", ErrInvalid)
	}
	g.Tasks = cloneTasks(g.Tasks)
	g.Requests = cloneRequests(g.Requests)
	index := -1
	if task.ID != "" {
		for i := range g.Tasks {
			if g.Tasks[i].ID == task.ID {
				index = i
				break
			}
		}
	}
	if index >= 0 {
		if task.Status.Settled() && task.Attempt != 0 && task.Attempt != g.Tasks[index].Attempt {
			return domain.Goal{}, domain.GoalTask{}, fmt.Errorf("%w: branch %s", ErrStale, task.ID)
		}
		merged := mergeTask(g.Tasks[index], task, now)
		if err := validateLinks(without(g.Tasks, index), merged); err != nil {
			return domain.Goal{}, domain.GoalTask{}, err
		}
		g.Tasks[index] = merged
		task = merged
	} else {
		task.Title = strings.TrimSpace(task.Title)
		if task.ID != "" && task.Title == "" {
			return domain.Goal{}, domain.GoalTask{}, fmt.Errorf("%w: branch %s", ErrNotFound, task.ID)
		}
		if task.Title == "" {
			return domain.Goal{}, domain.GoalTask{}, fmt.Errorf("%w: a branch needs a title", ErrInvalid)
		}
		if task.ID == "" {
			task.ID = NewTaskID()
		}
		if task.Status == "" {
			task.Status = domain.GoalTaskQueued
		}
		task.Title = limit(task.Title, maxTitleRunes)
		task.Outcome = limit(strings.TrimSpace(task.Outcome), maxOutcomeRunes)
		task.Activity = oneLine(task.Activity)
		task.CreatedAt, task.UpdatedAt = now, now
		if err := validateLinks(g.Tasks, task); err != nil {
			return domain.Goal{}, domain.GoalTask{}, err
		}
		g.Tasks = append(g.Tasks, task)
	}
	g.SessionIDs = sessionIDs(g.Tasks)
	g = DeriveStatus(g)
	g.UpdatedAt = now
	return g, task, nil
}

// ApplySession copies a session's status and activity onto the branch that
// carries that session. Done and cancelled branches stay settled.
func ApplySession(g domain.Goal, sess domain.Session, now time.Time) (domain.Goal, bool) {
	return ApplyReceiptSession(g, "", sess, now)
}

// ApplyReceiptSession only lets the receipt that owns the current attempt
// update its bound branch. A delayed event from a previous attempt is ignored.
func ApplyReceiptSession(g domain.Goal, receipt string, sess domain.Session, now time.Time) (domain.Goal, bool) {
	if sess.ID == "" || UserArchived(g) {
		return g, false
	}
	status, mapped := TaskStatusOfSession(sess.Status)
	now = utc(now)
	g.Tasks = cloneTasks(g.Tasks)
	changed := false
	for i, task := range g.Tasks {
		if task.SessionID != sess.ID || (receipt != "" && task.Receipt != receipt) {
			continue
		}
		if task.Status == domain.GoalTaskDone || task.Status == domain.GoalTaskCancelled {
			continue
		}
		next := task
		if mapped {
			next.Status = status
		}
		next.Activity = oneLine(sess.Activity)
		if status == domain.GoalTaskFailed {
			if reason := oneLine(sess.Problem); reason != "" && next.Outcome == "" {
				next.Outcome = reason
			}
		}
		if next.Status == task.Status && next.Activity == task.Activity && next.Outcome == task.Outcome {
			continue
		}
		next.UpdatedAt = now
		g.Tasks[i] = next
		changed = true
	}
	if !changed {
		return g, false
	}
	g.SessionIDs = sessionIDs(g.Tasks)
	g = DeriveStatus(g)
	g.UpdatedAt = now
	return g, true
}

// ClaimSession attaches sess to the single unsettled branch of agent that
// does not yet have a session, then applies the session. Ambiguous matches
// are left unchanged so two in-flight branches are not crossed.
func ClaimSession(g domain.Goal, agent domain.AgentID, sess domain.Session, now time.Time) (domain.Goal, bool) {
	if updated, ok := ApplySession(g, sess, now); ok {
		return updated, true
	}
	if sess.ID == "" || agent == "" || UserArchived(g) {
		return g, false
	}
	index := -1
	for i, task := range g.Tasks {
		if task.AgentID != agent || task.SessionID != "" || task.Status.Settled() {
			continue
		}
		if index >= 0 {
			return g, false
		}
		index = i
	}
	if index < 0 {
		return g, false
	}
	g.Tasks = cloneTasks(g.Tasks)
	g.Tasks[index].SessionID = sess.ID
	g.Tasks[index].UpdatedAt = utc(now)
	g.SessionIDs = sessionIDs(g.Tasks)
	if updated, ok := ApplySession(g, sess, now); ok {
		return updated, true
	}
	g = DeriveStatus(g)
	g.UpdatedAt = utc(now)
	return g, true
}

// RecentRequests returns the last n requests, oldest first.
func RecentRequests(reqs []domain.GoalRequest, n int) []domain.GoalRequest {
	if n <= 0 || len(reqs) == 0 {
		return nil
	}
	if len(reqs) > n {
		reqs = reqs[len(reqs)-n:]
	}
	return cloneRequests(reqs)
}

func mergeTask(prev, next domain.GoalTask, now time.Time) domain.GoalTask {
	if title := strings.TrimSpace(next.Title); title != "" {
		prev.Title = limit(title, maxTitleRunes)
	}
	settled := next.Status.Settled()
	if next.Status != "" {
		prev.Status = next.Status
	}
	if next.Activity != "" || settled {
		prev.Activity = oneLine(next.Activity)
	}
	if outcome := strings.TrimSpace(next.Outcome); outcome != "" {
		prev.Outcome = limit(outcome, maxOutcomeRunes)
	}
	if next.ParentID != "" {
		prev.ParentID = next.ParentID
	}
	if next.DependsOn != nil {
		prev.DependsOn = append([]domain.GoalTaskID(nil), next.DependsOn...)
	}
	if next.Artifacts != nil {
		prev.Artifacts = append([]string(nil), next.Artifacts...)
	}
	if next.AgentID != "" {
		prev.AgentID = next.AgentID
	}
	if next.SessionID != "" {
		prev.SessionID = next.SessionID
	}
	if next.Branch != "" {
		prev.Branch = next.Branch
	}
	if next.DispatchKey != "" {
		prev.DispatchKey = next.DispatchKey
	}
	if next.Attempt != 0 {
		prev.Attempt = next.Attempt
	}
	if next.Receipt != "" {
		prev.Receipt = next.Receipt
	}
	prev.UpdatedAt = now
	if prev.CreatedAt.IsZero() {
		prev.CreatedAt = now
	}
	return prev
}

func validateLinks(existing []domain.GoalTask, task domain.GoalTask) error {
	if task.ParentID == task.ID {
		return fmt.Errorf("%w: a branch cannot parent itself", ErrInvalid)
	}
	if task.ParentID != "" && !hasTask(existing, task.ParentID) {
		return fmt.Errorf("%w: parent branch %s was not found", ErrInvalid, task.ParentID)
	}
	// Dependencies, including cycles, are the graph validator's job.
	// existing is the goal's other branches; the candidate replaces its snapshot.
	return ValidateGraph(existing, task)
}

func hasTask(tasks []domain.GoalTask, id domain.GoalTaskID) bool {
	for _, task := range tasks {
		if task.ID == id {
			return true
		}
	}
	return false
}

func without(tasks []domain.GoalTask, index int) []domain.GoalTask {
	out := make([]domain.GoalTask, 0, len(tasks)-1)
	out = append(out, tasks[:index]...)
	out = append(out, tasks[index+1:]...)
	return out
}

func sessionIDs(tasks []domain.GoalTask) []domain.SessionID {
	var ids []domain.SessionID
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

func unionSessions(base, extra []domain.SessionID) []domain.SessionID {
	seen := map[domain.SessionID]bool{}
	for _, id := range base {
		seen[id] = true
	}
	for _, id := range extra {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		base = append(base, id)
	}
	return base
}

func unionTriggers(base, extra []domain.TriggerID) []domain.TriggerID {
	seen := map[domain.TriggerID]bool{}
	for _, id := range base {
		seen[id] = true
	}
	for _, id := range extra {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		base = append(base, id)
	}
	return base
}

func cloneTasks(tasks []domain.GoalTask) []domain.GoalTask {
	if tasks == nil {
		return []domain.GoalTask{}
	}
	out := make([]domain.GoalTask, len(tasks))
	for i, task := range tasks {
		task.DependsOn = append([]domain.GoalTaskID(nil), task.DependsOn...)
		task.Artifacts = append([]string(nil), task.Artifacts...)
		out[i] = task
	}
	return out
}

func cloneRequests(reqs []domain.GoalRequest) []domain.GoalRequest {
	if reqs == nil {
		return []domain.GoalRequest{}
	}
	return append([]domain.GoalRequest(nil), reqs...)
}

func oneLine(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = strings.TrimSpace(text[:i])
	}
	return limit(text, maxActivityRune)
}

func limit(text string, maxRunes int) string {
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	return string(runes[:maxRunes]) + "…"
}

func utc(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}
