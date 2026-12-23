package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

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
					"query":    field("Optional topical clues for read."),
					"subject":  field("Optional exact entity name for read. Every returned line must refer to it. Omit for generic topics."),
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
		Subject string  `json:"subject"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return memoryFailure("invalid_memory_action"), nil
	}
	if input.Action == "read" {
		// Omitted filters allow an explicit library overview. Blank or null
		// filters may not silently widen a requested topical read.
		var fields map[string]json.RawMessage
		if json.Unmarshal(args, &fields) != nil || fields["query"] != nil && strings.TrimSpace(input.Query) == "" || fields["subject"] != nil && strings.TrimSpace(input.Subject) == "" {
			return memoryFailure("invalid_memory_filter"), nil
		}
		return s.readTool(ctx, library, input.Scope, input.Query, input.Subject)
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
		if strings.ContainsAny(proposed+input.Old, "\r\n\x00") || proposed != "" && strings.TrimSpace(proposed) == "" {
			return memoryFailure("invalid_memory_edit"), nil
		}
		change.wholeLine = true
		change.Edits = []Edit{{Old: input.Old, New: proposed}}
	default:
		return memoryFailure("invalid_memory_action"), nil
	}
	if sensitive.MatchString(proposed) {
		return memoryFailure("sensitive_memory"), nil
	}
	changed, err := s.apply(ctx, library, change)
	if err != nil {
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
	if !changed {
		return map[string]any{"status": "unchanged", "changed": false}, nil
	}
	// Service.apply has committed the revision. Distinguish this durable
	// effect from finding text in a read, without echoing private content.
	effect := "added"
	if input.Action == "replace" {
		effect = "replaced"
		if clean(proposed) == "" {
			effect = "removed"
		}
	}
	return map[string]any{"status": "updated", "changed": true, "durable_change": effect}, nil
}

func (s Service) readTool(ctx context.Context, library, scope, query, subject string) (any, error) {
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
		text := withoutSensitiveLines(visible(doc.Markdown))
		if strings.TrimSpace(query) != "" || subject != "" {
			text = matchingLines(text, query, subject)
		}
		// The model can quote a returned line as the exact source of a
		// replacement. A clipped prefix is never an eligible line.
		if utf8.RuneCountInString(text) > injectionLimit {
			var bounded strings.Builder
			remaining := injectionLimit
			for line := range strings.SplitSeq(text, "\n") {
				n := utf8.RuneCountInString(line)
				if n > remaining {
					continue
				}
				if bounded.Len() > 0 {
					bounded.WriteByte('\n')
				}
				bounded.WriteString(line)
				remaining -= n + 1
			}
			text = strings.TrimSpace(bounded.String())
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

// A document can hold many adjacent, unrelated bullets. Keep only the
// strongest matching lines for a topical read. The model may supply the
// original name and a paraphrase together. A punctuation-only query never
// exposes the whole document.
func matchingLines(markdown, query, subject string) string {
	// A named entity is a required scope, never an extra relevance point.
	// Keep all subject matches when other descriptors are paraphrases.
	if subject != "" && len(queryTerms(subject)) == 0 {
		return ""
	}
	subject = strings.ToLower(strings.TrimSpace(subject))
	terms := queryTerms(query)
	var best int
	var hits []string
	const maxLines = 8
	for line := range strings.SplitSeq(markdown, "\n") {
		lower := strings.ToLower(line)
		score := 0
		if subject != "" {
			if !containsEntity(lower, subject) {
				continue
			}
			// Topic clues can describe an obsolete version more literally than
			// a correction. Preserve the document order of scoped evidence.
			hits = append(hits, line)
			if len(hits) > maxLines {
				hits = hits[1:]
			}
			continue
		}
		for _, term := range terms {
			if strings.Contains(lower, term) {
				score++
			}
		}
		if score == 0 || score < best {
			continue
		}
		if score > best {
			hits = hits[:0]
			best = score
		}
		if len(hits) < maxLines {
			hits = append(hits, line)
		}
	}
	return strings.Join(hits, "\n")
}

func memoryFailure(code string) map[string]string {
	return map[string]string{"status": "rejected", "error": code}
}

// A short Latin identifier must not pick a longer identifier sharing
// its prefix. Languages without word spaces can embed a name directly.
func containsEntity(line, entity string) bool {
	word := func(r rune) bool { return unicode.Is(unicode.Latin, r) || unicode.IsNumber(r) }
	first, _ := utf8.DecodeRuneInString(entity)
	last, _ := utf8.DecodeLastRuneInString(entity)
	for {
		prefix, suffix, found := strings.Cut(line, entity)
		if !found {
			return false
		}
		prev, _ := utf8.DecodeLastRuneInString(prefix)
		next, _ := utf8.DecodeRuneInString(suffix)
		if (!word(first) || !word(prev)) && (!word(last) || !word(next)) {
			return true
		}
		line = suffix
	}
}
