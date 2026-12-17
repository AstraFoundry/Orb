package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/task"
)

// Result rows are immutable. MarkHeard and other delivery bookkeeping must
// never rewrite their timestamps or generate more board activity.
func recordResult(ctx context.Context, db runtimeWriter, t task.Task) error {
	if !t.State.Terminal() {
		return nil
	}
	body := t.Result
	if t.State == task.Failed {
		body = t.Error
	}
	r := goal.Result{ID: string(t.ID), State: string(t.State), Body: gateway.Redact(body), Sessions: t.Sessions, At: t.UpdatedAt.UTC()}
	for _, a := range t.Artifacts {
		if a.Ref != "" {
			r.Files = append(r.Files, gateway.Redact(a.Ref))
		}
	}
	blob, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO work_results(receipt,owner,conversation,at,result) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, t.ID, t.Owner, t.ConversationID, r.At.UnixNano(), blob)
	if err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	return nil
}

// RecoverResults imports earlier terminal receipts without changing their
// original delivery state or re-running the turn.
func (s *Store) RecoverResults(ctx context.Context) error {
	tasks, err := loadRuntimeRecords[task.Task](ctx, s.db, "unindexed tasks", `SELECT payload_json FROM runtime_tasks WHERE NOT EXISTS (SELECT 1 FROM work_results WHERE receipt=runtime_tasks.id)`)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if err := recordResult(ctx, s.db, t); err != nil {
			return err
		}
	}
	return nil
}

type boardReader interface {
	QueryRow(query string, args ...any) *sql.Row
}

func readBoard(db boardReader, id domain.GoalID, rev int64) (goal.Board, error) {
	var blob []byte
	err := db.QueryRow(`SELECT snapshot FROM board_revisions WHERE goal_id=? AND revision=COALESCE(NULLIF(?,0),(SELECT revision FROM board_heads WHERE goal_id=?))`, id, rev, id).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return goal.Board{}, goal.ErrNotFound
	}
	if err != nil {
		return goal.Board{}, fmt.Errorf("read board: %w", err)
	}
	var b goal.Board
	if err := json.Unmarshal(blob, &b); err != nil {
		return goal.Board{}, fmt.Errorf("decode board: %w", err)
	}
	return b, nil
}
func (s *Store) Board(id domain.GoalID, rev int64) (goal.Board, error) {
	return readBoard(s.db, id, rev)
}

func (s *Store) BoardResults(id domain.GoalID, owner string) ([]goal.Result, error) {
	return s.LatestBoardResults(id, owner, -1)
}

// LatestBoardResults bounds the receipt history used for background comparisons.
// A negative limit reads the full board.
func (s *Store) LatestBoardResults(id domain.GoalID, owner string, limit int) ([]goal.Result, error) {
	rows, err := s.db.Query(`SELECT r.result FROM work_results r JOIN goal_receipts g ON g.receipt=r.receipt WHERE g.goal_id=? AND r.owner=? ORDER BY r.at DESC,r.receipt LIMIT ?`, id, owner, limit)
	if err != nil {
		return nil, fmt.Errorf("read board results: %w", err)
	}
	defer rows.Close()
	var results []goal.Result
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("read result: %w", err)
		}
		var r goal.Result
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, fmt.Errorf("decode result: %w", err)
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// writeBoard checkpoints the projection, durable change event and head
// together. Use a fresh checkpoint per change so restore never needs to
// interpret operations from an older version of Orb.
func writeBoard(tx *sql.Tx, b *goal.Board, owner, actor, reason string, changed []string) error {
	b.Revision++
	b.Actor, b.Reason, b.Changed, b.UpdatedAt = actor, reason, changed, time.Now().UTC()
	data, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("encode board: %w", err)
	}
	if _, err = tx.Exec(`INSERT INTO board_revisions(goal_id,revision,snapshot) VALUES(?,?,?)`, b.ID, b.Revision, data); err != nil {
		return fmt.Errorf("checkpoint board: %w", err)
	}
	if _, err = tx.Exec(`INSERT INTO board_heads(goal_id,revision,owner) VALUES(?,?,?) ON CONFLICT(goal_id) DO UPDATE SET revision=excluded.revision`, b.ID, b.Revision, owner); err != nil {
		return fmt.Errorf("move board head: %w", err)
	}
	if _, err = tx.Exec(`INSERT INTO surface_outbox(kind,target,revision) VALUES('goal',?,?)`, b.ID, b.Revision); err != nil {
		return fmt.Errorf("queue board event: %w", err)
	}
	return nil
}

