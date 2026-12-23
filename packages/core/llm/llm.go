// Package llm is the bring-your-own-key model port of Orb's Main Agent and
// of cascade voice: one streaming chat contract that adapters implement for
// OpenAI-compatible endpoints (DeepSeek, DashScope, OpenRouter, Ollama, LM
// Studio), Anthropic and Gemini.
package llm

import "context"

// Kind is the wire dialect a provider speaks.
type Kind string

const (
	OpenAICompatible Kind = "openai-compatible"
	Anthropic        Kind = "anthropic"
	Gemini           Kind = "gemini"
	Codex            Kind = "codex"
)

// Profile selects a model. KeyRef names where the key lives (a keychain
// account); the key itself never appears in configuration or logs.
type Profile struct {
	ID      string // user-facing name of the profile ("deepseek-flash", "local-qwen")
	Kind    Kind
	BaseURL string
	Model   string
	KeyRef  string
	// Reasoning turns thinking on or off where the model supports it.
	Reasoning bool
	// SendReasoningEffort opts a compatible chat endpoint into explicit
	// effort control. Omitting this option preserves the server default.
	SendReasoningEffort bool `json:",omitempty"`
	// SupportsToolChoice allows required single-tool requests on a compatible
	// chat endpoint. It does not grant permission to execute the result.
	SupportsToolChoice bool `json:",omitempty"`
}

// Message is one chat message.
type Message struct {
	Role       string // system, user, assistant, tool
	Content    string
	Images     [][]byte // PNG/JPEG, for vision-capable models
	ToolCalls  []ToolCall
	ToolCallID string
	// ProviderState is opaque assistant-turn data returned by the same model.
	// Replay it with the assistant message. Do not display or log it.
	ProviderState []byte
}

// Tool is a function the model may call; Parameters is a JSON Schema.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolCall is the model asking for a tool; Arguments is JSON.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// Request is one completion request.
type Request struct {
	// Require a structured proposal when the adapter supports tool choice.
	// Callers must still validate the entire result before dispatch.
	RequireTool bool `json:"-"`
	// Request transient tool argument fragments alongside the full call.
	// Fragments are untrusted, incomplete and never executable.
	StreamArguments bool `json:"-"`
	// Resolve a one-use image only after selecting a compatible model.
	// Never persist this callback or pass it to a provider on the wire.
	WindowPreview func(context.Context) []byte `json:"-"`
	// Only for a reviewed navigation key. Query after resolving the
	// preview. A positive count means the image changed after the last
	// input and counts consecutive deliveries, never verified outcomes.
	NavigationProgress func() int `json:"-"`
	DescribeWindow     bool       `json:"-"`
	Messages           []Message
	Tools              []Tool
	// MaxTokens bounds the reply (0 = provider default).
	MaxTokens int
}

// Delta is one streamed piece: text, complete tool calls, or the end.
type Delta struct {
	// ArgumentFragment contains only this chunk, never replay state.
	ArgumentFragment *ToolCall `json:"-"`
	Text             string
	ToolCalls        []ToolCall
	Done             bool
	Err              error
	// ProviderState, when present, is the complete assistant-turn state for replay.
	ProviderState []byte
}

// Model streams completions. The channel closes after Done or an Err.
type Model interface {
	Stream(ctx context.Context, req Request) (<-chan Delta, error)
}

// Registry resolves profiles to models.
type Registry interface {
	Profiles() []Profile
	Model(profileID string) (Model, error)
}
