package contextindex

import (
	"context"
	"time"
)

// EvidenceRef points at a bounded Orb record. EntryStart and EntryEnd are
// inclusive sequence numbers in that session.
type EvidenceRef struct {
	GoalID     string   `json:"goal_id,omitempty"`
	SessionID  string   `json:"session_id,omitempty"`
	PostID     string   `json:"post_id,omitempty"`
	EntryStart int      `json:"entry_start,omitempty"`
	EntryEnd   int      `json:"entry_end,omitempty"`
	FilePaths  []string `json:"file_paths,omitempty"`
}

// RecordKind is the Orb record a row represents.
type RecordKind string

const (
	KindTurn    RecordKind = "turn"
	KindEntry   RecordKind = "entry"
	KindTool    RecordKind = "tool"
	KindDiff    RecordKind = "diff"
	KindGoal    RecordKind = "goal"
	KindPost    RecordKind = "post"
	KindComment RecordKind = "comment"
)

// Valid reports whether kind is one of the Orb record kinds.
func (k RecordKind) Valid() bool {
	switch k {
	case KindTurn, KindEntry, KindTool, KindDiff, KindGoal, KindPost, KindComment:
		return true
	default:
		return false
	}
}

// Record is one indexed Orb record.
type Record struct {
	ID        string      `json:"id"`
	Kind      RecordKind  `json:"kind"`
	Title     string      `json:"title,omitempty"`
	Body      string      `json:"body,omitempty"`
	Files     []string    `json:"files,omitempty"`
	Evidence  EvidenceRef `json:"evidence"`
	Noise     bool        `json:"noise,omitempty"`
	UpdatedAt time.Time   `json:"updated_at,omitempty"`
}

// Query is a local search. Empty Kinds, GoalID, and SessionID do not filter.
type Query struct {
	Text      string
	Kinds     []RecordKind
	GoalID    string
	SessionID string
	Limit     int
	// Speaker and Order apply to conversation turns before truncation.
	// The title of each KindTurn is its authoritative speaker.
	Speaker string
	Order   string
}

// ValidChronology keeps attribution and temporal ordering local to turns.
func (q Query) ValidChronology() bool {
	if q.Speaker == "" && q.Order == "" {
		return true
	}
	return len(q.Kinds) == 1 && q.Kinds[0] == KindTurn &&
		(q.Speaker == "" || q.Speaker == "user" || q.Speaker == "orb") &&
		(q.Order == "" || q.Order == "earliest" || q.Order == "latest")
}

// Hit is one ranked search result.
// Score is negated FTS5 bm25, so a larger value is a stronger text match.
// Search still returns routine noise rows after ordinary records.
type Hit struct {
	Record  Record  `json:"record"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
}

// Index stores and recalls Orb's own records.
type Index interface {
	Upsert(context.Context, Record) error
	Search(context.Context, Query) ([]Hit, error)
	ReadEvidence(context.Context, EvidenceRef) (string, error)
}
