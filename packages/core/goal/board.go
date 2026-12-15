package goal

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/domain"
)

// Board is the latest work projection. A card outlives the branch attempt
// that produced it. User-owned fields are independent of execution receipts.
type Board struct {
	TriggerIDs  []domain.TriggerID `json:"triggerIds,omitempty"`
	ID          domain.GoalID      `json:"id"`
	Revision    int64              `json:"revision"`
	UpdatedAt   time.Time          `json:"updatedAt"`
	Title       string             `json:"title"`
	Criteria    string             `json:"criteria"`
	Next        string             `json:"next,omitempty"`
	Source      string             `json:"source"`
	Parent      domain.GoalID      `json:"parent,omitempty"`
	Order       int                `json:"order"`
	State       string             `json:"state"`
	Status      domain.GoalStatus  `json:"status"`
	Cards       []Card             `json:"cards"`
	Fields      map[string]int64   `json:"fields"`
	LastResult  string             `json:"lastResult,omitempty"`
	LastSuccess string             `json:"lastSuccess,omitempty"`
	Actor       string             `json:"actor"`
	Reason      string             `json:"reason"`
	Changed     []string           `json:"changed"`
}

type Lane string

const (
	Backlog    Lane = "backlog"
	InProgress Lane = "in-progress"
	Waiting    Lane = "waiting"
	Done       Lane = "done"
)

type Card struct {
	ID    string            `json:"id"`
	Title string            `json:"title"`
	Note  string            `json:"note,omitempty"`
	Lane  Lane              `json:"lane"`
	Order int               `json:"order"`
	Tasks []domain.GoalTask `json:"tasks,omitempty"`
	// Superseded cards keep their identity and discussion after a merge.
	Removed bool `json:"removed,omitempty"`
}

// Change carries one intent. Base is the board revision the author saw.
// RequestID remains stable across retries of the same intent.
type Change struct {
	RequestID  string `json:"requestId"`
	Base       int64  `json:"base"`
	Op         string `json:"op"`
	CardID     string `json:"cardId,omitempty"`
	Value      string `json:"value,omitempty"`
	Position   int    `json:"position,omitempty"`
	Historical int64  `json:"historical,omitempty"`
	Subtree    bool   `json:"subtree,omitempty"`
}

// Result holds the terminal synthesis, independent of bounded branch summaries.
type Result struct {
	Managed  bool      `json:"managed,omitempty"`
	Title    string    `json:"title,omitempty"`
	ID       string    `json:"id"`
	State    string    `json:"state"`
	Body     string    `json:"body"`
	Sessions []string  `json:"sessions,omitempty"`
	Files    []string  `json:"files,omitempty"`
	At       time.Time `json:"at"`
}

func (b Board) Card(id string) (Card, bool) {
	for _, c := range b.Cards {
		if c.ID == id {
			return c, true
		}
	}
	return Card{}, false
}

func lane(tasks []domain.GoalTask) Lane {
	var running, queued bool
	for _, t := range tasks {
		switch t.Status {
		case domain.GoalTaskNeedsYou, domain.GoalTaskWaitingExternal, domain.GoalTaskFailed:
			return Waiting
		case domain.GoalTaskQueued:
			queued = true
		case domain.GoalTaskRunning:
			running = true
		}
	}
	if running {
		return InProgress
	}
	if queued {
		return Backlog
	}
	return Done
}

