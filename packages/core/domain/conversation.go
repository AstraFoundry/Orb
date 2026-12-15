package domain

import "time"

// Speaker is who said a turn of Orb's own conversation.
type Speaker string

const (
	SpeakerUser Speaker = "user"
	SpeakerOrb  Speaker = "orb"
)

// TurnID identifies one turn of Orb's conversation with the user.
type TurnID string

// Turn is one utterance in Orb's conversation with the user.
type Turn struct {
	ID      TurnID
	Speaker Speaker
	// Text is the full text: the user's final transcript, or Orb's reply as
	// generated so far.
	Text string
	// Spoken is how many bytes of Text Orb has already said aloud. Captions
	// show the spoken part in ink and the rest faint; an interrupted turn
	// stops here.
	Spoken int
	// Done is set when the turn will not grow any more.
	Done bool
	// Interrupted is set when the user talked over Orb and it stopped.
	Interrupted bool
	// Typed is set when the user typed the turn instead of saying it.
	Typed bool
	// ResultTaskID links a delivered report to its task receipt, never to a name inferred from text.
	ResultTaskID string `json:",omitempty"`
	// Actions are what Orb did during this turn, shown as chips under it.
	Actions []TurnAction
	At      time.Time
}

// ActionKind classifies something Orb did on the user's behalf.
type ActionKind string

const (
	ActionOpenedSession      ActionKind = "opened-session"
	ActionPromptedSession    ActionKind = "prompted-session"
	ActionCancelledSession   ActionKind = "cancelled-session"
	ActionAnsweredPermission ActionKind = "answered-permission"
	ActionCreatedTrigger     ActionKind = "created-trigger"
	ActionRanSkill           ActionKind = "ran-skill"
	ActionLearnedSkill       ActionKind = "learned-skill"
	ActionRemembered         ActionKind = "remembered"
	ActionBorrowed           ActionKind = "borrowed"
	ActionLookedUp           ActionKind = "looked-up"
	// ActionReferenced marks a goal or post the turn talks about; Ref is
	// "goal:<id>" or "post:<id>". Home's right rail shows them as the
	// reply's board (ADR 027); captions draw no chip for them.
	ActionReferenced ActionKind = "referenced"
)

// TurnAction is one thing Orb did, with a reference to open it.
type TurnAction struct {
	Kind ActionKind
	// Label is short and specific ("Codex · fix the upload test").
	Label string
	// Ref is the ID of what it acted on: a SessionID, TriggerID or SkillID.
	Ref string
	// Pending is set while the action has not finished (a tool call in flight).
	Pending bool
	Failed  bool
}

// VoicePhase is what Orb's voice loop is doing now.
type VoicePhase string

const (
	// VoiceOff: the microphone is closed.
	VoiceOff VoicePhase = "off"
	// VoiceStarting: models and devices are coming up.
	VoiceStarting VoicePhase = "starting"
	// VoiceListening: the microphone is open and nobody is talking.
	VoiceListening VoicePhase = "listening"
	// VoiceHearing: the user is talking; a partial transcript grows.
	VoiceHearing VoicePhase = "hearing"
	// VoiceThinking: the user's turn ended; Orb is preparing its reply.
	VoiceThinking VoicePhase = "thinking"
	// VoiceSpeaking: Orb is talking. The user can talk over it.
	VoiceSpeaking VoicePhase = "speaking"
)

// Voice is the observable state of the duplex voice loop.
type Voice struct {
	Phase VoicePhase
	// Partial is the user's live, unfinished transcript while Phase is Hearing.
	Partial string
	// Problem is a user-facing reason when the loop cannot run (no microphone
	// permission, model missing).
	Problem string
}
