package surface

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
)

type Comment struct {
	domain.FeedComment
	Depth    int    `json:"depth"`
	Sequence uint64 `json:"sequence"`
}

type CommentThread struct {
	CardID         string    `json:"cardId,omitempty"`
	AnchorRevision int64     `json:"anchorRevision,omitempty"`
	ID             string    `json:"id"`
	BlockID        string    `json:"blockId,omitempty"`
	Quote          string    `json:"quote,omitempty"`
	Comments       []Comment `json:"comments"`
}

type CommentState struct {
	Snapshot uint64          `json:"snapshot"`
	Threads  []CommentThread `json:"threads"`
}

type AddCommentOptions struct {
	Intent         string // trusted fingerprint of a human request for idempotent delivery
	CardID         string
	AnchorRevision int64
	BlockID        string
	Quote          string
	// UserTriggered comes from trusted runtime dispatch, never agent input.
	UserTriggered bool
}

// ReadComments returns full threads with activity after snapshot. A reader
// acknowledges the returned snapshot after processing those threads.
func (state CommentState) ReadComments(snapshot uint64) CommentState {
	result := CommentState{Snapshot: state.Snapshot, Threads: []CommentThread{}}
	for _, thread := range state.Threads {
		if count := len(thread.Comments); count > 0 && thread.Comments[count-1].Sequence > snapshot {
			thread.Comments = slices.Clone(thread.Comments)
			for i := range thread.Comments {
				refs := slices.Clone(thread.Comments[i].EvidenceRefs)
				for j := range refs {
					refs[j].FilePaths = slices.Clone(refs[j].FilePaths)
				}
				thread.Comments[i].EvidenceRefs = refs
			}
			result.Threads = append(result.Threads, thread)
		}
	}
	return result
}

func (state *CommentState) AddComment(comment domain.FeedComment, opts AddCommentOptions) (Comment, error) {
	if strings.TrimSpace(comment.Text) == "" {
		return Comment{}, fmt.Errorf("%w: comment text is required", ErrInvalid)
	}
	if !slices.Contains([]domain.CommentRole{domain.CommentHuman, domain.CommentExecutor, domain.CommentReviewer, domain.CommentWatcher}, comment.Role) {
		return Comment{}, fmt.Errorf("%w: unsupported comment role", ErrInvalid)
	}

	threadIndex := -1
	var parent Comment
	for i, thread := range state.Threads {
		for _, previous := range thread.Comments {
			if comment.ID != "" && previous.ID == comment.ID {
				return Comment{}, fmt.Errorf("%w: comment already exists", ErrConflict)
			}
			if comment.ParentID != "" && previous.ID == comment.ParentID {
				threadIndex, parent = i, previous
			}
		}
	}
	if comment.ParentID != "" && threadIndex == -1 {
		return Comment{}, fmt.Errorf("%w: comment parent is missing", ErrInvalid)
	}
	if comment.Role != domain.CommentHuman && threadIndex != -1 && parent.Role != domain.CommentHuman && !opts.UserTriggered {
		return Comment{}, fmt.Errorf("%w: an agent reply to another agent requires an explicit user request", ErrConflict)
	}
	if comment.ID == "" {
		comment.ID = rand.Text()
	}
	if comment.CreatedAt.IsZero() {
		comment.CreatedAt = time.Now().UTC()
	}
	if threadIndex == -1 {
		threadIndex = len(state.Threads)
		state.Threads = append(state.Threads, CommentThread{ID: comment.ID, CardID: opts.CardID, AnchorRevision: opts.AnchorRevision, BlockID: opts.BlockID, Quote: opts.Quote})
	}
	state.Snapshot++
	added := Comment{FeedComment: comment, Depth: 1, Sequence: state.Snapshot}
	state.Threads[threadIndex].Comments = append(state.Threads[threadIndex].Comments, added)
	return added, nil
}
