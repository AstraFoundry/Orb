package domain

import "time"

// SessionID is Orb's own stable identifier for a session on a mounted agent.
// It survives restarts; RemoteID is the agent's ACP session id.
type SessionID string

// SessionStatus is where a session stands, from the user's point of view.
type SessionStatus string

const (
	// SessionStarting is spawning the agent or creating the ACP session.
	SessionStarting SessionStatus = "starting"
	// SessionWorking has a prompt turn in flight.
	SessionWorking SessionStatus = "working"
	// SessionWaiting is blocked on the user: a permission request is open.
	SessionWaiting SessionStatus = "waiting"
	// SessionWaitingExternal is waiting for CI, a review, or a deployment.
	SessionWaitingExternal SessionStatus = "waiting-external"
	// SessionIdle finished its last turn and accepts a follow-up.
	SessionIdle SessionStatus = "idle"
	// SessionFailed ended with an error; Problem says why.
	SessionFailed SessionStatus = "failed"
	// SessionClosed was closed by the user or Orb; it stays in history.
	SessionClosed SessionStatus = "closed"
)

// Live reports whether the session is doing or waiting on something.
func (s SessionStatus) Live() bool {
	return s == SessionStarting || s == SessionWorking || s == SessionWaiting || s == SessionWaitingExternal
}

// Session is one conversation Orb holds with a mounted agent.
type Session struct {
	ID       SessionID
	AgentID  AgentID
	RemoteID string // ACP sessionId
	// Title is short and names the task ("Fix the flaky upload test").
	Title          string
	Cwd            string
	WorktreePath   string
	WorktreeBranch string
	// Status and, when failed, Problem.
	Status  SessionStatus
	Problem string
	// Summary is Orb's one-line account of the latest outcome, written when a
	// turn ends ("Tests pass; 3 files changed").
	Summary string
	// Activity is what the agent is doing right now, while a turn runs: the
	// title of its latest tool call in flight ("Edit ui/settings.go") or its
	// plan step in progress. Empty between turns.
	Activity string
	// StopReason of the last finished turn (ACP: end_turn, cancelled, refusal, max_tokens …).
	StopReason string
	// Pending is the open permission request, if Status is Waiting.
	Pending *PermissionRequest
	// Plan is the agent's latest plan, when it reports one.
	Plan []PlanStep
	// Unread counts timeline entries the user has not looked at.
	Unread    int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PlanStepStatus mirrors ACP plan entry statuses.
type PlanStepStatus string

const (
	PlanPending    PlanStepStatus = "pending"
	PlanInProgress PlanStepStatus = "in_progress"
	PlanCompleted  PlanStepStatus = "completed"
)

// PlanStep is one entry of an agent's plan.
type PlanStep struct {
	Text   string
	Status PlanStepStatus
}

// PermissionOptionKind mirrors ACP permission option kinds.
type PermissionOptionKind string

const (
	AllowOnce    PermissionOptionKind = "allow_once"
	AllowAlways  PermissionOptionKind = "allow_always"
	RejectOnce   PermissionOptionKind = "reject_once"
	RejectAlways PermissionOptionKind = "reject_always"
)

// PermissionOption is one answer the agent offers.
type PermissionOption struct {
	ID   string
	Name string
	Kind PermissionOptionKind
}

// PermissionRequest is an agent asking before it acts.
type PermissionRequest struct {
	ID string
	// Title says what the agent wants to do ("Run pnpm test").
	Title string
	// Kind is the ACP tool kind (execute, edit, delete, fetch …).
	Kind    string
	Detail  string // command line, path or URL, when there is one
	Options []PermissionOption
	At      time.Time
}

// EntryKind classifies a timeline entry of a session.
type EntryKind string

const (
	EntryUser       EntryKind = "user"       // a prompt sent to the agent (by the user or by Orb)
	EntryAgent      EntryKind = "agent"      // the agent's message text (Markdown)
	EntryThought    EntryKind = "thought"    // the agent's reasoning text
	EntryTool       EntryKind = "tool"       // a tool call and its latest state
	EntryPlan       EntryKind = "plan"       // a plan snapshot
	EntryPermission EntryKind = "permission" // a permission request and how it was answered
	EntryStatus     EntryKind = "status"     // turn ended, failed, cancelled
)

// ToolStatus mirrors ACP tool call statuses.
type ToolStatus string

const (
	ToolPending    ToolStatus = "pending"
	ToolInProgress ToolStatus = "in_progress"
	ToolCompleted  ToolStatus = "completed"
	ToolFailed     ToolStatus = "failed"
)

// ToolCall is a tool the agent runs, as reported over ACP.
type ToolCall struct {
	ID     string
	Title  string
	Kind   string // read, edit, delete, move, search, execute, think, fetch, other
	Status ToolStatus
	// Locations are file paths the call touches.
	Locations []string
	// Output is a short text excerpt of its result (terminal output, content).
	Output string
	// Diffs are file edits it made.
	Diffs []FileDiff
}

// FileDiff is an edit to one file.
type FileDiff struct {
	Path    string
	OldText string
	NewText string
}

// Entry is one item of a session's timeline. Streaming text chunks of the
// same kind are merged into the last entry, so a timeline reads as messages.
type Entry struct {
	Seq        int
	At         time.Time
	Kind       EntryKind
	Text       string
	Tool       *ToolCall
	Plan       []PlanStep
	Permission *PermissionRequest
	// Answer is the chosen option name for a permission entry, once answered.
	Answer string
	// By says who sent a user entry: "you" (typed into the session) or "orb".
	By string
}
