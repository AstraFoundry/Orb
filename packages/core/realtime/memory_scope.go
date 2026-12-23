package realtime

import (
	"strings"
	"unicode/utf8"

	"orb.local/core/llm"
)

func memoryTool(name string) bool {
	return name == "memory" || name == "recall_evidence"
}

// MemoryScopeAllows validates the local capability at proposal and dispatch.
// The provider cannot combine a retrieval with any edit or other tool.
func MemoryScopeAllows(mode, name string, raw []byte) bool {
	switch {
	case mode == "recall" && name == "recall_evidence":
		var query struct {
			Query, Kind, Detail, Speaker, Order string
			Limit                               int
		}
		return llm.DecodeProposal(raw, &query, "query", "kind", "limit", "detail", "speaker", "order") &&
			(query.Speaker == "" && query.Order == "" || query.Kind == "turn" &&
				(query.Speaker == "" || query.Speaker == "user" || query.Speaker == "orb") &&
				(query.Order == "" || query.Order == "earliest" || query.Order == "latest")) &&
			strings.TrimSpace(query.Query) != "" && utf8.RuneCountInString(query.Query)+utf8.RuneCountInString(query.Detail) <= 256 && query.Limit >= 0 && query.Limit <= 50
	case (mode == "saved_memory" || mode == "remember") && name == "memory":
		var input struct {
			Action, Document, Query, Content, Subject string
			Old                                       string  `json:"old_text"`
			New                                       *string `json:"new_text"`
		}
		if !llm.DecodeProposal(raw, &input, "action", "document", "query", "content", "old_text", "new_text", "subject") {
			return false
		}
		switch input.Action {
		case "read":
			var fields map[string]any
			return llm.DecodeProposal(raw, &fields, "action", "document", "query", "subject") &&
				(fields["query"] == nil || strings.TrimSpace(input.Query) != "") &&
				(fields["subject"] == nil || strings.TrimSpace(input.Subject) != "") &&
				utf8.RuneCountInString(input.Query)+utf8.RuneCountInString(input.Subject) <= 256
		case "append":
			return mode == "remember" && llm.DecodeProposal(raw, &input, "action", "document", "content") && strings.TrimSpace(input.Content) != ""
		case "replace":
			return mode == "remember" && llm.DecodeProposal(raw, &input, "action", "document", "old_text", "new_text") && strings.TrimSpace(input.Old) != "" && input.New != nil
		}
	}
	return false
}
