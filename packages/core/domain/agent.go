// Package domain holds Orb's business vocabulary: the agents Orb mounts, the
// sessions it drives on them, its own conversation, the feed it pushes, the
// triggers and skills it keeps, and what it borrows from other agents.
// It has no dependencies outside the standard library.
package domain

import "time"

// AgentID names a mountable local agent, such as "claude", "codex" or "cursor".
type AgentID string

// AgentAvailability says whether an agent can take a session now.
type AgentAvailability string

const (
	// AgentUnknown has not been probed yet.
	AgentUnknown AgentAvailability = "unknown"
	// AgentProbing is being spawned and initialized.
	AgentProbing AgentAvailability = "probing"
	// AgentReady answered ACP initialize and can open sessions.
	AgentReady AgentAvailability = "ready"
	// AgentNeedsAuth answered but requires the user to sign in first.
	AgentNeedsAuth AgentAvailability = "needs-auth"
	// AgentMissing is not installed (its command is not on PATH).
	AgentMissing AgentAvailability = "missing"
	// AgentBroken is installed but failed to initialize.
	AgentBroken AgentAvailability = "broken"
)

// Agent is a local coding agent that speaks the Agent Client Protocol.
type Agent struct {
	ID      AgentID
	Name    string   // product name shown to the user: "Claude Code", "Codex"
	Command []string // argv that starts its ACP server over stdio
	Version string   // reported by initialize, when it reports one
	// Availability is the outcome of the last probe.
	Availability AgentAvailability
	// Problem is a short, user-facing reason when Availability is NeedsAuth or Broken.
	Problem string
	// Enabled agents are offered to Orb's brain as hands; the user can turn one off.
	Enabled bool
	// CanLoadSession is true when the agent advertises session/load (resume after restart).
	CanLoadSession bool
	// Modes and Models the agent exposes through ACP, if any.
	Modes  []string
	Models []string
	// ProbedAt is when Availability was last measured.
	ProbedAt time.Time
}
