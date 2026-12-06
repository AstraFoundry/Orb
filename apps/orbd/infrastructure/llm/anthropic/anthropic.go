// Package anthropic implements the Claude Messages API with streaming content
// blocks, including exact thinking signatures for tool result continuation.
package anthropic

import (
	"context"
	"encoding/json"
	"errors"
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
	endpoint, err := wire.Endpoint(profile.BaseURL, "https://api.anthropic.com/v1", "/v1", "/messages")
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
	headers := http.Header{"Anthropic-Version": {"2023-06-01"}}
	return m.client.Stream(ctx, m.profile, m.endpoint, headers, "x-api-key", payload, decode)
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   *string         `json:"content,omitempty"`
	Source    *imageSource    `json:"source,omitempty"`
	Thinking  *string         `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Data      string          `json:"data,omitempty"`
}

type imageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type message struct {
	Role    string  `json:"role"`
	Content []block `json:"content"`
}

func (m *Model) encode(request llm.Request) (map[string]any, error) {
	tokens := request.MaxTokens
	if tokens <= 0 {
		tokens = 4096
	}
	payload := map[string]any{"model": m.profile.Model, "max_tokens": tokens, "stream": true}
	if m.profile.Reasoning {
		if supportsAdaptive(m.profile.Model) {
			payload["thinking"] = map[string]string{"type": "adaptive"}
		} else {
			if tokens <= 1024 {
				return nil, errors.New("this Claude model needs more than 1024 output tokens when thinking is enabled")
			}
			payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": min(2048, tokens-1)}
		}
	}
	var system []string
	var messages []message
	for _, input := range request.Messages {
		if input.Role == "system" {
			system = append(system, input.Content)
			continue
		}
		role, blocks, err := encodeMessage(input)
		if err != nil {
			return nil, err
		}
		messages = appendMessage(messages, role, blocks)
	}
	if len(system) > 0 {
		payload["system"] = strings.Join(system, "\n\n")
	}
	payload["messages"] = messages
	if len(request.Tools) > 0 {
		tools := make([]map[string]any, 0, len(request.Tools))
		for _, tool := range request.Tools {
			tools = append(tools, map[string]any{"name": tool.Name, "description": tool.Description, "input_schema": tool.Parameters})
		}
		payload["tools"] = tools
	}
	return payload, nil
}

func supportsAdaptive(model string) bool {
	prefixes := []string{"claude-opus-4-6", "claude-opus-4-7", "claude-opus-4-8", "claude-sonnet-4-6",
		"claude-fable-", "claude-mythos-", "claude-opus-5", "claude-sonnet-5", "claude-haiku-5"}
	return slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(model, prefix) })
}

func appendMessage(messages []message, role string, blocks []block) []message {
	if n := len(messages); n > 0 && messages[n-1].Role == role {
		messages[n-1].Content = append(messages[n-1].Content, blocks...)
		return messages
	}
	return append(messages, message{Role: role, Content: blocks})
}

func encodeMessage(input llm.Message) (string, []block, error) {
	if input.Role == "tool" {
		return "user", []block{{Type: "tool_result", ToolUseID: input.ToolCallID, Content: &input.Content}}, nil
	}
	if input.Role == "assistant" && len(input.ProviderState) != 0 {
		var blocks []block
		if json.Unmarshal(input.ProviderState, &blocks) != nil || len(blocks) == 0 {
			return "", nil, errors.New("invalid Claude continuation")
		}
		return input.Role, blocks, nil
	}
	var blocks []block
	if input.Content != "" {
		blocks = append(blocks, block{Type: "text", Text: input.Content})
	}
	for _, image := range input.Images {
		mime, data, err := wire.Image(image)
		if err != nil {
			return "", nil, err
		}
		blocks = append(blocks, block{Type: "image", Source: &imageSource{Type: "base64", MediaType: mime, Data: data}})
	}
	for _, call := range input.ToolCalls {
		args, err := wire.Object(call.Arguments)
		if err != nil {
			return "", nil, err
		}
		blocks = append(blocks, block{Type: "tool_use", ID: call.ID, Name: call.Name, Input: args})
	}
	if len(blocks) == 0 {
		return "", nil, errors.New("empty Claude message")
	}
	return input.Role, blocks, nil
}
