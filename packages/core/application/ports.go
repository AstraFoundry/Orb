package application

import (
	"context"
	"time"

	"orb.local/core/domain"
)

// The ports below are what the application needs from the outside world.
// apps/desktop/infrastructure implements them; tests use fakes. Backend
// implementers may refine these signatures, but the facade (facade.go) and
// State (state.go) are the UI contract and change only with the lead.

// AudioDuplex is the microphone and speaker as one device, with acoustic echo
// cancellation, so Orb can listen while it speaks (macOS voice processing I/O).
type AudioDuplex interface {
	// Start opens both directions. Captured frames are 16 kHz mono float32,
	// echo-cancelled, delivered in ~20 ms chunks.
	Start(ctx context.Context, onCapture func(pcm []float32)) error
	// Play queues 24 kHz mono float32 speech for output.
	Play(pcm []float32)
	// Flush drops queued, unplayed speech at once (barge-in).
	Flush()
	// Playing reports whether speech is still queued or sounding.
	Playing() bool
	Stop() error
	// Levels of the last ~20 ms of each direction.
	Levels() Levels
}

// Hearing turns the user's speech into text: voice activity, end-of-turn and
// streaming transcripts.
type Hearing interface {
	// Open starts a stream. Feed it captured audio; it emits events.
	Open(ctx context.Context, lang Language) (HearingStream, error)
}

// HearingStream is one continuous recognition stream.
type HearingStream interface {
	Feed(pcm []float32)
	// Events delivers speech start, partials and final transcripts.
	Events() <-chan HearingEvent
	Close() error
}

// HearingEventKind classifies a hearing event.
type HearingEventKind int

const (
	SpeechStarted   HearingEventKind = iota // voice activity began (barge-in signal)
	SpeechPartial                           // Text is the transcript so far
	SpeechFinal                             // the user's turn ended; Text is final
	SpeechAbandoned                         // activity ended without words (noise, cough)
	SpeechSustained                         // accumulated voice exceeded the short acknowledgement budget
)

// HearingEvent is one event of a hearing stream.
type HearingEvent struct {
	// ListenerSignal is an explicit provider decision on SpeechFinal only.
	// The legacy voice loop never guesses it from a transcript.
	ListenerSignal bool
	TracksSustain  bool // SpeechStarted promises a SpeechSustained event on continued speech
	Kind           HearingEventKind
	Text           string
	At             time.Time
}

// Speech turns Orb's reply into audio, streaming.
type Speech interface {
	// Speak synthesizes text; chunks arrive on the returned channel (24 kHz
	// mono float32) and the channel closes when done or when ctx is cancelled.
	Speak(ctx context.Context, text string, lang Language, voice string) (<-chan []float32, error)
}

// ChatMessage is one message for the brain.
type ChatMessage struct {
	Role       string // system, user, assistant, tool
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
}

// ToolSpec describes a tool the brain may call (JSON Schema parameters).
type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolCall is the brain asking for a tool.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // JSON
}

// BrainDelta is one streamed piece of the brain's reply.
type BrainDelta struct {
	Text      string     // text to say
	ToolCalls []ToolCall // complete tool calls, when the brain asks for them
	Done      bool
	Err       error
}

// Brain is the language model behind Orb.
type Brain interface {
	Stream(ctx context.Context, messages []ChatMessage, tools []ToolSpec) (<-chan BrainDelta, error)
	// Warm sends a tiny request so the next Stream reuses a live connection.
	Warm(ctx context.Context) error
	// Check reports whether this brain can take a turn.
	Check(ctx context.Context) Dependency
}

// AgentEventKind classifies an event from a mounted agent session.
type AgentEventKind int

const (
	AgentEntry      AgentEventKind = iota // a timeline entry appended or updated (Entry)
	AgentPermission                       // a permission request opened (Permission)
	AgentTurnEnded                        // the prompt turn finished (StopReason)
	AgentFailed                           // the session or process failed (Err)
	// AgentRenamed is a session_info_update title. Entry.Text is the new title.
	AgentRenamed
)

// AgentEvent is an update from a mounted agent session.
type AgentEvent struct {
	Session    domain.SessionID
	Kind       AgentEventKind
	Entry      domain.Entry
	Permission *domain.PermissionRequest
	StopReason string
	// Err's Error method is a short sentence when Kind is AgentFailed.
	Err error
}

