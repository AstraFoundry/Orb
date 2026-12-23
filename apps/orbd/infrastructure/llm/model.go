package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/AstraFoundry/republic"
	core "orb.local/core/llm"
)

// model is llm.Model over a Republic ChatModel. The wire format is the one
// Arion selects for that provider (WireFormat): responses for OpenAI and
// OpenRouter, chat for DeepSeek and OpenAI-compatible servers, messages for
// Anthropic, gemini for Google, and ollama or chat for a local server.
//
// llm.Request has no output schema. Tool-call arguments are the structured
// channel. Republic's output_schema is not on this port.
type model struct {
	profile core.Profile
	client  *http.Client
	secrets Secrets
}

func newModel(profile core.Profile, client *http.Client, secrets Secrets) (*model, error) {
	if err := checkBase(profile.BaseURL); err != nil {
		return nil, err
	}
	return &model{profile: profile, client: client, secrets: secrets}, nil
}

func (m *model) Stream(ctx context.Context, request core.Request) (<-chan core.Delta, error) {
	key, err := m.credential(ctx)
	if err != nil {
		return nil, err
	}
	var (
		provider  *republic.Provider
		codexAuth *republic.TokenAuth
		codexCred ChatGPTCredential
	)
	if identify(m.profile) == "chatgpt" {
		provider, codexAuth, codexCred, err = openCodex(ctx, m.profile, key, m.client, 0)
		if err == nil {
			m.persistCodex(ctx, codexAuth, codexCred, key)
		}
	} else {
		provider, err = open(m.profile, key, m.client, 0)
	}
	if err != nil {
		return nil, scrub(err, key)
	}
	chat, err := provider.GetModel(m.profile.Model)
	if err != nil {
		_ = provider.Close()
		return nil, scrub(err, key)
	}
	format, dialect := wireOf(chat)
	request = withWindowPreview(ctx, m.profile, request)
	if err := ctx.Err(); err != nil {
		_ = provider.Close()
		return nil, err
	}
	messages, err := encodeMessages(format, request)
	if err != nil {
		_ = provider.Close()
		return nil, err
	}
	stream, err := chat.Stream(ctx, messages, requestOptions(m.profile, format, dialect, request))
	if err != nil {
		_ = provider.Close()
		return nil, scrub(err, key)
	}
	out := make(chan core.Delta, 16)
	go func() {
		m.read(ctx, provider, stream, format, key, request.StreamArguments, out)
		if codexAuth != nil {
			m.persistCodex(context.Background(), codexAuth, codexCred, key)
		}
	}()
	return out, nil
}

func (m *model) persistCodex(ctx context.Context, auth *republic.TokenAuth, cred ChatGPTCredential, originalRaw string) {
	if auth == nil || m.profile.KeyRef == "" {
		return
	}
	writer, ok := m.secrets.(interface {
		Write(context.Context, string, string) error
	})
	if !ok {
		return
	}
	if refresh, _ := auth.Token()["refresh_token"].(string); refresh != "" {
		cred.RefreshToken = refresh
	}
	raw, err := MarshalChatGPTCredential(cred)
	if err != nil || raw == originalRaw {
		return
	}
	_ = writer.Write(ctx, m.profile.KeyRef, raw)
}

func (m *model) credential(ctx context.Context) (string, error) {
	if m.profile.KeyRef == "" {
		return "", nil
	}
	if m.secrets == nil {
		return "", errors.New("the model credential store is unavailable")
	}
	key, err := m.secrets.Lookup(ctx, m.profile.KeyRef)
	if err != nil {
		return "", fmt.Errorf("read model credential: %w", err)
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", errors.New("the model credential is invalid")
	}
	return key, nil
}

