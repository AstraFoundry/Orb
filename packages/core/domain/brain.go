package domain

// BrainSource is a language model Orb can think with: one the user
// connected in Orb, or one already set up in another app on this Mac (Arion)
// that Orb offers to reuse. Secrets are never part of it.
type BrainSource struct {
	// ID is stable: "<from>:<provider>" ("orb:deepseek", "arion:openai").
	ID string
	// Provider is deepseek, openai, anthropic, google, openrouter,
	// openai-compatible, anthropic-compatible or local.
	Provider string
	Model    string
	// BaseURL is set for compatible providers and local servers.
	BaseURL string
	// From is "orb" or "arion".
	From string
	// InUse marks the source Orb thinks with now.
	InUse bool
	// Models are the provider's models as it lists them (Republic's
	// ListModels), fit for chat; empty until the key is checked.
	Models []string
}

// VoiceOption is a voice Orb can speak in.
type VoiceOption struct {
	ID   string
	Name string
	// Language is the language the voice reads best: "en" or "zh-Hans".
	Language string
}

// ModelKind identifies a speech or voice model category in the Models section.
type ModelKind string

const (
	ModelKindASR      ModelKind = "asr"
	ModelKindTTS      ModelKind = "tts"
	ModelKindRealtime ModelKind = "realtime"
)

// SpeechSource is one ASR, TTS, or Realtime provider Orb can use: an on-device
// model (managed via speech.cpp, Kokoro, or macOS say), a cloud provider
// connected in Orb, or a provider key already saved for another capability.
// Secrets never appear here.
type SpeechSource struct {
	// ID is stable: "local:qwen3-tts-0.6b", "orb:dashscope", "shared:dashscope".
	ID       string
	Kind     ModelKind
	Provider string // "local", "dashscope", "openai", "gemini", "openai-compatible"
	Model    string
	// BaseURL is the regional or custom endpoint when applicable.
	BaseURL string
	// Region is "cn" (Beijing), "intl" (Singapore), or empty.
	Region string
	// From is "local", "orb", "arion", or "shared".
	From        string
	InUse       bool
	Recommended bool
	Models      []string
	Voice       string
	Voices      []VoiceOption

	// Local model installation status (used when Provider == "local").
	State     SpeechModelState
	SizeBytes int64
	Done      int64
	Total     int64
	Problem   string
}