// Project merges trusted task state without overwriting the user's plan.
// Receipt and activity replays do not create revisions.
func (b *Board) Project(g domain.Goal) {
	if b.Fields == nil {
		b.Fields = map[string]int64{}
	}
	b.ID = g.ID
	b.TriggerIDs = slices.Clone(g.TriggerIDs)
	if b.Fields["title"] == 0 {
		b.Title = g.Title
	}
	if b.Fields["criteria"] == 0 {
		b.Criteria = g.Brief
	}
	if b.Fields["source"] == 0 {
		b.Source = "user_goal"
		if len(g.TriggerIDs) > 0 {
			b.Source = "assistant_tracking"
		}
	}
	b.Status = g.Status
	if b.State == "" {
		b.State = "active"
	}
	byTask := map[domain.GoalTaskID]int{}
	for i, c := range b.Cards {
		for _, t := range c.Tasks {
			byTask[t.ID] = i
		}
	}
	grouped := make([][]domain.GoalTask, len(b.Cards))
	for _, t := range g.Tasks {
		i, ok := byTask[t.ID]
		if !ok {
			i = len(b.Cards)
			b.Cards = append(b.Cards, Card{ID: string(t.ID), Title: t.Title, Order: i})
			grouped = append(grouped, nil)
		}
		grouped[i] = append(grouped[i], t)
	}
	for i := range b.Cards {
		c := &b.Cards[i]
		if len(grouped[i]) == 0 {
			if len(c.Tasks) > 0 {
				c.Removed = true
			}
			continue
		}
		c.Removed = false
		c.Tasks = grouped[i]
		c.Lane = lane(c.Tasks)
		if b.Fields["title/"+c.ID] == 0 {
			c.Title = c.Tasks[0].Title
		}
	}
	if g.Status != domain.GoalCompleted {
		delete(b.Fields, "reopen")
	}
	if b.State == "active" && g.Status == domain.GoalCompleted && b.Fields["reopen"] == 0 && b.Settled() {
		b.State = "completed"
	}
	if b.State == "completed" && !b.Settled() {
		b.State = "active"
	}
}

func (b Board) Settled() bool {
	for _, c := range b.Cards {
		if c.Removed {
			continue
		}
		if c.Lane != Done {
			return false
		}
		for _, t := range c.Tasks {
			for _, dep := range t.DependsOn {
				if !slices.ContainsFunc(b.Cards, func(other Card) bool {
					return !other.Removed && other.Lane == Done && slices.ContainsFunc(other.Tasks, func(task domain.GoalTask) bool { return task.ID == dep && task.Status == domain.GoalTaskDone })
				}) {
					return false
				}
			}
			if !t.Status.Settled() {
				return false
			}
		}
	}
	return true
}

func (b Board) AcceptsWork() bool {
	return b.State == "active" && b.Status != domain.GoalArchived
}

// Edit only changes plan fields. A manual move cannot forge execution,
// acknowledge a permission, or replay work from a historical version.
func (b Board) Edit(cmd Change, previous *Board) (Board, error) {
	if cmd.Base < 1 || cmd.Base > b.Revision {
		return b, ErrStale
	}
	b.Fields = maps.Clone(b.Fields)
	b.Cards = slices.Clone(b.Cards)
	value := strings.TrimSpace(cmd.Value)
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxBriefRunes {
		return b, ErrInvalid
	}
	key := cmd.Op
	var c *Card
	if cmd.CardID != "" {
		key += "/" + cmd.CardID
		for i := range b.Cards {
			if b.Cards[i].ID == cmd.CardID {
				c = &b.Cards[i]
				break
			}
		}
		if (c == nil || c.Removed) && cmd.Op != "add" {
			return b, ErrNotFound
		}
	}
	if b.Fields[key] > cmd.Base {
		return b, ErrStale
	}
	switch cmd.Op {
	case "title":
		if value == "" || utf8.RuneCountInString(value) > maxTitleRunes {
			return b, ErrInvalid
		}
		if c == nil {
			b.Title = value
		} else {
			c.Title = value
		}
	case "criteria":
		if c != nil || value == "" {
			return b, ErrInvalid
		}
		b.Criteria = value
	case "next":
		if c == nil {
			b.Next = value
		} else {
			c.Note = value
		}
	case "order":
		if cmd.Position < 0 {
			return b, ErrInvalid
		}
		if c == nil {
			b.Order = cmd.Position
		} else {
			c.Order = cmd.Position
		}
	case "add":
		if c != nil || cmd.CardID == "" || value == "" || utf8.RuneCountInString(value) > maxTitleRunes {
			return b, ErrInvalid
		}
		b.Cards = append(b.Cards, Card{ID: cmd.CardID, Title: value, Lane: Backlog, Order: len(b.Cards)})
	case "move":
		if c == nil || len(c.Tasks) != 0 {
			return b, ErrInvalid
		}
		switch Lane(value) {
		case Backlog, InProgress, Waiting:
		case Done:
			if c.Note == "" || b.Fields["next/"+c.ID] > cmd.Base {
				return b, ErrInvalid
			}
		default:
			return b, ErrInvalid
		}
		c.Lane = Lane(value)
	case "source":
		if c != nil || (value != "user_goal" && value != "assistant_tracking") {
			return b, ErrInvalid
		}
		b.Source = value
	case "restore":
		if c != nil || previous == nil || previous.ID != b.ID || cmd.Base != b.Revision {
			return b, ErrInvalid
		}
		b.Title, b.Criteria, b.Next = previous.Title, previous.Criteria, previous.Next
		for _, field := range []string{"title", "criteria", "next"} {
			b.Fields[field] = b.Revision + 1
		}
		for i := range b.Cards {
			cur := &b.Cards[i]
			if old, ok := previous.Card(cur.ID); ok && !old.Removed && !cur.Removed {
				cur.Title, cur.Note, cur.Order = old.Title, old.Note, old.Order
				for _, field := range []string{"title", "next", "order"} {
					b.Fields[field+"/"+cur.ID] = b.Revision + 1
				}
			}
		}
	default:
		return b, fmt.Errorf("%w: unknown board edit", ErrInvalid)
	}
	if b.State == "completed" && !b.Settled() {
		b.State = "active"
	}
	b.Fields[key] = b.Revision + 1
	return b, nil
}