func (m *model) read(ctx context.Context, provider *republic.Provider, stream *republic.Stream, format, key string, fragments bool, out chan<- core.Delta) {
	defer close(out)
	defer provider.Close()
	defer stream.Close()
	emit := func(delta core.Delta) bool {
		select {
		case out <- delta:
			return true
		case <-ctx.Done():
			return false
		}
	}
	var final *republic.Response
	// Keep normal streaming until a possible in-band marker. A split
	// envelope must not reach transcripts, speech, or a proposal decoder.
	var pending strings.Builder
	filter := format == "chat" && m.profile.Kind == core.OpenAICompatible
	for event, err := range stream.Events() {
		if err != nil {
			if ctx.Err() == nil {
				emit(core.Delta{Err: scrub(err, key)})
			}
			return
		}
		switch event.Type {
		case "tool_call_delta":
			if fragments && !emit(core.Delta{ArgumentFragment: &core.ToolCall{ID: event.CallID, Name: event.Name, Arguments: event.Chunk}}) {
				return
			}
		case "text_delta":
			if filter && (pending.Len() != 0 || strings.Contains(event.Chunk, "<")) {
				pending.WriteString(event.Chunk)
				continue
			}
			if event.Chunk != "" && !emit(core.Delta{Text: event.Chunk}) {
				return
			}
		case "completed":
			final = event.Response
		}
	}
	if final == nil {
		if ctx.Err() == nil {
			emit(core.Delta{Err: errors.New("model stream ended before completion")})
		}
		return
	}
	message := finalize(format, final.Message)
	if filter {
		text, err := publicChatText(pending.String())
		if err != nil || cleanChatParts(&message) != nil {
			emit(core.Delta{Err: brokenEnvelope})
			return
		}
		if text != "" && !emit(core.Delta{Text: text}) {
			return
		}
	}
	state, err := json.Marshal(message)
	if err != nil {
		emit(core.Delta{Err: err})
		return
	}
	calls := make([]core.ToolCall, len(message.ToolCalls))
	for i, call := range message.ToolCalls {
		calls[i] = core.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments}
	}
	emit(core.Delta{Done: true, ToolCalls: calls, ProviderState: state})
}

func requestOptions(profile core.Profile, format, dialect string, request core.Request) republic.Options {
	opts := republic.Options{}
	if request.MaxTokens > 0 && dialect != "codex" && profile.Kind != core.Codex {
		opts["max_tokens"] = request.MaxTokens
	}
	if len(request.Tools) > 0 {
		tools := make([]republic.Tool, len(request.Tools))
		for i, tool := range request.Tools {
			tools[i] = republic.Tool{Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters}
		}
		opts["tools"] = tools
	}
	switch format {
	case "messages":
		if profile.Reasoning {
			opts["include_reasoning"] = true
		}
	case "gemini":
		geminiReasoning(profile, opts)
	case "chat":
		deepseek := dialect == "deepseek" && deepseekHost(profile.BaseURL)
		// Republic forwards tool_choice for chat. Keep cardinality, argument
		// and permission checks at the caller even on supporting endpoints.
		if (deepseek || profile.Kind == core.OpenAICompatible && profile.SupportsToolChoice) &&
			request.RequireTool && len(request.Tools) == 1 && !profile.Reasoning {
			opts["tool_choice"] = "required"
			opts["temperature"] = 0.2
		}
		if deepseek {
			mode := "disabled"
			if profile.Reasoning {
				mode = "enabled"
			}
			opts["extra_body"] = map[string]any{"thinking": map[string]any{"type": mode}}
		} else if profile.SendReasoningEffort && profile.Kind == core.OpenAICompatible {
			// Some local gateways count reasoning against the tool's
			// completion budget even when no reasoning was requested.
			level := "none"
			if profile.Reasoning {
				level = "high"
			}
			opts["extra_body"] = map[string]any{"reasoning_effort": level}
		}
	case "responses":
		if profile.Reasoning {
			opts["reasoning_effort"] = "high"
			opts["include_reasoning"] = true
		}
	}
	return opts
}

func geminiReasoning(profile core.Profile, opts republic.Options) {
	name := strings.TrimPrefix(profile.Model, "models/")
	switch {
	case strings.HasPrefix(name, "gemini-3"), strings.HasPrefix(name, "gemini-4"):
		level := "low"
		if profile.Reasoning {
			level = "high"
		}
		opts["reasoning_effort"] = level
	case strings.HasPrefix(name, "gemini-2.5"):
		budget := 0
		if profile.Reasoning {
			budget = -1
		} else if strings.HasPrefix(name, "gemini-2.5-pro") {
			budget = 128
		}
		opts["extra_body"] = map[string]any{
			"generationConfig": map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": budget}},
		}
	}
}

