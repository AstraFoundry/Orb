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