// checkpointBoard is the projection compared before a new revision. Streaming
// activity and its timestamp are not plan or lifecycle changes, so a replay
// must not append board_revisions or advance the head the UI shows as vN.
func checkpointBoard(b goal.Board) goal.Board {
	if len(b.Cards) == 0 {
		return b
	}
	b.Cards = append([]goal.Card(nil), b.Cards...)
	for i := range b.Cards {
		b.Cards[i] = checkpointCard(b.Cards[i])
	}
	return b
}

func checkpointCard(c goal.Card) goal.Card {
	if len(c.Tasks) == 0 {
		return c
	}
	c.Tasks = append([]domain.GoalTask(nil), c.Tasks...)
	for i := range c.Tasks {
		c.Tasks[i].Activity = ""
		c.Tasks[i].UpdatedAt = time.Time{}
	}
	return c
}

// ProjectGoal runs under the surface writer lock. tasks.json is the
// recoverable input if the process dies between file and journal commits.
func (s *Store) ProjectGoal(owner string, g domain.Goal, deleted, pending bool) (goal.Board, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return goal.Board{}, fmt.Errorf("begin projection: %w", err)
	}
	defer tx.Rollback()
	// A retry replaces the branch's current receipt, never its history.
	ids := map[string]bool{}
	for _, r := range g.Requests {
		ids[r.TaskID] = true
	}
	for _, t := range g.Tasks {
		ids[t.Receipt] = true
	}
	delete(ids, "")
	for id := range ids {
		if _, err = tx.Exec(`INSERT INTO goal_receipts(goal_id,receipt) VALUES(?,?) ON CONFLICT DO NOTHING`, g.ID, id); err != nil {
			return goal.Board{}, fmt.Errorf("bind receipt: %w", err)
		}
	}
	b, err := readBoard(tx, g.ID, 0)
	if err != nil && !errors.Is(err, goal.ErrNotFound) {
		return b, err
	}
	// Activity text and task timestamps stream on every tool line. They stay on
	// the live task file, but they are not a board checkpoint. See goal.Board.Project.
	prior, err := json.Marshal(checkpointBoard(b))
	if err != nil {
		return b, fmt.Errorf("read previous board: %w", err)
	}
	previous := append([]goal.Card(nil), b.Cards...)
	priorState := b.State
	b.Project(g)
	if b.State == "completed" && priorState != "completed" {
		var open int
		if err = tx.QueryRow(`SELECT COUNT(*) FROM board_heads h JOIN board_revisions r USING(goal_id,revision)
 WHERE h.deleted=0 AND h.owner=? AND json_extract(r.snapshot,'$.parent')=? AND json_extract(r.snapshot,'$.state') NOT IN ('completed','retired')`, owner, g.ID).Scan(&open); err != nil {
			return b, err
		}
		if pending || open > 0 {
			b.State = "active"
		}
	}
	for state, dest := range map[string]*string{"": &b.LastResult, "completed": &b.LastSuccess} {
		err = tx.QueryRow(`SELECT r.receipt FROM work_results r JOIN goal_receipts g ON g.receipt=r.receipt WHERE g.goal_id=? AND r.owner=? AND (?='' OR json_extract(CAST(r.result AS TEXT),'$.state')=?) ORDER BY r.at DESC,r.receipt LIMIT 1`, g.ID, owner, state, state).Scan(dest)
		if errors.Is(err, sql.ErrNoRows) {
			*dest = ""
		} else if err != nil {
			return b, fmt.Errorf("find result: %w", err)
		}
	}
	next, err := json.Marshal(checkpointBoard(b))
	if err != nil {
		return b, fmt.Errorf("encode projection: %w", err)
	}
	if !bytes.Equal(prior, next) {
		var changed []string
		for i, c := range b.Cards {
			if i >= len(previous) || !reflect.DeepEqual(checkpointCard(c), checkpointCard(previous[i])) {
				changed = append(changed, c.ID)
			}
		}
		if err := writeBoard(tx, &b, owner, "orb", "progress", changed); err != nil {
			return b, err
		}
	}
	if _, err = tx.Exec(`UPDATE board_heads SET deleted=? WHERE goal_id=? AND deleted<>?`, deleted, g.ID, deleted); err != nil {
		return b, fmt.Errorf("mark board: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return b, fmt.Errorf("commit projection: %w", err)
	}
	return b, nil
}