// Transition validates a whole tree before returning any writes. pending
// contains unresolved decisions from the authoritative comment records.
func Transition(tree map[domain.GoalID]Board, id domain.GoalID, change Change, pending map[domain.GoalID]bool) ([]Board, error) {
	root, ok := tree[id]
	if !ok {
		return nil, ErrNotFound
	}
	if change.Base != root.Revision {
		return nil, ErrStale
	}
	if change.CardID != "" {
		return nil, ErrInvalid
	}
	ancestors := func(start domain.GoalID) ([]Board, error) {
		seen := map[domain.GoalID]bool{id: true}
		var chain []Board
		for p := start; p != ""; {
			if seen[p] {
				return nil, ErrInvalid
			}
			seen[p] = true
			b, ok := tree[p]
			if !ok || b.Status == domain.GoalArchived {
				return nil, ErrNotFound
			}
			chain = append(chain, b)
			p = b.Parent
		}
		return chain, nil
	}
	switch change.Op {
	case "parent":
		parent := domain.GoalID(change.Value)
		chain, err := ancestors(parent)
		if err != nil {
			return nil, err
		}
		for _, p := range chain {
			if p.State == "retired" || p.State == "completed" {
				return nil, ErrArchived
			}
		}
		root.Parent = parent
		return []Board{root}, nil
	case "reopen":
		chain, err := ancestors(root.Parent)
		if err != nil {
			return nil, err
		}
		slices.Reverse(chain)
		var out []Board
		for _, b := range append(chain, root) {
			if b.State == "active" {
				continue
			}
			if b.ID != id && !change.Subtree {
				return nil, ErrInvalid
			}
			b.State = "active"
			b.Fields = maps.Clone(b.Fields)
			b.Fields["reopen"] = b.Revision + 1
			out = append(out, b)
		}
		return out, nil
	case "pause", "resume":
		if change.Op == "pause" && root.State == "active" {
			root.State = "paused"
		} else if change.Op == "resume" && root.State == "paused" {
			root.State = "active"
		} else {
			return nil, ErrInvalid
		}
		return []Board{root}, nil
	case "complete", "retire":
		children := make(map[domain.GoalID][]domain.GoalID)
		for _, b := range tree {
			if b.Parent != "" {
				children[b.Parent] = append(children[b.Parent], b.ID)
			}
		}
		queue := []domain.GoalID{id}
		var out []Board
		seen := map[domain.GoalID]bool{}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			if seen[current] {
				return nil, ErrInvalid
			}
			seen[current] = true
			b := tree[current]
			queue = append(queue, children[current]...)
			if current != id && (b.State == "completed" || b.State == "retired") {
				continue
			}
			if current != id && !change.Subtree || pending[current] || !b.Settled() {
				return nil, ErrInvalid
			}
			if change.Op == "complete" {
				if b.LastSuccess == "" && !slices.ContainsFunc(b.Cards, func(c Card) bool {
					return !c.Removed && (c.Note != "" || slices.ContainsFunc(c.Tasks, func(t domain.GoalTask) bool {
						return t.Status == domain.GoalTaskDone && (t.Outcome != "" || len(t.Artifacts) > 0)
					}))
				}) {
					return nil, ErrInvalid
				}
				b.State = "completed"
			} else {
				b.State = "retired"
			}
			out = append(out, b)
		}
		return out, nil
	default:
		return nil, ErrInvalid
	}
}
