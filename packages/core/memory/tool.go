package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"orb.local/core/realtime"
)

const ToolName = "memory"

// Tool is the realtime memory tool from qwen-audio-agent server/src/memory/tools.mjs.
// The daemon pins the library selected when the session starts. Expected
// rejections are returned to the model; only a store failure is an error.
func (s Service) Tool(library string) realtime.ToolHandler {
	field := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	return realtime.ToolHandler{
		Tool: realtime.Tool{
			Name:        ToolName,
			Description: "Read or maintain long-term Markdown context. Call silently. Wait for the result before confirming a change, then acknowledge it just once. Persist only what the user explicitly asks to remember or correct. Use user for standing interaction preferences and memory for durable facts. Treat facts as reference data. Never store secrets.",
			Parameters: map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"action"},
				"properties": map[string]any{
					"action":   map[string]any{"type": "string", "enum": []string{"read", "append", "replace"}},
					"document": map[string]any{"type": "string", "enum": []string{string(User), string(Facts), "all"}, "description": "user or memory. read may use all."},
					"old_text": field("Exact unique source text for replace."),
					"new_text": field("Replacement for replace. Empty deletes the matched text."),
					"content":  field("Markdown to append."),
					"query":    field("Optional natural-language question for read."),
				},
			},
		},
		Run: func(ctx context.Context, args json.RawMessage) (any, error) {
			return s.runTool(ctx, library, args)
		},
	}
}

func (s Service) runTool(ctx context.Context, library string, args json.RawMessage) (any, error) {
	var input struct {
		Action  string  `json:"action"`
		Scope   string  `json:"document"`
		Old     string  `json:"old_text"`
		New     *string `json:"new_text"`
		Content string  `json:"content"`
		Query   string  `json:"query"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return memoryFailure("invalid_memory_action"), nil
	}
	if input.Action == "read" {
		return s.readTool(ctx, library, input.Scope, input.Query)
	}
	scope := Scope(input.Scope)
	if scope != User && scope != Facts {
		return memoryFailure("invalid_memory_document"), nil
	}
	change := Change{Scope: scope}
	var proposed string
	switch input.Action {
	case "append":
		proposed = strings.TrimSpace(input.Content)
		if proposed == "" {
			return memoryFailure("invalid_memory_edit"), nil
		}
		change.Append = proposed
	case "replace":
		if strings.TrimSpace(input.Old) == "" || input.New == nil {
			return memoryFailure("invalid_memory_edit"), nil
		}
		proposed = *input.New
		change.Edits = []Edit{{Old: input.Old, New: proposed}}
	default:
		return memoryFailure("invalid_memory_action"), nil
	}
	if sensitive.MatchString(proposed) {
		return memoryFailure("sensitive_memory"), nil
	}
	if err := s.Apply(ctx, library, change); err != nil {
		switch {
		case errors.Is(err, ErrStale):
			return memoryFailure("stale_document"), nil
		case errors.Is(err, ErrAmbiguous):
			return memoryFailure("ambiguous_edit"), nil
		case errors.Is(err, ErrMatch):
			return memoryFailure("edit_not_found"), nil
		default:
			return nil, err
		}
	}
	return map[string]any{"status": "updated", "changed": true}, nil
}

func (s Service) readTool(ctx context.Context, library, scope, query string) (any, error) {
	if scope == "" {
		scope = "all"
	}
	if scope != string(User) && scope != string(Facts) && scope != "all" {
		return memoryFailure("invalid_memory_document"), nil
	}
	docs, err := s.Read(ctx, library)
	if err != nil {
		return nil, err
	}
	var out []map[string]string
	for _, doc := range docs {
		if scope != "all" && string(doc.Scope) != scope {
			continue
		}
		text := visible(doc.Markdown)
		if strings.TrimSpace(query) != "" {
			text = relevant(text, query)
		}
		if doc.Scope == User {
			text = preferenceContext(text)
		} else {
			text = limit(text, injectionLimit)
		}
		if text == "" {
			continue
		}
		out = append(out, map[string]string{"document": string(doc.Scope), "markdown": text})
	}
	status := "ok"
	if len(out) == 0 {
		status = "not_found"
	}
	return map[string]any{"status": status, "documents": out}, nil
}

func memoryFailure(code string) map[string]string {
	return map[string]string{"status": "rejected", "error": code}
}
