package runtime

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/memory"
	"orb.local/core/realtime"
)

// The current utterance is already searchable before the model runs. Never
// allow the question to double as evidence of its own premise. Scope the
// exclusion to the actual current turn, preserving older identical turns.
type voiceHistory struct {
	contextindex.Index
	engine *engine
}

func (v voiceHistory) Search(ctx context.Context, q contextindex.Query) ([]contextindex.Hit, error) {
	var current string
	turn, ok := realtime.ToolTurnFrom(ctx)
	if ok && turn.User {
		v.engine.mu.Lock()
		for i := len(v.engine.turns) - 1; i >= 0; i-- {
			t := v.engine.turns[i]
			if t.Speaker == domain.SpeakerUser {
				if turn.MatchesUserText(t.Text) {
					current = string(t.ID)
				}
				break
			}
		}
		v.engine.mu.Unlock()
	}
	limit := q.Limit
	if limit <= 0 || limit > 8 {
		limit = 8
	}
	// Redacted hits and the current question must not crowd out
	// eligible evidence. Oversample locally, then enforce the delivery cap.
	q.Limit = min(50, 4*limit+1)
	hits, err := v.Index.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	eligible := make([]contextindex.Hit, 0, len(hits))
	for _, h := range hits {
		if h.Record.Kind == contextindex.KindTurn && h.Record.ID == current || !memory.SafeForRecall(h.Record.Title, h.Record.Body, h.Snippet, strings.Join(h.Record.Evidence.FilePaths, " ")) {
			continue
		}
		eligible = append(eligible, h)
	}
	out := eligible[:min(limit, len(eligible))]
	if limit > 1 && len(q.Kinds) == 1 && q.Kinds[0] == contextindex.KindTurn && q.Order == "" && q.Speaker == "" {
		out = mixedTurnHistory(eligible, limit)
	}
	if t := v.engine.trace; t != nil {
		kind := "any"
		if len(q.Kinds) == 1 && q.Kinds[0].Valid() {
			kind = string(q.Kinds[0])
		}
		userTurns := 0
		for _, h := range out {
			if h.Record.Kind == contextindex.KindTurn && h.Record.Title == string(domain.SpeakerUser) {
				userTurns++
			}
		}
		t.log.Info("memory_search", "at_us", t.tick(time.Now()), "response", traceID(turn.ResponseID),
			"call", traceID(turn.CallID), "kind", kind, "terms", len(contextindex.Terms(q.Text)),
			"matched", len(hits), "eligible", len(eligible), "returned", len(out), "user_turns", userTurns, "attributed", q.Speaker != "", "ordered", q.Order != "", "saturated", len(hits) == q.Limit)
	}
	return out, nil
}

// Match the drawing trace's metadata-only policy. Never send a memory
// result to a plugin as a generic tool summary.
func (t *computerTrace) memoryTool(h realtime.ToolHandler) realtime.ToolHandler {
	if t == nil {
		return h
	}
	run := h.Run
	h.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
		result, err := run(ctx, raw)
		var op struct{ Action, Document, Query, Subject string }
		_ = json.Unmarshal(raw, &op)
		if h.Tool.Name == contextindex.ToolName {
			op.Action = "search"
		} else if op.Document == "" && op.Action == "read" {
			op.Document = "all"
		}
		status := "failed"
		if err == nil {
			switch value := result.(type) {
			case map[string]any:
				switch {
				case value["found"] == true || value["status"] == "ok":
					status = "found"
				case value["found"] == false || value["status"] == "not_found":
					status = "miss"
				case value["status"] == "unchanged":
					status = "unchanged"
				case value["status"] == "updated":
					status = "updated"
				}
			case map[string]string:
				if value["status"] == "rejected" {
					status = "rejected"
				}
			}
		}
		turn, _ := realtime.ToolTurnFrom(ctx)
		t.log.Info("memory_result", "at_us", t.tick(time.Now()), "response", traceID(turn.ResponseID), "call", traceID(turn.CallID), "operation", allowed(op.Action, "search read append replace"), "status", status, "document", allowed(op.Document, "user memory all"), "query_terms", len(contextindex.Terms(op.Query)), "subject_scoped", op.Subject != "")
		return result, err
	}
	return h
}

// Mixed conversations contain both first-party statements and generated
// claims. BM25 can rank every short acknowledgment ahead of the original.
// Keep the best assistant match, prioritize user statements and fill the
// rest by relevance. Project the selected evidence in chronological order.
// Work exclusively on filtered hits from the original bounded query.
func mixedTurnHistory(ranked []contextindex.Hit, limit int) []contextindex.Hit {
	var statements, replies []contextindex.Hit
	for _, hit := range ranked {
		if hit.Record.Title == string(domain.SpeakerUser) {
			statements = append(statements, hit)
		} else {
			replies = append(replies, hit)
		}
	}
	reserve := min(1, len(replies))
	selected := statements[:min(len(statements), limit-reserve)]
	selected = append(selected, replies[:min(len(replies), limit-len(selected))]...)
	slices.SortStableFunc(selected, func(a, b contextindex.Hit) int { return a.Record.UpdatedAt.Compare(b.Record.UpdatedAt) })
	return selected
}
