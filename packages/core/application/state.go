// Package application holds Orb's use cases. Its facade (Orb) is the only
// thing the native UI talks to: an observable State snapshot plus actions.
// Infrastructure plugs in through the ports in ports.go.
package application

import (
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/orbstyle"
	"orb.local/core/task"
)

// MaxSuggestions caps the starter prompts shown on Home.
const MaxSuggestions = 6

// NormalizeSuggestions trims starter prompts, drops blanks, and caps the list
// at MaxSuggestions. An empty list returns nil so Settings uses the defaults.
func NormalizeSuggestions(in []string) []string {
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		out = append(out, s)
		if len(out) == MaxSuggestions {
			break
		}
	}
	return out
}

// State is an immutable snapshot of everything the UI shows. The facade
// returns a fresh copy from Snapshot; slices in it must not be mutated.
type State struct {
	Voice domain.Voice
	// Conversation holds the most recent turns, oldest first (at most ~200).
	Conversation []domain.Turn
	Agents       []domain.Agent
	// Sessions, most recently updated first.
	Sessions []domain.Session
	// Feed holds unresolved items, newest first.
	Feed     []domain.FeedItem
	Triggers []domain.Trigger
	Skills   []domain.Skill
	// Connectors are the tool servers (MCP) Orb can use.
	Connectors []domain.Connector
	// Borrowables is the last scan of other agents' configuration.
	Borrowables []domain.Borrowable
	Facts       []domain.Fact
	// Tasks are the work the user asked for, newest first: delivery receipts
	// over agent sessions (ADR 007).
	Tasks []task.Task
	// Libraries are the memory libraries; Settings.MemoryLibrary is the active one.
	Libraries []string
	// BrainProfiles are the configured model profiles (BYOK) the Main Agent can run on.
	BrainProfiles []string
	// Daemon is the always-on runtime's connection state, seen from the host.
	Daemon   Dependency
	Settings Settings
	// Presence is the expression or gesture Orb chose for this moment
	// (ADR 028); empty while the face follows the voice on its own.
	Presence domain.Presence
	Health   Health
	// BrainSources are the language models Orb can think with: connected in
	// Orb or found set up in Arion. Voices are the voices it can speak in.
	BrainSources []domain.BrainSource
	Voices       []domain.VoiceOption
	// ASRSources, TTSSources, and RealtimeSources are the speech and realtime
	// sources shown in the Models section (local and cloud).
	ASRSources      []domain.SpeechSource
	TTSSources      []domain.SpeechSource
	RealtimeSources []domain.SpeechSource
	// SpeechModel is the recognition model and how its install stands.
	SpeechModel domain.SpeechModel
	// Page is what the user has open in the window, as SetPage last told.
	Page domain.Page
	// Plugins are everything that makes up Orb, built-in parts first, then
	// the plugins the user installed and those Orb wrote (ADR 031).
	Plugins []domain.Plugin
	// Views are the UI running plugins put in the window's slots, checked
	// and filled in by orbd; Tools are the page tools they add; Themes are
	// the looks they offer.
	Views  []domain.PluginView
	Tools  []domain.PluginTool
	Themes []domain.Theme
	// Changes are the changes made to Orb itself, by the user or by Orb,
	// newest first (at most 200).
	Changes []domain.Change
	// Onboarded is set once the user finished first-run setup.
	Onboarded bool
}

// Language is the interface and speech language.
type Language string

const (
	English           Language = "en"
	SimplifiedChinese Language = "zh-Hans"
)

// Proactivity is how freely Orb pushes and speaks unprompted.
type Proactivity string

const (
	// Quiet: feed only; Orb never speaks unprompted.
	Quiet Proactivity = "quiet"
	// Balanced: Orb speaks urgent items and finished sessions when idle.
	Balanced Proactivity = "balanced"
	// Eager: Orb also offers suggestions aloud and sets up triggers on its own.
	Eager Proactivity = "eager"
)

// ApprovalPolicy is how agent permission requests are handled.
type ApprovalPolicy string

const (
	// AskAlways asks the user for every request.
	AskAlways ApprovalPolicy = "ask"
	// AllowReads lets read-only tool kinds (read, search, fetch, think) through and asks for the rest.
	AllowReads ApprovalPolicy = "allow-reads"
)

// BrainProvider selects the language model behind Orb.
type BrainProvider string

