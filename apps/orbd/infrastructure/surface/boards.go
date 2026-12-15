package surface

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"

	"orb.local/core/domain"
	"orb.local/core/goal"
	contract "orb.local/core/surface"
)

// ReconcileBoards reconstructs bindings from the existing trusted task files,
// including completed and archived goals. Never infer ownership from a post.
func (s *Store) ReconcileBoards(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.options.Journal.RecoverResults(ctx); err != nil {
		return err
	}
	items, err := s.list(contract.Goal)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.projectGoal(item.Target); err != nil {
			return err
		}
	}
	return s.emitBoards()
}

func (s *Store) emitBoards() error {
	return s.options.Journal.DrainSurfaceEvents("goal", func(id string, revision int64) {
		s.publish(Update{Target: Target{Kind: contract.Goal, ID: id}, Type: "goal.updated", Revision: revision})
	})
}

func (s *Store) projectGoal(t Target) error {
	if t.Kind != contract.Goal || s.options.Journal == nil {
		return nil
	}
	d, err := s.detail(t)
	if err != nil {
		return err
	}
	g := domain.Goal{ID: domain.GoalID(t.ID), Title: d.Headline, Brief: blockText(d.Document, "why"), Status: d.Status}
	if d.Tasks != nil {
		g.Tasks, g.Requests = d.Tasks.Tasks, d.Tasks.Requests
	}
	if d.Sessions != nil {
		g.TriggerIDs = d.Sessions.TriggerIDs
	}
	if _, err := s.options.Journal.ProjectGoal(d.goalOwner, g, !d.deletedAt.IsZero(), hasPending(d)); err != nil {
		return err
	}
	return s.emitBoards()
}

