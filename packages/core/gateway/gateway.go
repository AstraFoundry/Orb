// Package gateway is Orb's Agent Gateway: one protocol-neutral BackendPort
// for every agent Orb mounts (ACP first, A2A and native adapters beside it),
// following qwen-audio-agent's BackendPort (server/src/backend/backend-port.mjs)
// extended to many agents and named sessions.
package gateway

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Protocol is how an agent is reached.
type Protocol string

const (
	ACP    Protocol = "acp"
	A2A    Protocol = "a2a"
	Native Protocol = "native"
)

// Capabilities an agent declares; callers never infer support from errors.
type Capabilities struct {
	LoadSession   bool
	ResumeSession bool
	ListSessions  bool
	WorkUpdates   bool // steer a running turn
	Delegation    bool // coordinator can start project sessions
	Images        bool
	Modes         []string
	Models        []string
}

// Availability is an agent's readiness.
type Availability string

const (
	Ready     Availability = "ready"
	NeedsAuth Availability = "needs-auth"
	Missing   Availability = "missing"
	Broken    Availability = "broken"
	Probing   Availability = "probing"
)

// Descriptor is an agent in the catalog.
type Descriptor struct {
	ID           string // "claude", "codex", "cursor", "remote:research"
	Name         string // product name
	Protocol     Protocol
	Version      string
	Availability Availability
	Problem      string // plain sentence for NeedsAuth/Broken
	Capabilities Capabilities
	ProbedAt     time.Time
}

// Work is one unit submitted to an agent.
type Work struct {
	TaskID      string
	Owner       string // trusted owner scope for session reuse
	SessionID   string // Orb session to continue; "" starts one
	Instruction string
	Cwd         string
	// BranchID ties an isolated project session to one goal branch. The
	// caller reserves NewSessionID in the goal before opening a fresh session.
	GoalID       string // Surface target for an admitted goal branch.
	BranchID     string
	NewSessionID string
	Model        string // exact provider model ID for a goal branch
	// ReadOnly keeps new ACP project sessions in the shared checkout.
	ReadOnly bool
	// Conversation is bounded reference dialogue, never new work.
	Conversation string
	Images       [][]byte
	// Continuation is adapter-private context from an earlier outcome.
	Continuation []byte
}

// Outcome is the end of one submitted turn.
type Outcome struct {
	SessionID    string
	StopReason   string // end_turn, cancelled, refusal, max_tokens …
	Text         string
	Artifacts    []string
	Continuation []byte // nil keeps the prior one
}

// EventKind classifies normalized agent events.
type EventKind string

const (
	EvSession            EventKind = "session"             // an execution target is ready for controls
	EvDelegated          EventKind = "delegated"           // coordinator lease released while project work runs
	EvFinalizing         EventKind = "finalizing"          // synthesizing results
	EvPermissionResolved EventKind = "permission-resolved" // a pending request was settled by the backend
	EvInputResolved      EventKind = "input-resolved"
	EvText               EventKind = "text"    // accumulated message text
	EvThought            EventKind = "thought" // a thinking signal (no content shown to users)
	EvTool               EventKind = "tool"    // tool call and its state
	EvPlan               EventKind = "plan"
	EvPermission         EventKind = "permission" // authorization requested
	EvInput              EventKind = "input"      // information requested
	EvRenamed            EventKind = "renamed"
	EvTurnEnded          EventKind = "turn-ended"
	EvFailed             EventKind = "failed"
)

// Event is a normalized update from an agent session.
type Event struct {
	Agent     string
	SessionID string
	TaskID    string
	Kind      EventKind
	Text      string
	ToolID    string
	ToolTitle string
	ToolKind  string
	ToolState string // pending, in_progress, completed, failed
	// Diffs are edits the adapter reported for this tool call. Empty means
	// the adapter did not report any; callers must not invent them.
	Diffs     []FileDiff
	Plan      []PlanStep
	RequestID string
	Options   []Option
	Err       string
	At        time.Time
}

// FileDiff is one file edit an adapter reported on a tool call.
type FileDiff struct {
	Path    string
	OldText string
	NewText string
}

// PlanStep is one step of an agent's plan.
type PlanStep struct{ Text, Status string }

// Option is one answer to a permission request.
type Option struct{ ID, Name, Kind string }

// Port is one mounted agent. Every adapter implements all methods and
// rejects unsupported ones explicitly.
type Port interface {
	Describe() Descriptor
	Start(ctx context.Context) error
	Health(ctx context.Context) Descriptor
	Submit(ctx context.Context, w Work) (Outcome, error) // runs one turn to its end
	Update(ctx context.Context, sessionID, instruction string) error
	Cancel(ctx context.Context, sessionID string) error
	RespondAuthorization(ctx context.Context, sessionID, requestID, optionID string) error
	RespondInput(ctx context.Context, sessionID, requestID, answer string) error
	Sessions(ctx context.Context) ([]SessionInfo, error)
	Subscribe(fn func(Event)) (unsubscribe func())
	Close() error
}

// SessionInfo is a session the agent knows about.
type SessionInfo struct {
	ID, RemoteID, Title, Cwd string
	WorktreePath             string
	WorktreeBranch           string
	UpdatedAt                time.Time
}

// EndTurn is the event that closes one submitted turn. A cancelled context
// is a stop reason, not a failure. Any other error is EvFailed with a short
// sentence and no stack trace.
func EndTurn(stop string, err error) Event {
	if err != nil && !errors.Is(err, context.Canceled) {
		return Event{Kind: EvFailed, Err: FailureText(err.Error())}
	}
	if errors.Is(err, context.Canceled) {
		stop = "cancelled"
	}
	return Event{Kind: EvTurnEnded, Text: StopText(stop)}
}

// StopText is the timeline phrase for a finished turn.
func StopText(stop string) string {
	stop = strings.TrimSpace(stop)
	switch stop {
	case "", "end_turn":
		return "end_turn"
	case "canceled", "cancelled":
		return "cancelled"
	default:
		if text := SafeDetail(stop, 80); text != "" {
			return text
		}
		return "end_turn"
	}
}

// FailureText keeps a failure as one short sentence. A stack trace becomes
// a plain sentence instead of the first frame.
func FailureText(msg string) string {
	msg = strings.TrimSpace(msg)
	if i := strings.IndexAny(msg, "\r\n"); i >= 0 {
		msg = strings.TrimSpace(msg[:i])
	}
	if msg == "" || strings.HasPrefix(msg, "goroutine ") || strings.Contains(msg, ".go:") {
		return "The agent stopped before it finished."
	}
	msg = SafeDetail(msg, 180)
	if msg == "" {
		return "The agent stopped before it finished."
	}
	return msg
}

// Gateway is the catalog and router over all ports.
type Gateway interface {
	Agents() []Descriptor
	Probe(ctx context.Context) []Descriptor
	Port(agentID string) (Port, bool)
	Subscribe(fn func(Event)) (unsubscribe func())
}