func (s *Store) GoalsForReceipt(owner, id string) ([]domain.GoalID, error) {
	rows, err := s.db.Query(`SELECT g.goal_id FROM goal_receipts g JOIN board_heads h ON h.goal_id=g.goal_id WHERE h.owner=? AND g.receipt=? ORDER BY g.goal_id`, owner, id)
	if err != nil {
		return nil, fmt.Errorf("find receipt owner: %w", err)
	}
	defer rows.Close()
	var ids []domain.GoalID
	for rows.Next() {
		var id domain.GoalID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read owner: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func boardTree(tx *sql.Tx, owner string) (map[domain.GoalID]goal.Board, error) {
	rows, err := tx.Query(`SELECT snapshot FROM board_revisions JOIN board_heads USING(goal_id,revision) WHERE owner=? AND deleted=0`, owner)
	if err != nil {
		return nil, fmt.Errorf("read goal tree: %w", err)
	}
	defer rows.Close()
	tree := make(map[domain.GoalID]goal.Board)
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("read head: %w", err)
		}
		var b goal.Board
		if err = json.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("decode head: %w", err)
		}
		tree[b.ID] = b
	}
	return tree, rows.Err()
}

func (s *Store) ChangeBoard(id domain.GoalID, owner string, cmd goal.Change, pending map[domain.GoalID]bool) (goal.Board, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return goal.Board{}, fmt.Errorf("begin board change: %w", err)
	}
	defer tx.Rollback()
	raw, err := json.Marshal(cmd)
	if err != nil {
		return goal.Board{}, fmt.Errorf("encode intent: %w", err)
	}
	digest := sha256.Sum256(raw)
	var rev int64
	var saved []byte
	err = tx.QueryRow(`SELECT revision,fingerprint FROM board_commands WHERE goal_id=? AND request_id=?`, id, cmd.RequestID).Scan(&rev, &saved)
	if err == nil {
		if !bytes.Equal(digest[:], saved) {
			return goal.Board{}, goal.ErrStale
		}
		return readBoard(tx, id, rev)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return goal.Board{}, fmt.Errorf("check board command: %w", err)
	}
	current, err := readBoard(tx, id, 0)
	if err != nil {
		return current, err
	}
	var changes []goal.Board
	switch cmd.Op {
	case "pause", "resume", "reopen", "complete", "retire", "parent":
		tree, err := boardTree(tx, owner)
		if err != nil {
			return current, err
		}
		changes, err = goal.Transition(tree, id, cmd, pending)
		if err != nil {
			return current, err
		}
	default:
		var prev *goal.Board
		if cmd.Op == "restore" {
			if cmd.Historical < 1 {
				return current, goal.ErrInvalid
			}
			historical, err := readBoard(tx, id, cmd.Historical)
			if err != nil {
				return current, err
			}
			prev = &historical
		}
		if cmd.Op == "add" && !strings.HasPrefix(cmd.CardID, "manual-") {
			return current, goal.ErrInvalid
		}
		edited, err := current.Edit(cmd, prev)
		if err != nil {
			return current, err
		}
		without := edited
		without.Fields = current.Fields
		if !reflect.DeepEqual(without, current) {
			changes = []goal.Board{edited}
		}
	}
	for _, b := range changes {
		if b.ID == current.ID && reflect.DeepEqual(current, b) {
			continue
		}
		var cards []string
		if cmd.CardID != "" {
			cards = []string{cmd.CardID}
		}
		if cmd.Op != "order" && cmd.Op != "move" {
			b.Fields["scope"] = b.Revision + 1
		}
		if err := writeBoard(tx, &b, owner, "user", cmd.Op, cards); err != nil {
			return current, err
		}
		if b.ID == id {
			current = b
		}
	}
	if _, err = tx.Exec(`INSERT INTO board_commands(goal_id,request_id,fingerprint,revision) VALUES(?,?,?,?)`, id, cmd.RequestID, digest[:], current.Revision); err != nil {
		return current, fmt.Errorf("record board command: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return current, fmt.Errorf("commit board change: %w", err)
	}
	return current, nil
}

