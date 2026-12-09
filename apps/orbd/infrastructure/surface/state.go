package surface

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
)

type GoalSessions struct {
	SessionIDs []domain.SessionID `json:"sessionIds"`
	TriggerIDs []domain.TriggerID `json:"triggerIds,omitempty"`
}

// GoalTasksState is the goal detail's tasks field: branch tasks and the
// requests the superagent folded into the goal.
type GoalTasksState struct {
	Tasks    []domain.GoalTask    `json:"tasks"`
	Requests []domain.GoalRequest `json:"requests"`
}

// goalTasksFile is the on-disk .state/tasks.json. Owner, archive, and mute
// are server bookkeeping and are not part of the detail's tasks object.
type goalTasksFile struct {
	GoalTasksState
	Owner      string             `json:"owner,omitempty"`
	Archived   bool               `json:"archived,omitempty"`
	Muted      bool               `json:"muted,omitempty"`
	TriggerIDs []domain.TriggerID `json:"triggerIds,omitempty"`
}

type GoalWorktree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

type PostDelivery struct {
	Pinned   bool      `json:"pinned"`
	Muted    bool      `json:"muted"`
	SpokenAt time.Time `json:"spokenAt,omitzero"`
}

type diskComments struct {
	contract.CommentState
	Rank domain.FeedRank `json:"rank,omitempty"`
	// Composed are the composer events written into the post's body rather
	// than its comments, so a retried event does not come back as a comment.
	Composed []string `json:"composed,omitempty"`
}

func loadRuntimeState(root *os.Root, detail *Detail) error {
	if detail.Kind == contract.Goal {
		var file goalTasksFile
		present, err := readStatePresent(root, "tasks.json", &file)
		if err != nil {
			return err
		}
		if present {
			if file.Tasks == nil {
				file.Tasks = []domain.GoalTask{}
			}
			if file.Requests == nil {
				file.Requests = []domain.GoalRequest{}
			}
			state := file.GoalTasksState
			detail.Tasks = &state
			detail.goalOwner = file.Owner
			detail.goalArchived = file.Archived
			detail.goalMuted = file.Muted
			applyGoalStatus(detail, file)
		}
		if err := readState(root, "sessions.json", &detail.Sessions); err != nil {
			return err
		}
		return readState(root, "worktree.json", &detail.Worktree)
	}
	return readState(root, "delivery.json", &detail.Delivery)
}

// applyGoalStatus sets the summary status from branch tasks. A goal the user
// archived, or muted, keeps that choice instead of a derived status.
func applyGoalStatus(detail *Detail, file goalTasksFile) {
	muted := file.Muted || strings.EqualFold(strings.TrimSpace(detail.Document.Attrs["muted"]), "true")
	if file.Archived || (detail.Status == domain.GoalArchived && len(file.Tasks) == 0) {
		detail.Status = domain.GoalArchived
		detail.goalArchived = true
		return
	}
	if muted {
		return
	}
	detail.Status = domain.GoalStatusOf(file.Tasks)
}

func (s *Store) SetGoalSessions(id domain.GoalID, state GoalSessions) error {
	return s.setRuntimeState(Target{Kind: contract.Goal, ID: string(id)}, "sessions.json", state)
}

func (s *Store) SetGoalWorktree(id domain.GoalID, state GoalWorktree) error {
	return s.setRuntimeState(Target{Kind: contract.Goal, ID: string(id)}, "worktree.json", state)
}

func (s *Store) SetPostDelivery(id domain.PostID, state PostDelivery) error {
	return s.setRuntimeState(Target{Kind: contract.Post, ID: string(id)}, "delivery.json", state)
}

func (s *Store) setRuntimeState(target Target, filename string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(target, false)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, _, err := readDocument(root, target); err != nil {
		return err
	}
	if err := writeState(root, filename, value); err != nil {
		return err
	}
	s.publish(Update{Target: target, Type: "state"})
	return nil
}

func (s *Store) AddComment(target Target, comment domain.FeedComment, opts contract.AddCommentOptions) (contract.Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addComment(target, comment, opts, "")
}

func (s *Store) addComment(target Target, comment domain.FeedComment, opts contract.AddCommentOptions, rank domain.FeedRank) (contract.Comment, error) {
	root, err := s.openTarget(target, false)
	if err != nil {
		return contract.Comment{}, err
	}
	defer root.Close()
	doc, _, err := readDocument(root, target)
	if err != nil {
		return contract.Comment{}, err
	}
	if len(comment.Text) > 64<<10 || len(opts.Quote) > 8<<10 {
		return contract.Comment{}, fmt.Errorf("%w: comment is too long", contract.ErrInvalid)
	}
	if opts.BlockID != "" || opts.Quote != "" {
		block, ok := doc.Block(opts.BlockID)
		if !ok || !strings.Contains(block.PlainText(), opts.Quote) || comment.ParentID != "" {
			return contract.Comment{}, fmt.Errorf("%w: use a current block and quote when starting an annotation", contract.ErrInvalid)
		}
	}
	comment.EvidenceRefs = slices.Clone(comment.EvidenceRefs)
	for i := range comment.EvidenceRefs {
		ref := &comment.EvidenceRefs[i]
		if ref.GoalID == "" {
			if target.Kind == contract.Goal {
				ref.GoalID = domain.GoalID(target.ID)
			} else {
				ref.GoalID = domain.GoalID(doc.Attrs["goal"])
			}
		}
		if !contract.ValidEvidenceRef(*ref) || !s.evidenceExists(*ref) {
			return contract.Comment{}, &CheckError{Issues: []contract.Issue{{Message: "Comment evidence does not exist."}}}
		}
	}
	var state diskComments
	if err := readState(root, "comments.json", &state); err != nil {
		return contract.Comment{}, err
	}
	added, err := state.AddComment(comment, opts)
	if err != nil {
		return contract.Comment{}, err
	}
	if rankPriority(rank) > rankPriority(state.Rank) {
		state.Rank = rank
	}
	if err := writeState(root, "comments.json", state); err != nil {
		return contract.Comment{}, err
	}
	s.publish(Update{Target: target, Type: "comment"})
	return added, nil
}