func encodeMessages(format string, request core.Request) ([]republic.Message, error) {
	var out []republic.Message
	var last republic.Message
	var haveLast bool
	for _, input := range request.Messages {
		switch input.Role {
		case "system":
			if input.Content != "" {
				out = append(out, republic.System(input.Content))
			}
		case "user":
			message, err := userMessage(input)
			if err != nil {
				return nil, err
			}
			out = append(out, message)
		case "assistant":
			message, err := assistantMessage(input)
			if err != nil {
				return nil, err
			}
			last, haveLast = message, true
			out = append(out, message)
		case "tool":
			call, err := matchCall(format, last, haveLast, input.ToolCallID)
			if err != nil {
				return nil, err
			}
			out = append(out, republic.ToolResult(call, false, republic.Text(input.Content)))
		default:
			return nil, fmt.Errorf("unsupported model role %q", input.Role)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("empty model request")
	}
	return out, nil
}

func userMessage(input core.Message) (republic.Message, error) {
	var parts []republic.Part
	if input.Content != "" || len(input.Images) == 0 {
		parts = append(parts, republic.Text(input.Content))
	}
	for _, image := range input.Images {
		part, err := imagePart(image)
		if err != nil {
			return republic.Message{}, err
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return republic.Message{}, errors.New("empty model message")
	}
	return republic.User(parts...), nil
}

func imagePart(data []byte) (republic.Part, error) {
	kind := http.DetectContentType(data)
	if kind != "image/png" && kind != "image/jpeg" {
		return republic.Part{}, errors.New("model images must be PNG or JPEG")
	}
	return republic.Part{Type: "image", MediaType: kind, Data: append([]byte(nil), data...)}, nil
}

func assistantMessage(input core.Message) (republic.Message, error) {
	if len(input.ProviderState) > 0 {
		var message republic.Message
		if json.Unmarshal(input.ProviderState, &message) != nil || message.Role != "assistant" {
			return republic.Message{}, errors.New("invalid model continuation")
		}
		return message, nil
	}
	message := republic.Assistant()
	if input.Content != "" {
		message.Parts = []republic.Part{republic.Text(input.Content)}
	}
	for _, call := range input.ToolCalls {
		message.ToolCalls = append(message.ToolCalls, republic.ToolCall{
			ID: call.ID, Name: call.Name, Arguments: call.Arguments,
		})
	}
	if input.Content == "" && len(message.ToolCalls) == 0 {
		return republic.Message{}, errors.New("empty model message")
	}
	return message, nil
}

func matchCall(format string, last republic.Message, ok bool, id string) (republic.ToolCall, error) {
	if ok {
		for _, call := range last.ToolCalls {
			if call.ID == id {
				return call, nil
			}
		}
	}
	if format == "gemini" || id == "" {
		return republic.ToolCall{}, errors.New("model tool result has no matching call")
	}
	return republic.ToolCall{ID: id, Arguments: "{}"}, nil
}

// finalize keeps a Gemini thought part on the assistant message. Republic
// stores the words as reasoning and does not replay them as thought:true.
func finalize(format string, message republic.Message) republic.Message {
	if format != "gemini" || message.Reasoning() == "" {
		return message
	}
	for _, part := range message.Parts {
		if part.Type == "provider_data" && part.Payload["thought"] == true {
			return message
		}
	}
	thought := republic.ProviderData("gemini", map[string]any{"thought": true, "text": message.Reasoning()})
	message.Parts = append([]republic.Part{thought}, message.Parts...)
	return message
}

func scrub(err error, key string) error {
	if err == nil {
		return nil
	}
	if key != "" && strings.Contains(err.Error(), key) {
		return errors.New("the model request failed")
	}
	var failure *republic.Error
	if errors.As(err, &failure) && failure.StatusCode >= 400 {
		return fmt.Errorf("model endpoint returned HTTP %d", failure.StatusCode)
	}
	return err
}
