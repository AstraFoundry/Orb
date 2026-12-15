// Package task is Orb's task model: a Task is a delivery receipt for work the
// user asked for, not a mirror of an agent's internal graph (aligned with
// qwen-audio-agent's TaskManager, docs/architecture/deep-dive.md §5).
//
//	queued → running → (delegated → finalizing →) completed | failed
//	   └────────────→ cancelling → cancelled
package task

import (
	"context"
	"time"
)

// ID identifies a task.
type ID string

// State is a task's lifecycle state.
type State string

const (
	Queued     State = "queued"
	Running    State = "running"
	Delegated  State = "delegated"
	Finalizing State = "finalizing"
	Cancelling State = "cancelling"
	Completed  State = "completed"
	Failed     State = "failed"
	Cancelled  State = "cancelled"
)

// Terminal reports whether the state is final.
func (s State) Terminal() bool { return s == Completed || s == Failed || s == Cancelled }

// Origin says who asked: the voice frontend, a typed turn, a trigger, a monitor.
type Origin string

const (
	FromVoice   Origin = "voice"
	FromTyped   Origin = "typed"
	FromTrigger Origin = "trigger"
	FromMonitor Origin = "monitor"
	FromClient  Origin = "client" // a UI command, e.g. the New task dialog
)

// Permission is a pending authorization a task waits on.
type Permission struct {
	ID        string // short, model- and card-facing
	SessionID string `json:",omitempty"`
	Title     string
	Detail    string // command, path or URL, secrets redacted
	// Kind is the ACP tool kind (read, search, fetch, execute, …).
	Kind  string
	Agent string // agent product name
	At    time.Time
}

// Grant is the user's answer to a permission.
type Grant string

const (
	GrantOnce   Grant = "once"   // allow only this request
	GrantTask   Grant = "task"   // allow this task and its later operations
	GrantAlways Grant = "always" // allow across tasks for this runtime session
	GrantReject Grant = "reject" // reject this operation
)

// InputRequest is an agent asking the user for information or a choice.
type InputRequest struct {
	ID        string
	SessionID string `json:",omitempty"`
	Question  string
	Options   []string
	At        time.Time
}

// Artifact is a deliverable a task produced.
type Artifact struct {
	Kind string // file, image, link, text
	Name string
	Ref  string // path or URL
}

// Task is the public record.
type Task struct {
	ID        ID
	Objective string // the self-contained instruction, not raw ASR
	// Request is the user's own words when the objective wraps them, as
	// for a comment on a goal; goals record it instead of the objective.
	Request        string `json:",omitempty"`
	Origin         Origin
	Owner          string
	ConversationID string // originating runtime conversation for permissions and delivery
	State          State
	// Activity is the latest user-safe progress line ("Editing ui/settings.go").
	Activity   string
	Agents     []string // agents working on it, by ID
	Sessions   []string // Orb session IDs it runs in
	Permission *Permission
	Input      *InputRequest
	Result     string // final answer text (Markdown)
	Artifacts  []Artifact
	Error      string // plain sentence when failed
	// Notified is set once the result was delivered; Heard once playback confirmed it.
	Notified  bool
	Heard     bool
	CreatedAt time.Time
	UpdatedAt time.Time
	// Joined is set only on the Task Submit returns when this call attached
	// to an in-flight task. It is not stored.
	Joined bool `json:"-"`
	// Audiences are conversation ids that should receive this receipt.
	// List and Get fill them from process memory. They are not stored.
	Audiences []string `json:"-"`
}

// Event is a change to a task.
type Event struct {
	Task      Task
	Kind      string // created, state, activity, permission, input, result
	SessionID string // the session that changed, when the event came from a target
	// Grant is set when this event settles a permission.
	Grant                Grant
	ResolvedPermissionID string
}

// Manager is the single authority on task state.
type Manager interface {
	Submit(ctx context.Context, objective string, origin Origin, opts SubmitOptions) (Task, error)
	Get(id ID) (Task, bool)
	List() []Task
	Update(ctx context.Context, id ID, instruction string) error
	Cancel(ctx context.Context, id ID) error
	RespondPermission(ctx context.Context, id ID, permissionID string, g Grant) error
	RespondInput(ctx context.Context, id ID, inputID, answer string) error
	MarkHeard(id ID)
	Subscribe(fn func(Event)) (unsubscribe func())
}

// SubmitOptions carry trusted runtime hints, never model-controlled fields.
type SubmitOptions struct {
	Owner          string
	ConversationID string // trusted runtime conversation scope
	// Agent pins the work to one agent ("" lets the Main Agent decide).
	Agent string
	// RequiredWorker constrains a planned assignment to a ready product
	// name or ID. "any" requires an independent worker without pinning
	// its identity. Unlike Agent this never bypasses Main Agent planning.
	RequiredWorker string
	Cwd            string
	// Conversation is a bounded user/assistant text snapshot at admission.
	Conversation string
	// Request is the user's own words when the objective wraps them.
	Request string
}
