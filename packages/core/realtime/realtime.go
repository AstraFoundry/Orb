// Package realtime is Orb's voice layer, decoupled from the Main Agent. A
// Provider opens a session that takes audio (and images) in and gives
// transcripts, speech and tool calls out: either a cascade (streaming ASR +
// fast LLM + streaming TTS) or a native realtime model (OpenAI Realtime, Qwen
// Omni/Audio Realtime, Gemini Live). Aligned with qwen-audio-agent's Realtime
// Provider contract (docs/voice-frontends/custom-provider.md) and its
// frontend tool contract (docs/architecture/deep-dive.md §3).
//
// Orb differs from that project where the Main Agent sits between voice and
// the agent gateway. spawn_thinking submits one self-contained objective to
// task.Manager. An explicit worker requirement constrains Main Agent planning
// without granting access to a session or changing the execution policy. Activity is observability and is not spoken (deep-dive §6).
// Permission questions, input requests, and final results wait for a safe
// window (voice/announcement/announcement-window.mjs). A voice session marks a
// result heard only on a host playback receipt. A text-only session has no
// playback, so a completed announcement is heard once and an interrupted one
// is dropped for that session (qwen-audio-agent realtime-presentation-runtime:
// a non-voice client confirms on response completion). Optional tools are
// supplied by the daemon and stay out of the fixed prompt.
package realtime

import (
	"context"
	"time"
)

// Core frontend tools: the only tools the fixed voice prompt may name.
const (
	ToolSpawnThinking     = "spawn_thinking" // hand a self-contained objective to the Main Agent
	ToolUpdateTask        = "update_agent_task"
	ToolTaskStatus        = "get_agent_task_status"
	ToolCancelTask        = "cancel_agent_task"
	ToolRespondPermission = "respond_permission"
	ToolCurrentTime       = "get_current_time"
	ToolRest              = "rest"      // stop listening and speaking
	ToolWake              = "wake"      // start listening and speaking
	ToolPostNote          = "post_note" // short stage line, full text in Home history
)

// Capabilities a provider declares (qwen-audio-agent's provider flags).
type Capabilities struct {
	// Time to wait for a slow recognizer while playback is ducked.
	PartialGrace            time.Duration
	ConcurrentVoicePlayback bool // full duplex: speaks while work runs, model decides replies
	InterruptionPlaysOut    bool // provider cancels its response on speech onset
	TextReplacesResponse    bool // SendText atomically cancels the prior response and takes its reference
	AutomaticToolResponses  bool
	ContextOnlyItems        bool // can inject silent context
	Images                  bool
	InputSampleRate         int
	OutputSampleRate        int
}

// WindowPreview is local to a conversation. It is never a model tool.
// Only the completion following this exact desktop receipt may use it.
type WindowPreview func(ctx context.Context, responseID, callID string) []byte

// Config opens a session.
type Config struct {
	// ScreenOff enables setup routing when screen tools are absent by choice.
	ScreenOff bool `json:"-"`
	// PrimeDesktop permits the cascade to ask for a current view before
	// inference. The desktop independently checks its live sharing lease.
	PrimeDesktop bool `json:"-"`
	// PauseDesktop ends existing control without a model tool or a display read.
	// It reports whether a session was active, or an unconfirmed result.
	PauseDesktop  func(context.Context) (bool, error) `json:"-"`
	WindowPreview WindowPreview                       `json:"-"`
	// RuntimeArbitration lets a cascade defer the decision to start a
	// reply until the runtime has checked actual playback and input state.
	RuntimeArbitration bool `json:"-"`
	Language           string
	Voice              string
	Instructions       string // the fixed voice prompt plus user personalization
	Tools              []Tool
	// Hands are available product names for disambiguating speech.
	Hands []string
	// TextOnly opens a session for typed turns without microphone capture,
	// speech recognition, or speech synthesis.
	TextOnly bool
}

// SelectsContext keeps Cascade and the Runtime on one selection contract
// even for a session with only local memory or window control.
func (c Config) SelectsContext() bool {
	if c.ScreenOff {
		return true
	}
	for _, tool := range c.Tools {
		if tool.Name == "computer_step" || tool.Name == AnnotateScreen || tool.Name == "memory" || tool.Name == "recall_evidence" {
			return true
		}
	}
	return false
}

// Tool is a frontend tool; Parameters is a JSON Schema.
type Tool struct {
	Name, Description string
	Parameters        map[string]any
}

// EventKind classifies session events.
type EventKind string

