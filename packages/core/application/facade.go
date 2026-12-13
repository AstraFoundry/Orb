package application

import (
	"context"
	"encoding/json"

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
	// RemoveConnector drops an MCP server from Orb's config and deletes its
	// keychain secrets.
	RemoveConnector(id domain.ConnectorID) error

	// UpdateSettings applies a change to the settings and persists them.
	UpdateSettings(change func(*Settings)) error
	// CompleteOnboarding records that first-run setup is done; Orb greets the user.
	CompleteOnboarding()
	// SetPage tells Orb what the user has open and what it may do there
	// (ADR 013); the window calls it whenever the page changes. The tools
	// run in the window, through the host action "page.tool".
	SetPage(page domain.Page)

	// ConnectBrain checks a language model provider with the user's key
	// and, when it answers, stores the key in the Keychain and thinks with
	// it. The key never enters State. The error is short and user-facing.
	ConnectBrain(req BrainConnect) error
	// UseBrainSource thinks with a source from State.BrainSources: a saved
	// one, or one reused from Arion (its key is copied into Orb's Keychain).
	UseBrainSource(id string) error
	// SetBrainModel switches a connected source to another of its listed
	// models.
	SetBrainModel(sourceID, model string) error
	// PreviewVoice speaks a short sample in voice, without changing settings.
	PreviewVoice(voice string)

	// InstallSpeechModel installs Orb's speech recognition model in the
	// background, or retries a failed install: it reuses Arion's verified
	// copy when Arion is on this Mac, else downloads it. State.SpeechModel
	// reports progress. It does nothing once the model is ready.
	InstallSpeechModel()

	// ConnectSpeech checks a cloud ASR, TTS, or Realtime provider key, stores
	// it in the Keychain, and publishes the source. Keys never enter State.
	ConnectSpeech(req SpeechConnect) error
	// UseSpeechSource switches the active ASR, TTS, or Realtime source to one
	// listed in State. A shared source copies its key into this capability's
	// Keychain entry when chosen.
	UseSpeechSource(kind domain.ModelKind, id string) error
	// SelectSpeechModel switches a connected ASR, TTS, or Realtime source to
	// another model from its list.
	SelectSpeechModel(kind domain.ModelKind, sourceID, model string) error
	// InstallModel installs a downloadable on-device ASR or TTS model in the
	// background. Progress appears on the source in State.
	InstallModel(kind domain.ModelKind, id string) error

	// RequestMicrophone asks the OS for microphone permission.
	RequestMicrophone(ctx context.Context) error

	// Plugins (ADR 031). Each change to Orb itself lands in State.Changes.

	// InstallPlugin adds a plugin from a folder on this Mac or a git URL.
	// It is checked and stays off; turning it on asks for its permissions.
	InstallPlugin(source string) error
	// EnablePlugin turns a plugin on or off. Turning on a plugin whose
	// permissions were not granted posts the ask to the Feed and returns;
	// it goes live once the user allows it there.
	EnablePlugin(id domain.PluginID, on bool) error
	// ReloadPlugin reads a plugin from its folder again and swaps the new
	// generation in when it checks clean; the running one stays otherwise.
	ReloadPlugin(id domain.PluginID) error
	// RollbackPlugin makes an earlier generation live again.
	RollbackPlugin(id domain.PluginID, generation int) error
	// RemovePlugin turns a plugin off and moves its folder to the Trash.
	RemovePlugin(id domain.PluginID) error
	// ConfigurePlugin sets a plugin's settings; values are checked against
	// its schema and a bad one is refused whole.
	ConfigurePlugin(id domain.PluginID, values json.RawMessage) error
	// RunViewAction carries out an action of a plugin view or page tool
	// the user (or Orb, through a page tool) used. A toggle, select or field
	// adds {"value": …} to the action's arguments before calling.
	RunViewAction(id domain.PluginID, view string, action domain.ViewAction) error
	// CallViewAction is RunViewAction for a web entry's call over
	// orb-bridge/1: it also returns what a tool answered, as JSON (null for
	// the other kinds of action).
	CallViewAction(id domain.PluginID, view string, action domain.ViewAction) (json.RawMessage, error)
	// UndoChange reverts one change in State.Changes.
	UndoChange(id domain.ChangeID) error
}
