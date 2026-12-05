package application

import (
	"context"

	"orb.local/core/domain"
)

// Orb is the facade the native UI drives. Implementations are safe for
// concurrent use. Methods return quickly: long work runs in the background
// and shows up in State.
type Orb interface {
	// Snapshot returns the current state.
	Snapshot() State
	// Subscribe calls fn (on any goroutine) after the state changed. Changes
	// are coalesced; fn must not block. The returned func unsubscribes.
	Subscribe(fn func()) (unsubscribe func())
	// Levels returns the live meters; cheap enough to call every frame.
	Levels() Levels

	// Listen opens (true) or closes (false) the microphone of the duplex loop.
	Listen(on bool)
	// Interrupt stops Orb speaking and cancels the reply in flight, as if the
	// user talked over it.
	Interrupt()
	// Say sends typed text to Orb as a user turn.
	Say(text string)

	// OpenSession starts a session on a mounted agent.
	OpenSession(req OpenSession) (domain.SessionID, error)
	// Prompt sends a follow-up to a session, typed by the user.
	Prompt(id domain.SessionID, text string) error
	// Cancel stops the session's turn in flight.
	Cancel(id domain.SessionID) error
	// Close ends a session; it stays in history.
	Close(id domain.SessionID) error
	// Answer responds to a session's open permission request.
	Answer(id domain.SessionID, requestID, optionID string) error
	// Timeline returns a session's entries, oldest first.
	Timeline(id domain.SessionID) []domain.Entry
	// MarkRead clears a session's unread count.
	MarkRead(id domain.SessionID)

	// Act carries out a feed item's action.
	Act(item domain.FeedID, actionID string) error
	// Dismiss resolves a feed item without acting.
	Dismiss(item domain.FeedID)

	// EnableTrigger turns a trigger on or off; DeleteTrigger removes it.
	EnableTrigger(id domain.TriggerID, on bool) error
	DeleteTrigger(id domain.TriggerID) error
	// Learn starts learning a skill for a website URL or an app bundle path.
	Learn(target string) error
	// DeleteSkill removes a skill.
	DeleteSkill(id domain.SkillID) error
	// Forget removes a remembered fact.
	Forget(id domain.FactID) error

	// ProbeAgents (re)detects the local agents in the background.
	ProbeAgents()
	// EnableAgent offers (or withholds) an agent to Orb as a hand.
	EnableAgent(id domain.AgentID, on bool) error
	// ScanBorrowables reads other agents' configuration in the background.
	ScanBorrowables()
	// Borrow registers the given borrowables for Orb.
	Borrow(ids []string) error

	// UpdateSettings applies a change to the settings and persists them.
	UpdateSettings(change func(*Settings)) error
	// CompleteOnboarding records that first-run setup is done; Orb greets the user.
	CompleteOnboarding()
	// RequestMicrophone asks the OS for microphone permission.
	RequestMicrophone(ctx context.Context) error
}
