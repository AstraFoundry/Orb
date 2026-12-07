package domain

import "time"

type GoalID string
type GoalStatus string

const (
	GoalActive          GoalStatus = "active"
	GoalNeedsYou        GoalStatus = "needs-you"
	GoalWaitingExternal GoalStatus = "waiting-external"
	GoalCompleted       GoalStatus = "completed"
	GoalArchived        GoalStatus = "archived"
)

// EvidenceRef identifies an inclusive range in a session timeline.
type EvidenceRef struct {
	GoalID     GoalID    `json:"goalId,omitempty"`
	SessionID  SessionID `json:"sessionId"`
	EntryStart int       `json:"entryStart"`
	EntryEnd   int       `json:"entryEnd"`
	FilePaths  []string  `json:"filePaths,omitempty"`
}

type Goal struct {
	ID             GoalID
	Title          string
	Brief          string
	Status         GoalStatus
	StatusDetail   string
	SessionIDs     []SessionID
	TriggerIDs     []TriggerID
	WorktreePath   string
	WorktreeBranch string
	Corrections    []string
	Muted          bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