// ProjectReceipt also handles turns without a branch session.
func (s *Store) ProjectReceipt(owner, id string) error {
	if s.options.Journal == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids, err := s.options.Journal.GoalsForReceipt(owner, id)
	if err != nil {
		return err
	}
	for _, gid := range ids {
		if err := s.projectGoal(Target{Kind: contract.Goal, ID: string(gid)}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) boardDetail(d *Detail) error {
	if d.Kind != contract.Goal || s.options.Journal == nil {
		return nil
	}
	id := domain.GoalID(d.ID)
	b, err := s.options.Journal.Board(id, 0)
	if errors.Is(err, goal.ErrNotFound) {
		if err := s.projectGoal(d.Target); err != nil {
			return err
		}
		b, err = s.options.Journal.Board(id, 0)
	}
	if err != nil {
		return err
	}
	d.Board = &b
	d.Headline = b.Title
	if b.UpdatedAt.After(d.UpdatedAt) {
		d.UpdatedAt = b.UpdatedAt
	}
	if !d.goalArchived {
		if b.State == "completed" {
			d.Status = domain.GoalCompleted
		} else if d.Status == domain.GoalCompleted {
			d.Status = domain.GoalActive
		}
	}
	return nil
}

func hasPending(d Detail) bool {
	for _, b := range d.Document.Blocks {
		if b.Tag == "ask" {
			a := d.Answers[b.ID]
			if a.Status != contract.AnswerSubmitted && a.Status != contract.AnswerSettled {
				return true
			}
		}
	}
	for _, thread := range d.Comments.Threads {
		for _, c := range thread.Comments {
			if c.Ask != nil && !c.Ask.Expired && c.Ask.Answered == "" {
				return true
			}
		}
	}
	return false
}

// guardRemoval runs before writing a mark so hiding a board cannot strand
// work, orphan children or discard an unanswered question.
func (s *Store) guardRemoval(t Target) error {
	d, err := s.detail(t)
	if err != nil {
		return err
	}
	if hasPending(d) {
		return contract.ErrConflict
	}
	if d.Tasks != nil {
		for _, branch := range d.Tasks.Tasks {
			if !branch.Status.Settled() {
				return contract.ErrConflict
			}
		}
	}
	items, err := s.list(contract.Goal)
	if err != nil {
		return err
	}
	for _, item := range items {
		b, err := s.options.Journal.Board(domain.GoalID(item.ID), 0)
		if err != nil {
			return err
		}
		if string(b.Parent) == t.ID || item.ID == t.ID && !b.Settled() {
			return contract.ErrConflict
		}
	}
	return nil
}

func boardError(err error) error {
	switch {
	case errors.Is(err, goal.ErrNotFound):
		return fs.ErrNotExist
	case errors.Is(err, goal.ErrInvalid):
		return contract.ErrInvalid
	case errors.Is(err, goal.ErrStale), errors.Is(err, goal.ErrArchived):
		return contract.ErrConflict
	default:
		return err
	}
}

func (s *Store) Board(t Target, rev int64) (goal.Board, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Kind != contract.Goal || s.options.Journal == nil {
		return goal.Board{}, fs.ErrNotExist
	}
	if _, err := s.detail(t); err != nil {
		return goal.Board{}, err
	}
	b, err := s.options.Journal.Board(domain.GoalID(t.ID), rev)
	return b, boardError(err)
}

func (s *Store) ChangeBoard(t Target, c goal.Change) (goal.Board, error) {
	s.admission.Lock()
	defer s.admission.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Kind != contract.Goal || s.options.Journal == nil {
		return goal.Board{}, fs.ErrNotExist
	}
	if !targetID.MatchString(c.RequestID) || c.CardID != "" && !targetID.MatchString(c.CardID) {
		return goal.Board{}, contract.ErrInvalid
	}
	d, err := s.detail(t)
	if err != nil {
		return goal.Board{}, err
	}
	if !d.deletedAt.IsZero() || d.goalArchived {
		return goal.Board{}, contract.ErrConflict
	}
	pending := map[domain.GoalID]bool{}
	if c.Op == "complete" || c.Op == "retire" {
		_, err = s.listWhere(contract.Goal, func(other Detail) bool {
			if hasPending(other) {
				pending[domain.GoalID(other.ID)] = true
			}
			return false
		})
		if err != nil {
			return goal.Board{}, err
		}
	}
	b, err := s.options.Journal.ChangeBoard(domain.GoalID(t.ID), d.goalOwner, c, pending)
	if err != nil {
		return b, boardError(err)
	}
	return b, s.emitBoards()
}

func (s *Server) serveBoard(w http.ResponseWriter, req *http.Request, t Target, route []string) {
	if s.Store.options.Journal == nil {
		http.NotFound(w, req)
		return
	}
	if len(route) == 3 && route[2] == "board" {
		if !allowMethod(w, req, http.MethodGet) {
			return
		}
		var rev int64
		if value := req.URL.Query().Get("revision"); value != "" {
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 1 {
				writeResult(w, 0, nil, contract.ErrInvalid)
				return
			}
			rev = n
		}
		b, err := s.Store.Board(t, rev)
		writeResult(w, http.StatusOK, b, err)
		return
	}
	if !(len(route) == 4 && route[2] == "board" && route[3] == "changes" || len(route) == 3 && route[2] == "commands") {
		http.NotFound(w, req)
		return
	}
	if !allowMethod(w, req, http.MethodPost) {
		return
	}
	if !sameOrigin(req) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	var c goal.Change
	if err := decodeRequest(w, req, &c, true); err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	b, err := s.Store.ChangeBoard(t, c)
	if errors.Is(err, contract.ErrConflict) {
		current, e := s.Store.Board(t, 0)
		if e == nil {
			writeJSON(w, http.StatusConflict, current)
			return
		}
	}
	writeResult(w, http.StatusOK, b, err)
}

func (s *Store) recordNext(t Target, human contract.Comment, cardID string, revision int64) error {
	before, err := s.Board(t, revision)
	if err != nil {
		return err
	}
	old, ok := before.Card(cardID)
	if !ok || old.Removed {
		return contract.ErrConflict
	}
	b, err := s.ChangeBoard(t, goal.Change{RequestID: human.ID, Op: "next", CardID: cardID, Base: revision, Value: human.Text})
	if err != nil {
		return err
	}
	current, _ := b.Card(cardID)
	comment := domain.FeedComment{ID: "diff-" + human.ID, ParentID: human.ID, AgentID: "orb", Role: domain.CommentExecutor, Text: fmt.Sprintf("v%d → v%d · %s\n− %s\n+ %s", before.Revision, b.Revision, current.Title, old.Note, current.Note)}
	_, err = s.AddComment(t, comment, contract.AddCommentOptions{})
	if errors.Is(err, contract.ErrConflict) {
		d, e := s.Detail(t)
		if e != nil {
			return e
		}
		for _, th := range d.Comments.Threads {
			for _, c := range th.Comments {
				if c.ID == comment.ID && c.ParentID == human.ID && c.Text == comment.Text {
					return nil
				}
			}
		}
	}
	return err
}

// The SQLite body is the managed asset. Avoid copying long Markdown into
// every list refresh. The complete receipt remains available by its ID.
func compactResults(rows []goal.Result) {
	budget := 256 << 10
	for i, r := range rows {
		if len(r.Body) > 8192 || len(r.Body) > budget {
			rows[i].Managed = true
			text := []rune(r.Body)
			rows[i].Body = string(text[:min(160, len(text))])
		} else {
			budget -= len(r.Body)
		}
	}
}
func (s *Server) serveResult(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	db := s.Store.options.Journal
	if db == nil {
		http.NotFound(w, r)
		return
	}
	id := r.URL.Query().Get("goal")
	owner := "local"
	receipt := r.URL.Query().Get("receipt")
	opened := false
	defer func() {
		if opened && s.OnResultOpened != nil {
			s.OnResultOpened(receipt)
		}
	}()
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	if id != "" {
		d, err := s.Store.detail(Target{Kind: contract.Goal, ID: id})
		if err != nil || !d.deletedAt.IsZero() {
			http.NotFound(w, r)
			return
		}
		owner = d.goalOwner
	}
	body, err := db.ResultBody(owner, id, receipt)
	opened = err == nil
	writeResult(w, http.StatusOK, body, boardError(err))
}
