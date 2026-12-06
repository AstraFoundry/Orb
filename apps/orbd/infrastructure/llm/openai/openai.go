// Package openai implements the Chat Completions wire format. Its indexed
// streaming tool assembler replaces Orb's Phase 1 brain SSE decoder.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/llm/internal/wire"
)

type Model struct {
	profile  llm.Profile
	endpoint *url.URL
	client   wire.Client
}

func New(profile llm.Profile, client *http.Client, secrets wire.Secrets) (*Model, error) {
	endpoint, err := wire.Endpoint(profile.BaseURL, "https://api.openai.com/v1", "", "/chat/completions")
	if err != nil {
		return nil, err
	}
	return &Model{profile: profile, endpoint: endpoint, client: wire.Client{HTTP: client, Secrets: secrets}}, nil
}

func (m *Model) Stream(ctx context.Context, request llm.Request) (<-chan llm.Delta, error) {
	payload, err := m.encode(request)
	if err != nil {
		return nil, err
	}
	return m.client.Stream(ctx, m.profile, m.endpoint, nil, "Authorization", payload, decode)
}

type message struct {
	Role      string          `json:"role"`
	Content   any             `json:"content"`
	Calls     []toolCall      `json:"tool_calls,omitempty"`
	CallID    string          `json:"tool_call_id,omitempty"`
	Reasoning *string         `json:"reasoning_content,omitempty"`
	Details   json.RawMessage `json:"reasoning_details,omitempty"`
}

type toolCall struct {
	Index    int    `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type reasoning struct {
	Text    *string           `json:"text,omitempty"`
	Details []json.RawMessage `json:"details,omitempty"`
}

func (m *Model) encode(request llm.Request) (map[string]any, error) {
	messages := make([]message, 0, len(request.Messages))
	for _, input := range request.Messages {
		msg := message{Role: input.Role, Content: input.Content, CallID: input.ToolCallID}
		if len(input.Images) != 0 {
			content := []any{map[string]string{"type": "text", "text": input.Content}}
			for _, image := range input.Images {
				mime, data, err := wire.Image(image)
				if err != nil {
					return nil, err
				}
				content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + data}})
			}
			msg.Content = content
		}
		for _, call := range input.ToolCalls {
			f := toolCall{ID: call.ID, Type: "function"}
			f.Function.Name, f.Function.Arguments = call.Name, call.Arguments
			msg.Calls = append(msg.Calls, f)
		}
		if input.Role == "assistant" && len(input.ProviderState) != 0 {
			var state reasoning
			if json.Unmarshal(input.ProviderState, &state) != nil {
				return nil, errors.New("invalid Chat Completions continuation")
			}
			msg.Reasoning = state.Text
			if len(state.Details) > 0 {
				msg.Details, _ = json.Marshal(state.Details)
			}
		}
		messages = append(messages, msg)
	}
	payload := map[string]any{"model": m.profile.Model, "messages": messages, "stream": true}
	host := strings.ToLower(m.endpoint.Hostname())
	if request.MaxTokens > 0 {
		field := "max_tokens"
		if host == "api.openai.com" {
			field = "max_completion_tokens"
		}
		payload[field] = request.MaxTokens
	}
	if host == "deepseek.com" || strings.HasSuffix(host, ".deepseek.com") {
		mode := "disabled"
		if m.profile.Reasoning {
			mode = "enabled"
		}
		payload["thinking"] = map[string]string{"type": mode}
	} else if host == "dashscope.aliyuncs.com" || strings.HasPrefix(host, "dashscope-") && strings.HasSuffix(host, ".aliyuncs.com") {
		payload["enable_thinking"] = m.profile.Reasoning
	}
	if len(request.Tools) != 0 {
		var tools []any
		for _, tool := range request.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters,
			}})
		}
		payload["tools"] = tools
	}
	return payload, nil
}

type chunk struct {
	Error   json.RawMessage `json:"error"`
	Choices []struct {
		Finish string `json:"finish_reason"`
		Delta  struct {
			Content   string            `json:"content"`
			Calls     []toolCall        `json:"tool_calls"`
			Reasoning *string           `json:"reasoning_content"`
			Details   []json.RawMessage `json:"reasoning_details"`
		} `json:"delta"`
	} `json:"choices"`
}

func decode(reader io.Reader, emit func(llm.Delta) bool) error {
	calls := make(map[int]*llm.ToolCall)
	var thoughts strings.Builder
	var state reasoning
	finish := func() (bool, error) {
		var indices []int
		for index := range calls {
			indices = append(indices, index)
		}
		slices.Sort(indices)
		out := llm.Delta{Done: true}
		for _, index := range indices {
			call := *calls[index]
			if call.ID == "" || call.Name == "" {
				return false, errors.New("incomplete Chat Completions tool call")
			}
			out.ToolCalls = append(out.ToolCalls, call)
		}
		if state.Text != nil {
			text := thoughts.String()
			state.Text = &text
		}
		if state.Text != nil || len(state.Details) != 0 {
			out.ProviderState, _ = json.Marshal(state)
		}
		emit(out)
		return true, nil
	}
	return wire.SSE(reader, func(data []byte) (bool, error) {
		if bytes.Equal(data, []byte("[DONE]")) {
			if len(calls) != 0 {
				return false, errors.New("Chat Completions tool stream lacked a terminal reason")
			}
			return finish()
		}
		var event chunk
		if json.Unmarshal(data, &event) != nil || len(event.Error) != 0 && string(event.Error) != "null" {
			return false, errors.New("invalid or failed Chat Completions stream event")
		}
		if len(event.Choices) == 0 {
			return false, nil
		}
		choice := event.Choices[0]
		if choice.Delta.Content != "" && !emit(llm.Delta{Text: choice.Delta.Content}) {
			return true, nil
		}
		if choice.Delta.Reasoning != nil {
			state.Text = choice.Delta.Reasoning
			thoughts.WriteString(*choice.Delta.Reasoning)
		}
		state.Details = append(state.Details, choice.Delta.Details...)
		for _, fragment := range choice.Delta.Calls {
			call := calls[fragment.Index]
			if call == nil {
				call = new(llm.ToolCall)
				calls[fragment.Index] = call
			}
			if fragment.ID != "" {
				call.ID = fragment.ID
			}
			call.Name += fragment.Function.Name
			call.Arguments += fragment.Function.Arguments
		}
		switch choice.Finish {
		case "stop", "tool_calls":
			if choice.Finish == "tool_calls" && len(calls) == 0 {
				return false, errors.New("Chat Completions finished without its tool calls")
			}
			return finish()
		case "":
			return false, nil
		default:
			return false, errors.New("Chat Completions ended without a usable result")
		}
	})
}
