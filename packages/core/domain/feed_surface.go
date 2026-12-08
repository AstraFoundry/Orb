package domain

import (
	"encoding/json"
	"time"
)

type FeedRank string

const (
	FeedBlocking FeedRank = "blocking"
	FeedSpeak    FeedRank = "speak"
	FeedQuiet    FeedRank = "quiet"
)

type PostID string
type PostKind string

const (
	PostDeliverable PostKind = "deliverable"
	PostBrief       PostKind = "brief"
	PostWatch       PostKind = "watch"
	PostIdea        PostKind = "idea"
)

type VisualKind string

const (
	VisualNone       VisualKind = "none"
	VisualDiffStat   VisualKind = "diff-stat"
	VisualMetric     VisualKind = "metric"
	VisualScreenshot VisualKind = "screenshot"
	VisualQuote      VisualKind = "quote"
)

type CommentRole string

const (
	CommentExecutor CommentRole = "executor"
	CommentReviewer CommentRole = "reviewer"
	CommentWatcher  CommentRole = "watcher"
	CommentHuman    CommentRole = "human"
)

type FeedComment struct {
	ID           string        `json:"id"`
	ParentID     string        `json:"parentId,omitempty"`
	AgentID      AgentID       `json:"agentId,omitempty"`
	Role         CommentRole   `json:"role"`
	Text         string        `json:"text"`
	EvidenceRefs []EvidenceRef `json:"evidenceRefs,omitempty"`
	// Ask is a decision Orb puts to the user in this comment: a permission a
	// branch waits on, answered with one tap or a reply in its thread.
	Ask       *CommentAsk `json:"ask,omitempty"`
	CreatedAt time.Time   `json:"createdAt"`
}

// CommentAsk is a decision in a comment (ADR 014). Its options are the
// agent's own (allow once, allow always, reject); Detail is the literal
// command, path or URL, shown as code. The answer goes through
// PostAnswer with ID as the ask id.
type CommentAsk struct {
	ID          string         `json:"id"`
	Detail      string         `json:"detail,omitempty"`
	Options     []CommentReply `json:"options"`
	Recommended string         `json:"recommended,omitempty"`
	// Answered is the option's value once decided, by tap, reply or voice;
	// Expired is set when the work moved on without an answer.
	Answered string `json:"answered,omitempty"`
	Expired  bool   `json:"expired,omitempty"`
}

// CommentReply is one way to answer a comment's ask.
type CommentReply struct {
	Value string `json:"value"`
	Label string `json:"label"`
	// Kind is allow-once, allow-always or reject.
	Kind string `json:"kind,omitempty"`
}

type FeedPost struct {
	ID           PostID
	TopicKey     string
	GoalID       GoalID
	Kind         PostKind
	Rank         FeedRank
	Headline     string
	Takeaways    []string
	Body         string
	Why          string
	VisualKind   VisualKind
	VisualJSON   json.RawMessage
	EvidenceRefs []EvidenceRef
	Comments     []FeedComment
	Pinned       bool
	Muted        bool
	UpdatedAt    time.Time
	CreatedAt    time.Time
}