// DrainSurfaceEvents is called by a single writer under the surface lock.
// Delivery is at least once. Clients refetch their scope on reconnection.
func (s *Store) DrainSurfaceEvents(kind string, notify func(string, int64)) error {
	for {
		var id string
		var seq, rev int64
		err := s.db.QueryRow(`SELECT seq,target,revision FROM surface_outbox WHERE kind=? ORDER BY seq LIMIT 1`, kind).Scan(&seq, &id, &rev)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read pending event: %w", err)
		}
		notify(id, rev)
		if _, err := s.db.Exec(`DELETE FROM surface_outbox WHERE seq=?`, seq); err != nil {
			return fmt.Errorf("acknowledge event: %w", err)
		}
	}
}

// SaveNote preserves the full answer independently of the short speech turn.
func (s *Store) SaveNote(ctx context.Context, owner, id, title, body string) error {
	r := goal.Result{ID: id, State: "note", At: time.Now().UTC(), Title: gateway.Redact(title), Body: gateway.Redact(body)}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO work_results VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING", id, owner, "voice", r.At.UnixNano(), data)
	if err != nil {
		return fmt.Errorf("save spoken answer: %w", err)
	}
	return nil
}
func (s *Store) HomeResults(owner string) ([]goal.Result, error) {
	rows, err := s.db.Query("SELECT result FROM work_results r WHERE owner=? AND NOT EXISTS(SELECT 1 FROM goal_receipts b WHERE r.receipt=b.receipt) ORDER BY at DESC", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []goal.Result
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var r goal.Result
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		if r.Body != "" {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// ScheduleAllowed leaves explicit enablement untouched across a pause,
// including a restart while paused. Standalone reminders have no owner.
func (s *Store) ScheduleAllowed(id domain.TriggerID) bool {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM board_heads h JOIN board_revisions r USING(goal_id,revision),json_each(r.snapshot,'$.triggerIds') v
 WHERE v.value=? AND (h.deleted<>0 OR json_extract(r.snapshot,'$.state')<>'active' OR json_extract(r.snapshot,'$.status')='archived')`, id).Scan(&count)
	return err == nil && count == 0
}

// ResultBody resolves a stable receipt in exactly one owner scope. A former
// Home link stops resolving as soon as the receipt is bound to a board.
func (s *Store) ResultBody(owner, id, receipt string) (string, error) {
	var blob []byte
	err := s.db.QueryRow(`SELECT result FROM work_results r WHERE owner=? AND receipt=? AND
 ((?='' AND NOT EXISTS(SELECT 1 FROM goal_receipts b WHERE b.receipt=r.receipt)) OR
 EXISTS(SELECT 1 FROM goal_receipts b JOIN board_heads h USING(goal_id) WHERE b.receipt=r.receipt AND h.goal_id=? AND h.owner=r.owner AND h.deleted=0))`, owner, receipt, id, id).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return "", goal.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("load result: %w", err)
	}
	var result goal.Result
	if err := json.Unmarshal(blob, &result); err != nil {
		return "", fmt.Errorf("decode result: %w", err)
	}
	return result.Body, nil
}
