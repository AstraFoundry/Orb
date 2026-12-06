// Package gemini implements the Gemini generateContent API. Streamed model
// parts are replayed in order, including thought signatures for tool calls.
package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	model := strings.TrimPrefix(profile.Model, "models/")
	if model == "" || strings.ContainsAny(model, "/:?#% \r\n\t") {
		return nil, errors.New("invalid Gemini model name")
	}
	endpoint, err := wire.Endpoint(profile.BaseURL, "https://generativelanguage.googleapis.com/v1beta", "/v1beta",
		"/models/"+model+":streamGenerateContent")
	if err != nil {
		return nil, err
	}
	endpoint.RawQuery = "alt=sse"
	return &Model{profile: profile, endpoint: endpoint, client: wire.Client{HTTP: client, Secrets: secrets}}, nil
}

func (m *Model) Stream(ctx context.Context, request llm.Request) (<-chan llm.Delta, error) {
	payload, err := m.encode(request)
	if err != nil {
		return nil, err
	}
	return m.client.Stream(ctx, m.profile, m.endpoint, nil, "x-goog-api-key", payload, decode)
}

type content struct {
	Role  string            `json:"role,omitempty"`
	Parts []json.RawMessage `json:"parts"`
}

type functionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

func (m *Model) encode(request llm.Request) (map[string]any, error) {
	var system []json.RawMessage
	var messages []content
	calls := make(map[string]functionCall)
	for _, input := range request.Messages {
		if input.Role == "system" {
			system = append(system, part("text", input.Content))
			continue
		}
		role, parts, err := encodeMessage(input, calls)
		if err != nil {
			return nil, err
		}
		if n := len(messages); n > 0 && messages[n-1].Role == role {
			messages[n-1].Parts = append(messages[n-1].Parts, parts...)
		} else {
			messages = append(messages, content{Role: role, Parts: parts})
		}
	}
	payload := map[string]any{"contents": messages}
	if len(system) > 0 {
		payload["systemInstruction"] = content{Parts: system}
	}
	if len(request.Tools) > 0 {
		var declarations []map[string]any
		for _, tool := range request.Tools {
			declarations = append(declarations, map[string]any{
				"name": tool.Name, "description": tool.Description, "parametersJsonSchema": tool.Parameters,
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": declarations}}
	}
	config := m.generationConfig(request.MaxTokens)
	if len(config) > 0 {
		payload["generationConfig"] = config
	}
	return payload, nil
}

func (m *Model) generationConfig(maxTokens int) map[string]any {
	config := make(map[string]any)
	if maxTokens > 0 {
		config["maxOutputTokens"] = maxTokens
	}
	model := strings.TrimPrefix(m.profile.Model, "models/")
	switch {
	case strings.HasPrefix(model, "gemini-3"), strings.HasPrefix(model, "gemini-4"):
		level := "low"
		if m.profile.Reasoning {
			level = "high"
		}
		config["thinkingConfig"] = map[string]string{"thinkingLevel": level}
	case strings.HasPrefix(model, "gemini-2.5"):
		budget := 0
		if m.profile.Reasoning {
			budget = -1
		} else if strings.HasPrefix(model, "gemini-2.5-pro") {
			budget = 128
		}
		config["thinkingConfig"] = map[string]int{"thinkingBudget": budget}
	}
	return config
}

func part(key string, value any) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{key: value})
	return raw
}

func encodeMessage(input llm.Message, calls map[string]functionCall) (string, []json.RawMessage, error) {
	if input.Role == "tool" {
		call, ok := calls[input.ToolCallID]
		if !ok {
			return "", nil, errors.New("Gemini tool result has no matching call")
		}
		result := map[string]any{"name": call.Name, "response": map[string]string{"output": input.Content}}
		if call.ID != "" {
			result["id"] = call.ID
		}
		return "user", []json.RawMessage{part("functionResponse", result)}, nil
	}
	if input.Role == "assistant" {
		return encodeAssistant(input, calls)
	}
	var parts []json.RawMessage
	if input.Content != "" {
		parts = append(parts, part("text", input.Content))
	}
	for _, image := range input.Images {
		mime, data, err := wire.Image(image)
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, part("inlineData", map[string]string{"mimeType": mime, "data": data}))
	}
	if len(parts) == 0 || input.Role != "user" {
		return "", nil, errors.New("invalid Gemini input message")
	}
	return "user", parts, nil
}

