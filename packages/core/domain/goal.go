package domain

import "time"

type GoalID string
type GoalStatus string

const (
	GoalActive          GoalStatus = "active"
	GoalNeedsYou        GoalStatus = "needs-you"
	GoalWaitingExternal GoalStatus = "waiting-external"
	GoalCompleted       GoalStatus = "completed"
	GoalArchived        GoalStatus = "archived"
)

// EvidenceRef identifies an inclusive range in a session timeline.
type EvidenceRef struct {
	GoalID     GoalID    `json:"goalId,omitempty"`
	SessionID  SessionID `json:"sessionId"`
	EntryStart int       `json:"entryStart"`
	EntryEnd   int       `json:"entryEnd"`
	FilePaths  []string  `json:"filePaths,omitempty"`
}

// Goal is an outcome Orb works toward on the user's behalf. Only Orb's
// superagent opens a goal: it folds related user requests into one goal
// (Requests), splits the work into branch tasks (Tasks) and assigns each to a
// mounted agent. The user talks to Orb about the goal, never to the agents
// behind its tasks.
type Goal struct {
	ID             GoalID
	Title          string
	Brief          string
	Status         GoalStatus
	StatusDetail   string
	Requests       []GoalRequest
	Tasks          []GoalTask
	SessionIDs     []SessionID
	TriggerIDs     []TriggerID
	WorktreePath   string
	WorktreeBranch string
	Corrections    []string
	// ProjectID, Project and Tags are how the goal is filed: the project it
	// belongs to (by ID and name) and its topic tags, from the project
	// registry. Empty until filed.
	ProjectID ProjectID
	Project   string
	Tags      []string
	Muted     bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// GoalRequest is one user request the superagent attributed to a goal.
type GoalRequest struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
	// TaskID is the runtime task that carried the request, if any.
	TaskID string `json:"taskId,omitempty"`
	// Conversation is where the user asked: "goal:<id>" or "post:<id>" for
	// a comment, else the voice or chat conversation.
	Conversation string `json:"conversation,omitempty"`
}

type GoalTaskID string
type GoalTaskStatus string

const (
	GoalTaskQueued          GoalTaskStatus = "queued"
	GoalTaskRunning         GoalTaskStatus = "running"
	GoalTaskNeedsYou        GoalTaskStatus = "needs-you"
	GoalTaskWaitingExternal GoalTaskStatus = "waiting-external"
	GoalTaskDone            GoalTaskStatus = "done"
	GoalTaskFailed          GoalTaskStatus = "failed"
	GoalTaskCancelled       GoalTaskStatus = "cancelled"
)

// Settled reports whether a task reached an end state.
func (s GoalTaskStatus) Settled() bool {
	return s == GoalTaskDone || s == GoalTaskFailed || s == GoalTaskCancelled
}

// GoalTask is a branch of a goal: one piece of the work the superagent split
// off and assigned. A branch may itself branch (ParentID). The executor
// fields record who carries the task out; they are Orb's bookkeeping, and the
// UI never offers the user to act on them.
type GoalTask struct {
	ID       GoalTaskID     `json:"id"`
	GoalID   GoalID         `json:"goalId"`
	ParentID GoalTaskID     `json:"parentId,omitempty"`
	Title    string         `json:"title"`
	Status   GoalTaskStatus `json:"status"`
	// Activity is one line on what the task is doing now.
	Activity string `json:"activity,omitempty"`
	// Outcome is the verified result once the task settled, or why it failed.
	Outcome   string       `json:"outcome,omitempty"`
	DependsOn []GoalTaskID `json:"dependsOn,omitempty"`
	Artifacts []string     `json:"artifacts,omitempty"`
	AgentID   AgentID      `json:"agentId,omitempty"`
	SessionID SessionID    `json:"sessionId,omitempty"`
	Model     string       `json:"model,omitempty"`
	// Branch is the git branch the task works on, when it has its own.
	Branch string `json:"branch,omitempty"`
	// DispatchKey fingerprints the assignment of the latest attempt: the
	// agent and the normalized instruction. Asking for the same assignment
	// again replays the stored result instead of submitting it twice.
	DispatchKey string `json:"dispatchKey,omitempty"`
	// Attempt counts submissions of this branch to an agent. It fences a
	// late result of an older attempt from overwriting a newer one.
	Attempt int `json:"attempt,omitempty"`
	// Receipt is the runtime task that carries the latest attempt. A running
	// branch whose receipt is no longer live was interrupted.
	Receipt   string    `json:"receipt,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// GoalStatusOf derives a goal's status from its branch tasks: a task waiting
// on the user, or a failed task nothing is retrying, needs the user; any
// queued or running task keeps the goal active; tasks waiting only on CI,
// reviews or deploys leave it waiting externally; all settled with one done
// completes it; all cancelled archives it. A goal without tasks yet is active.
func GoalStatusOf(tasks []GoalTask) GoalStatus {
	var running, external, failed, done bool
	for _, t := range tasks {
		switch t.Status {
		case GoalTaskNeedsYou:
			return GoalNeedsYou
		case GoalTaskQueued, GoalTaskRunning:
			running = true
		case GoalTaskWaitingExternal:
			external = true
		case GoalTaskFailed:
			failed = true
		case GoalTaskDone:
			done = true
		}
	}
	switch {
	case running || len(tasks) == 0:
		return GoalActive
	case failed:
		return GoalNeedsYou
	case external:
		return GoalWaitingExternal
	case done:
		return GoalCompleted
	}
	// Every task was cancelled: the goal was dropped.
	return GoalArchived
}