// markComposed records that an event became the post's body. The caller
// holds s.mu.
func (s *Store) markComposed(target Target, eventID string) error {
	root, err := s.openTarget(target, false)
	if err != nil {
		return err
	}
	defer root.Close()
	var state diskComments
	if err := readState(root, "comments.json", &state); err != nil {
		return err
	}
	if slices.Contains(state.Composed, eventID) {
		return nil
	}
	state.Composed = append(state.Composed, eventID)
	return writeState(root, "comments.json", state)
}

// composed reports whether an event already became the post's body. The
// caller holds s.mu.
func (s *Store) composed(target Target, eventID string) (bool, error) {
	root, err := s.openTarget(target, false)
	if err != nil {
		return false, err
	}
	defer root.Close()
	var state diskComments
	if err := readState(root, "comments.json", &state); err != nil {
		return false, err
	}
	return slices.Contains(state.Composed, eventID), nil
}

// SetCommentAsk updates the decision carried on one comment. The desktop
// reads that ask from the comment, not from the document.
func (s *Store) SetCommentAsk(target Target, commentID string, ask *domain.CommentAsk) error {
	if strings.TrimSpace(commentID) == "" || ask == nil {
		return fmt.Errorf("%w: comment ask is missing", contract.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(target, false)
	if err != nil {
		return err
	}
	defer root.Close()
	var state diskComments
	if err := readState(root, "comments.json", &state); err != nil {
		return err
	}
	found := false
	for i := range state.Threads {
		for j := range state.Threads[i].Comments {
			if state.Threads[i].Comments[j].ID != commentID {
				continue
			}
			next := *ask
			next.Options = append([]domain.CommentReply(nil), ask.Options...)
			state.Threads[i].Comments[j].Ask = &next
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%w: comment is missing", contract.ErrInvalid)
	}
	if err := writeState(root, "comments.json", state); err != nil {
		return err
	}
	s.publish(Update{Target: target, Type: "comment"})
	return nil
}

func (s *Store) SaveAnswer(target Target, id, value string, status contract.AnswerStatus) (contract.AskAnswer, error) {
	answer, _, err := s.saveAnswer(target, id, value, status)
	return answer, err
}

func (s *Store) saveAnswer(target Target, id, value string, status contract.AnswerStatus) (contract.AskAnswer, bool, error) {
	return s.updateAnswer(target, func(doc contract.Document, answers contract.Answers) (contract.AskAnswer, bool, error) {
		previous := answers[id]
		answer, err := answers.Save(doc, id, value, status, time.Now())
		return answer, err == nil && answer != previous, err
	})
}

func (s *Store) SettleAnswer(target Target, id, note string) (contract.AskAnswer, error) {
	answer, _, err := s.updateAnswer(target, func(_ contract.Document, answers contract.Answers) (contract.AskAnswer, bool, error) {
		answer, err := answers.Settle(id, note, time.Now())
		return answer, err == nil, err
	})
	return answer, err
}

// RecordSettled writes a settled answer directly. changed is false when the
// stored choice is already the one requested.
func (s *Store) RecordSettled(target Target, id, value, note string) (contract.AskAnswer, bool, error) {
	return s.updateAnswer(target, func(_ contract.Document, answers contract.Answers) (contract.AskAnswer, bool, error) {
		previous := answers[id]
		answer, err := answers.RecordSettled(id, value, note, time.Now())
		if err != nil {
			return contract.AskAnswer{}, false, err
		}
		return answer, answer != previous, nil
	})
}

func (s *Store) updateAnswer(target Target, apply func(contract.Document, contract.Answers) (contract.AskAnswer, bool, error)) (contract.AskAnswer, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(target, false)
	if err != nil {
		return contract.AskAnswer{}, false, err
	}
	defer root.Close()
	doc, _, err := readDocument(root, target)
	if err != nil {
		return contract.AskAnswer{}, false, err
	}
	answers := make(contract.Answers)
	if err := readState(root, "answers.json", &answers); err != nil {
		return contract.AskAnswer{}, false, err
	}
	if answers == nil {
		answers = make(contract.Answers)
	}
	answer, changed, err := apply(doc, answers)
	if err != nil || !changed {
		return answer, false, err
	}
	if err := writeState(root, "answers.json", answers); err != nil {
		return contract.AskAnswer{}, false, err
	}
	s.publish(Update{Target: target, Type: "answer"})
	return answer, true, nil
}