func encodeAssistant(input llm.Message, calls map[string]functionCall) (string, []json.RawMessage, error) {
	var parts []json.RawMessage
	if len(input.ProviderState) == 0 {
		if input.Content != "" {
			parts = append(parts, part("text", input.Content))
		}
		for _, tool := range input.ToolCalls {
			args, err := wire.Object(tool.Arguments)
			if err != nil {
				return "", nil, err
			}
			call := functionCall{ID: tool.ID, Name: tool.Name, Args: args}
			calls[tool.ID] = call
			parts = append(parts, part("functionCall", call))
		}
	} else {
		if json.Unmarshal(input.ProviderState, &parts) != nil || len(parts) == 0 {
			return "", nil, errors.New("invalid Gemini continuation")
		}
		var index int
		for _, raw := range parts {
			var parsed modelPart
			if json.Unmarshal(raw, &parsed) != nil {
				return "", nil, errors.New("invalid Gemini continuation part")
			}
			if parsed.Call != nil {
				if index >= len(input.ToolCalls) {
					return "", nil, errors.New("Gemini continuation is missing a tool call")
				}
				calls[input.ToolCalls[index].ID] = *parsed.Call
				index++
			}
		}
		if index != len(input.ToolCalls) {
			return "", nil, errors.New("Gemini continuation has mismatched tool calls")
		}
	}
	if len(parts) == 0 {
		return "", nil, errors.New("empty Gemini assistant message")
	}
	return "model", parts, nil
}

type modelPart struct {
	Text    string        `json:"text"`
	Thought bool          `json:"thought"`
	Call    *functionCall `json:"functionCall"`
}

func decode(reader io.Reader, emit func(llm.Delta) bool) error {
	var parts []json.RawMessage
	var calls []llm.ToolCall
	return wire.SSE(reader, func(data []byte) (bool, error) {
		var event struct {
			Error    json.RawMessage `json:"error"`
			Feedback struct {
				BlockReason string `json:"blockReason"`
			} `json:"promptFeedback"`
			Candidates []struct {
				Content content `json:"content"`
				Finish  string  `json:"finishReason"`
			} `json:"candidates"`
		}
		if json.Unmarshal(data, &event) != nil || len(event.Error) != 0 && string(event.Error) != "null" {
			return false, errors.New("invalid or failed Gemini stream event")
		}
		if event.Feedback.BlockReason != "" {
			return false, errors.New("Gemini blocked the request")
		}
		if len(event.Candidates) == 0 {
			return false, nil
		}
		candidate := event.Candidates[0]
		for _, raw := range candidate.Content.Parts {
			var parsed modelPart
			if json.Unmarshal(raw, &parsed) != nil {
				return false, errors.New("invalid Gemini model part")
			}
			parts = append(parts, raw)
			if parsed.Call != nil {
				call, err := streamedCall(*parsed.Call, len(calls))
				if err != nil {
					return false, err
				}
				calls = append(calls, call)
			}
			if !parsed.Thought && parsed.Text != "" && !emit(llm.Delta{Text: parsed.Text}) {
				return true, nil
			}
		}
		switch candidate.Finish {
		case "STOP":
			state, _ := json.Marshal(parts)
			emit(llm.Delta{Done: true, ToolCalls: calls, ProviderState: state})
			return true, nil
		case "":
			return false, nil
		default:
			return false, errors.New("Gemini ended without a usable result")
		}
	})
}

func streamedCall(call functionCall, index int) (llm.ToolCall, error) {
	if call.Name == "" {
		return llm.ToolCall{}, errors.New("incomplete Gemini tool call")
	}
	args, err := wire.Object(string(call.Args))
	if err != nil {
		return llm.ToolCall{}, err
	}
	id := call.ID
	if id == "" {
		id = fmt.Sprintf("gemini-call-%d", index+1)
	}
	return llm.ToolCall{ID: id, Name: call.Name, Arguments: string(args)}, nil
}
