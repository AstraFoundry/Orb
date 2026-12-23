package contextindex

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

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
					"query":   map[string]any{"type": "string", "description": "Required subject. Use one distinctive name or term in its original spelling. Every word must appear."},
					"detail":  map[string]any{"type": "string", "description": "Optional clue. For conversations, compare focused matches with the same subject across turns. Otherwise relax only on a miss."},
					"kind":    map[string]any{"type": "string", "enum": kindNames(), "description": "Optional record kind."},
					"speaker": map[string]any{"type": "string", "enum": []string{"user", "orb"}, "description": "For kind turn only. Restrict to a specific speaker when requested."},
					"order":   map[string]any{"type": "string", "enum": []string{"earliest", "latest"}, "description": "For kind turn only. Use only for a time-relative question. Omit for relevance."},
					"limit":   map[string]any{"type": "integer", "description": "Maximum hits to return."},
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
		Speaker string `json:"speaker"`
		Order   string `json:"order"`
		Query   string `json:"query"`
		Detail  string `json:"detail"`
		Kind    string `json:"kind"`
		Limit   int    `json:"limit"`
	}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &input); err != nil {
			return SearchResult(nil), nil
		}
	}
	if note, bad := unknownKind(input.Kind); bad {
		return note, nil
	}
	q := Query{Text: input.Query, Limit: input.Limit, Speaker: input.Speaker, Order: input.Order}
	if input.Kind != "" {
		q.Kinds = []RecordKind{RecordKind(input.Kind)}
	}
	if !q.ValidChronology() || len(Terms(q.Text)) == 0 {
		return SearchResult(nil), nil
	}
	// Keep every source constraint and the entire required subject when a
	// narrower search misses. Never OR together unrelated query fragments.
	refined := q
	if detail := strings.TrimSpace(input.Detail); len(Terms(detail)) > 0 {
		refined.Text += " " + detail
	}
	hits, err := idx.Search(ctx, refined)
	if err == nil && refined.Text != q.Text {
		if len(hits) == 0 {
			hits, err = idx.Search(ctx, q)
		} else if input.Kind == string(KindTurn) {
			// A later question or correction may be the only match for a clue.
			// Pair the focused matches with a bounded timeline for the same
			// subject and speaker. No unrelated term, source or scope may enter.
			hits, err = turnVersions(ctx, idx, q, hits)
		}
	}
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
		var updated string
		if !hit.Record.UpdatedAt.IsZero() {
			updated = hit.Record.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		views = append(views, hitView{
			Updated:  updated,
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
	Updated  string      `json:"updated_at,omitempty"`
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

func turnVersions(ctx context.Context, idx Index, q Query, hits []Hit) ([]Hit, error) {
	limit := q.Limit
	if limit <= 0 || limit > 8 {
		limit = 8
	}
	chronological := q.Order != ""
	if !chronological && limit == 1 {
		return hits[:limit], nil
	}
	if q.Order == "" {
		q.Order = "earliest"
	}
	q.Limit = limit
	timeline, err := idx.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	// A full page of revisions can share wording absent from the source.
	// Interleave both rankings when time was requested, taking the first
	// item from the ordered timeline even for a one-item response.
	merged := make([]Hit, 0, limit)
	add := func(h Hit) {
		if len(merged) < limit && !slices.ContainsFunc(merged, func(v Hit) bool { return v.Record.ID == h.Record.ID }) {
			merged = append(merged, h)
		}
	}
	if !chronological {
		// Keep the strongest focused match first for relevance queries,
		// then reserve room for the original subject evidence even if
		// every focused hit repeats a later description.
		add(hits[0])
		hits = hits[1:]
	}
	for i := 0; i < max(len(timeline), len(hits)) && len(merged) < limit; i++ {
		if i < len(timeline) {
			add(timeline[i])
		}
		if i < len(hits) {
			add(hits[i])
		}
	}
	slices.SortStableFunc(merged, func(a, b Hit) int {
		if q.Order == "latest" {
			return b.Record.UpdatedAt.Compare(a.Record.UpdatedAt)
		}
		return a.Record.UpdatedAt.Compare(b.Record.UpdatedAt)
	})
	return merged, nil
}