const (
	SpeechStarted     EventKind = "speech.started"   // user began talking (barge-in signal)
	SpeechSustained   EventKind = "speech.sustained" // provider → runtime only
	SpeechStopped     EventKind = "speech.stopped"
	TranscriptPartial EventKind = "transcript.partial"
	TranscriptFinal   EventKind = "transcript.final"
	ResponseStarted   EventKind = "response.started"
	ResponseProgress  EventKind = "response.progress" // temporary caption, replaced by the answer
	ResponseText      EventKind = "response.text"     // text of what is being said
	ResponseAudio     EventKind = "response.audio"    // PCM16 at OutputSampleRate
	ResponseDone      EventKind = "response.done"
	ToolCall          EventKind = "tool.call"
	Error             EventKind = "error"
	PlaybackFlush     EventKind = "playback.flush"   // runtime → host, discard queued PCM
	PlaybackDuck      EventKind = "playback.duck"    // runtime → host, lower playback during a provisional barge-in
	PlaybackUnduck    EventKind = "playback.unduck"  // runtime → host, restore playback after a carried response
	DeliveryChanged   EventKind = "delivery.changed" // runtime delivery state transition
)

// Event is one session event. On SpeechStarted, sessions supporting
// InterruptResponse supply the ID that was active at onset, if any.
type Event struct {
	// Correction is optional model feedback on a completed turn, never a command.
	Correction    *bool     `json:"-"`
	TracksSustain bool      // speech onset includes a subsequent voiced-duration signal
	accept        chan bool // internal one-shot reply for PendingTranscript
	Kind          EventKind
	ResponseID    string
	DeliveryID    string
	Delivery      *Delivery
	// Abandoned is set on SpeechStopped when no model response will follow.
	Abandoned bool
	// AwaitingToolResponse keeps a foreground turn open after a native model
	// ends a tool-call response and will begin another response after its results.
	AwaitingToolResponse bool
	// Cascade marks a completed clarification while speech may still
	// be playing. An overlapping answer belongs to the next user turn.
	AwaitingClarification bool `json:"-"`
	// SelectedMode binds Cascade's private context selection to a tool
	// event. Provider arguments and wire clients cannot supply it.
	SelectedMode    string             `json:"-"`
	Constraints     DesktopConstraints `json:"-"`
	Text            string
	Audio           []byte
	CallID          string
	Tool            string
	Arguments       string              // JSON
	FailureStage    string              `json:"-"` // local error category only, never provider text
	ExpectedSurface uint32              `json:"-"`
	Observation     *DesktopObservation `json:"-"`
	ExpectedApp     string              `json:"-"` // Constraint on a conversational follow-up, not model input.
	ContinueApp     bool                `json:"-"` // Follow verified activation with a fresh, app-bound observation.
	RequestedApp    string              `json:"-"` // Cascade-only selection bound to this request, never a tool argument
	PriorInk        string              `json:"-"` // session-bound target selected outside provider arguments
	TranslateInk    bool                `json:"-"` // animate confirmed object displacements
	RetireInk       string              `json:"-"` // additional layer withdrawn with a correction
	InkBase         string              `json:"-"` // require an existing display layer for an addition
	InkPreview      bool                `json:"-"` // locally projected display points, never a provider argument
	Interrupted     bool
	// Outcome is a barge-in telemetry label when this event settles a
	// provisional hold. Empty on every other event.
	Outcome string
	At      time.Time
}

// PendingTranscript offers one final utterance to a runtime-managed session.
// The runtime publishes the transcript and speech stop in order. Only a
// positive decision should start a reply. The provider must also watch its
// context, since the runtime can close or discard the microphone at any time.
func PendingTranscript(text string, at time.Time) (Event, <-chan bool) {
	accept := make(chan bool, 1)
	return Event{Kind: TranscriptFinal, Text: text, At: at, accept: accept}, accept
}

// Session is one live voice conversation.
type Session interface {
	SendAudio(pcm16 []byte) error
	SendImage(jpeg []byte) error
	// SendText is typed user input that expects a reply.
	SendText(text string) error
	// InjectContext adds passive context without starting a reply.
	InjectContext(text string) error
	// Speak asks the model to say something now (a delivery), returning the response ID that will appear on all of its events.
	Speak(ctx context.Context, instructions string) (string, error)
	RespondTool(callID, output string) error
	Interrupt() error
	Events() <-chan Event
	Close() error
}

// Provider opens sessions with one service.
type Provider interface {
	ID() string
	Capabilities() Capabilities
	Configured() bool
	Open(ctx context.Context, cfg Config) (Session, error)
}

// DeliveryState tracks an announcement: accepted is not completed, and
// completed is not heard. Only a host playback receipt confirms Heard.
type DeliveryState string

const (
	DeliveryQueued    DeliveryState = "queued"
	DeliveryAccepted  DeliveryState = "accepted"
	DeliveryStarted   DeliveryState = "started" // host reported playback.started
	DeliveryCompleted DeliveryState = "completed"
	DeliveryHeard     DeliveryState = "heard"
	DeliveryDropped   DeliveryState = "dropped"
)

// Delivery is something Orb should say when it is safe: a task result, a
// permission question, a proactive notice.
type Delivery struct {
	ID      string
	TaskID  string
	Text    string // what to convey; the voice model phrases it
	Urgent  bool   // may interrupt silence promptly (permission asks)
	State   DeliveryState
	Created time.Time
}