const (
	// BrainDeepSeek uses DeepSeek's OpenAI-compatible API (key from the keychain).
	BrainDeepSeek BrainProvider = "deepseek"
	// BrainOpenAICompatible uses any OpenAI-compatible endpoint the user configured.
	BrainOpenAICompatible BrainProvider = "openai-compatible"
	// BrainLocal runs the on-device model (Qwen 3.5 2B via llama.cpp).
	BrainLocal BrainProvider = "local"
)

// Settings are the user's preferences.
type Settings struct {
	Language    Language
	Proactivity Proactivity
	Approval    ApprovalPolicy
	// Workspace is the default directory sessions open in.
	Workspace string
	Brain     BrainProvider
	// BrainModel and BrainBaseURL apply to API brains.
	BrainModel   string
	BrainBaseURL string
	// Voice names the speaking voice.
	Voice string
	// HoldToTalk is a key that opens the microphone while held, in addition to the
	// always-listening mode ("" for none).
	HoldToTalk string
	// QuietFrom and QuietUntil bound hours in which Orb never speaks unprompted
	// (local time, "22:00" / "08:00"; empty for none).
	QuietFrom  string
	QuietUntil string

	// Realtime selects the voice provider ("cascade", "openai", "dashscope",
	// "gemini") and its model; providers with no key fall back to cascade.
	Realtime      string
	RealtimeModel string
	// ASRSource and ASRModel select the speech recognition source and model.
	ASRSource string
	ASRModel  string
	// TTSSource and TTSModel select the speech synthesis source and model.
	TTSSource string
	TTSModel  string
	// BrainProfile names the llm.Profile the Main Agent runs on (BYOK).
	BrainProfile string
	// Visual is how Orb sees the screen: "off", "on-demand" or "live".
	Visual string
	// MemoryLibrary is the active memory library.
	MemoryLibrary string
	// Orb is the Orb's design profile (ADR 028): material, color, face,
	// resting mood and motion. The user and Orb itself change it.
	Orb orbstyle.Style
	// Suggestions are the starter prompts offered on Home while the
	// conversation is empty; empty uses the localized defaults.
	Suggestions []string
	// SelfImprove is how freely Orb changes itself (ADR 031); empty is
	// domain.SelfImproveAsk.
	SelfImprove domain.SelfImprove
	// Theme names a plugin theme (domain.Theme.ID); empty is Orb's own.
	Theme string
}

// Readiness is the state of one dependency.
type Readiness string

const (
	NotReady    Readiness = "not-ready"
	Preparing   Readiness = "preparing"
	Ready       Readiness = "ready"
	Unavailable Readiness = "unavailable"
)

// Dependency is one thing Orb needs, and its state.
type Dependency struct {
	State Readiness
	// Detail is short and user-facing ("DeepSeek · deepseek-v4", "Downloading 42%").
	Detail string
	// Progress is 0–1 while State is Preparing and the work is measurable; -1 otherwise.
	Progress float64
}

// Health is what Orb needs to hear, think and speak.
type Health struct {
	Microphone Dependency // permission and device
	Hearing    Dependency // speech recognition
	Brain      Dependency // language model
	Voice      Dependency // speech synthesis
	CheckedAt  time.Time
}

// Meter is the live sound level, read every frame by the UI. Bands are
// magnitudes in 0–1, low to high frequency; Level is the overall loudness.
type Meter struct {
	Level float32
	Bands [24]float32
}

// Levels are the live meters of both directions of the duplex loop.
type Levels struct {
	Mic     Meter // what the microphone hears (after echo cancellation)
	Speaker Meter // what Orb is saying
}

// OpenSession asks a mounted agent to start a new session.
type OpenSession struct {
	Agent domain.AgentID
	// Cwd defaults to Settings.Workspace.
	Cwd string
	// Prompt is the first message; Title defaults to a summary of it.
	Prompt string
	Title  string
}

// BrainConnect is what the user enters to connect a language model. Key is
// write-only: it goes to the Keychain and never comes back in State.
type BrainConnect struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	BaseURL  string `json:"base_url,omitempty"`
	Key      string `json:"key,omitempty"`
}

// SpeechConnect is what the user enters to connect a cloud ASR, TTS, or
// Realtime provider. Key is write-only: it goes to the Keychain and never
// comes back in State.
type SpeechConnect struct {
	Kind     domain.ModelKind `json:"kind"`
	Provider string           `json:"provider"`
	Model    string           `json:"model,omitempty"`
	BaseURL  string           `json:"base_url,omitempty"`
	Region   string           `json:"region,omitempty"`
	Key      string           `json:"key,omitempty"`
}
