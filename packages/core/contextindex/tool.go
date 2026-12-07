package contextindex

import (
	"context"
	"encoding/json"
	"strings"

	"orb.local/core/realtime"
)

const (
	// ToolName is the realtime recall tool.
	ToolName = "recall_evidence"
	// MissNote is the explicit empty-result contract. Models must not fill it in.
	MissNote = "No matching local Orb record was found. Do not invent history."
)

// RecallTool searches idx and returns found false when nothing matches.
func RecallTool(idx Index) realtime.ToolHandler {
	return realtime.ToolHandler{
		Tool: realtime.Tool{
			Name:        ToolName,
			Description: "Search Orb's own local history. Returns found false when nothing matches. Do not invent past events.",
			Parameters: map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"query"},
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Natural-language search over local Orb records."},
					"kind":  map[string]any{"type": "string", "enum": kindNames(), "description": "Optional record kind."},
					"limit": map[string]any{"type": "integer", "description": "Maximum hits to return."},
				},
			},
		},
		Run: func(ctx context.Context, args json.RawMessage) (any, error) {
			return runRecall(ctx, idx, args)
		},
	}
}

func runRecall(ctx context.Context, idx Index, args json.RawMessage) (any, error) {
	if idx == nil {
		return SearchResult(nil), nil
	}
	var input struct {
		Query string `json:"query"`
		Kind  string `json:"kind"`
		Limit int    `json:"limit"`
	}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &input); err != nil {
			return SearchResult(nil), nil
		}
	}
	if note, bad := unknownKind(input.Kind); bad {
		return note, nil
	}
	q := Query{Text: input.Query, Limit: input.Limit}
	if input.Kind != "" {
		q.Kinds = []RecordKind{RecordKind(input.Kind)}
	}
	hits, err := idx.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	return SearchResult(hits), nil
}

// SearchResult is the tool payload for a search. An empty hit list is found false.
func SearchResult(hits []Hit) any {
	if len(hits) == 0 {
		return map[string]any{"found": false, "hits": []any{}, "note": MissNote}
	}
	views := make([]hitView, 0, len(hits))
	for _, hit := range hits {
		views = append(views, hitView{
			ID:       hit.Record.ID,
			Kind:     hit.Record.Kind,
			Title:    hit.Record.Title,
			Snippet:  hit.Snippet,
			Score:    hit.Score,
			Evidence: hit.Record.Evidence,
			Noise:    hit.Record.Noise,
		})
	}
	return map[string]any{"found": true, "hits": views}
}

// EvidenceResult is the tool payload for a bounded read.
func EvidenceResult(text string) any {
	text = strings.TrimSpace(text)
	if text == "" {
		return map[string]any{"found": false, "note": MissNote}
	}
	return map[string]any{"found": true, "text": text}
}

func unknownKind(kind string) (any, bool) {
	if kind == "" || RecordKind(kind).Valid() {
		return nil, false
	}
	return map[string]any{"found": false, "hits": []any{}, "note": "Unknown record kind."}, true
}

type hitView struct {
	ID       string      `json:"id"`
	Kind     RecordKind  `json:"kind"`
	Title    string      `json:"title,omitempty"`
	Snippet  string      `json:"snippet,omitempty"`
	Score    float64     `json:"score"`
	Evidence EvidenceRef `json:"evidence"`
	Noise    bool        `json:"noise,omitempty"`
}

func kindNames() []string {
	return []string{
		string(KindTurn), string(KindEntry), string(KindTool), string(KindDiff),
		string(KindGoal), string(KindPost), string(KindComment),
	}
}
