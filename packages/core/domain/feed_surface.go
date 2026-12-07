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
	CreatedAt    time.Time     `json:"createdAt"`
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