// Agents mounts local coding agents over the Agent Client Protocol.
type Agents interface {
	// Known returns the agent catalog (built in plus user-added), unprobed.
	Known() []domain.Agent
	// Probe spawns an agent, initializes it and reports what it found.
	Probe(ctx context.Context, agent domain.Agent) domain.Agent
	// Start creates (or, with remoteID set, loads) an ACP session.
	Start(ctx context.Context, agent domain.Agent, id domain.SessionID, cwd, remoteID string) (remote string, err error)
	// Prompt sends a prompt turn; it returns once the turn is accepted, and
	// progress arrives as events.
	Prompt(ctx context.Context, id domain.SessionID, text string) error
	Cancel(id domain.SessionID) error
	Answer(id domain.SessionID, requestID, optionID string) error
	Close(id domain.SessionID) error
	Events() <-chan AgentEvent
}

// Store persists Orb's state between launches.
type Store interface {
	LoadSettings() (Settings, bool, error)
	SaveSettings(Settings) error
	Onboarded() bool
	SetOnboarded() error
	Sessions() ([]domain.Session, error)
	SaveSession(domain.Session) error
	Timeline(id domain.SessionID) ([]domain.Entry, error)
	AppendEntry(id domain.SessionID, e domain.Entry) error
	Conversation(limit int) ([]domain.Turn, error)
	SaveTurn(domain.Turn) error
	Feed() ([]domain.FeedItem, error)
	SaveFeedItem(domain.FeedItem) error
	Triggers() ([]domain.Trigger, error)
	SaveTrigger(domain.Trigger) error
	DeleteTrigger(domain.TriggerID) error
	Skills() ([]domain.Skill, error)
	SaveSkill(domain.Skill) error
	DeleteSkill(domain.SkillID) error
	Facts() ([]domain.Fact, error)
	SaveFact(domain.Fact) error
	DeleteFact(domain.FactID) error
	AgentPrefs() (map[domain.AgentID]bool, error)
	SaveAgentPref(domain.AgentID, bool) error
}

// Skills learns and runs app and web skills.
type Skills interface {
	// Learn explores a target and writes a skill definition; it may take a while.
	Learn(ctx context.Context, target string) (domain.Skill, error)
	// Run calls one command of a skill and returns its textual result.
	Run(ctx context.Context, skill domain.Skill, command string, args map[string]string) (string, error)
	// Load returns the skills on disk.
	Load() ([]domain.Skill, error)
}

// Borrowing reads other agents' configuration and registers it for Orb.
// Connectors are the MCP servers Orb itself can use, including ones inherited
// into its own config.
type Borrowing interface {
	Scan(ctx context.Context) ([]domain.Borrowable, error)
	Borrow(ctx context.Context, items []domain.Borrowable) error
	Connectors(ctx context.Context) ([]domain.Connector, error)
	RemoveConnector(ctx context.Context, id domain.ConnectorID) error
}

// Watcher observes URLs and paths for triggers.
type Watcher interface {
	// Fingerprint returns a content fingerprint and a short excerpt of a URL or path.
	Fingerprint(ctx context.Context, kind domain.TriggerKind, spec string) (fingerprint, excerpt string, err error)
}

// Notifier shows OS notifications for feed items while Orb is in the background.
type Notifier interface {
	Notify(item domain.FeedItem) error
}

// Checker is an optional port capability. A port that implements it reports
// its own readiness; health checks type-assert to this.
type Checker interface {
	Check(ctx context.Context) Dependency
}

// ReadyProbe is an optional port capability. A nil error means the dependency
// can be used; the error text is a short sentence for the user.
type ReadyProbe interface {
	Ready(ctx context.Context) error
}

// MicrophoneRequester is an optional AudioDuplex capability. The facade asks
// for it when the user grants microphone access.
type MicrophoneRequester interface {
	RequestMicrophone(ctx context.Context) error
}

// Warmer is an optional port capability. Start calls Warm in the background
// so the first listen does not wait on model load. Ports that do not
// implement it stay valid.
type Warmer interface {
	Warm(ctx context.Context) error
}

// SpeechModels installs Orb's speech recognition model in the background,
// reusing Arion's verified copy when there is one, and reports progress
// through App.SetSpeechModel.
type SpeechModels interface {
	Install()
}

// Brains connects language models (checking the key with one small request,
// then keeping it in the Keychain) and switches between the sources it
// publishes through App.SetBrainSources, Arion's reused ones included.
type Brains interface {
	Connect(ctx context.Context, req BrainConnect) error
	Use(ctx context.Context, id string) error
	SetModel(ctx context.Context, sourceID, model string) error
}

// Voices speaks a sample in a voice; it publishes the voices it has through
// App.SetVoices.
type Voices interface {
	Preview(voice string)
}

// SpeechSources manages local and cloud ASR, TTS, and Realtime sources and
// publishes them through App.SetSpeechSources.
type SpeechSources interface {
	Connect(ctx context.Context, req SpeechConnect) error
	Use(ctx context.Context, kind domain.ModelKind, id string) error
	SetModel(ctx context.Context, kind domain.ModelKind, sourceID, model string) error
	Install(kind domain.ModelKind, id string) error
}
