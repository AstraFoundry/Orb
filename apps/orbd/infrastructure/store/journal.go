package store

import (
	"context"
	"fmt"

	"orb.local/core/domain"
)

// LoadBranchJournals reads every branch session and its timeline. Entries
// are oldest first. Sessions the Phase 1 App opened are not included.
func (s *Store) LoadBranchJournals(ctx context.Context) ([]domain.Session, map[domain.SessionID][]domain.Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, agent_id, title, status, problem, activity, stop_reason, pending_json, plan_json, created_at, updated_at
		FROM branch_sessions ORDER BY updated_at ASC, id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("store: branch sessions: %w", err)
	}
	defer rows.Close()
	var sessions []domain.Session
	for rows.Next() {
		sess, err := scanBranchSession(rows)
		if err != nil {
			return nil, nil, err
		}
		sessions = append(sessions, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("store: branch sessions: %w", err)
	}
	entries, err := s.loadBranchEntries(ctx)
	if err != nil {
		return nil, nil, err
	}
	return sessions, entries, nil
}

func (s *Store) loadBranchEntries(ctx context.Context) (map[domain.SessionID][]domain.Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session_id, seq, at, kind, text, tool_json, permission_json, answer, by
		FROM branch_entries ORDER BY session_id ASC, seq ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: branch timeline: %w", err)
	}
	defer rows.Close()
	out := map[domain.SessionID][]domain.Entry{}
	for rows.Next() {
		var id string
		entry, err := scanBranchEntry(rows, &id)
		if err != nil {
			return nil, err
		}
		key := domain.SessionID(id)
		out[key] = append(out[key], entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: branch timeline: %w", err)
	}
	return out, nil
}

// SaveBranchJournal replaces one session's row and timeline.
func (s *Store) SaveBranchJournal(ctx context.Context, sess domain.Session, entries []domain.Entry) error {
	if sess.ID == "" {
		return fmt.Errorf("store: branch session id is empty")
	}
	pending, err := encodeJSON(sess.Pending)
	if err != nil {
		return err
	}
	plan, err := encodeJSON(sess.Plan)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: branch journal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO branch_sessions(id, agent_id, title, status, problem, activity, stop_reason, pending_json, plan_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			agent_id = excluded.agent_id,
			title = excluded.title,
			status = excluded.status,
			problem = excluded.problem,
			activity = excluded.activity,
			stop_reason = excluded.stop_reason,
			pending_json = excluded.pending_json,
			plan_json = excluded.plan_json,
			created_at = excluded.created_at,
			updated_at = excluded.updated_at`,
		string(sess.ID), string(sess.AgentID), sess.Title, string(sess.Status), sess.Problem, sess.Activity, sess.StopReason, pending, plan, formatTime(sess.CreatedAt), formatTime(sess.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("store: branch session: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM branch_entries WHERE session_id = ?`, string(sess.ID)); err != nil {
		return fmt.Errorf("store: branch timeline: %w", err)
	}
	for _, entry := range entries {
		tool, err := encodeJSON(entry.Tool)
		if err != nil {
			return err
		}
		perm, err := encodeJSON(entry.Permission)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO branch_entries(session_id, seq, at, kind, text, tool_json, permission_json, answer, by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			string(sess.ID), entry.Seq, formatTime(entry.At), string(entry.Kind), entry.Text, tool, perm, entry.Answer, entry.By,
		)
		if err != nil {
			return fmt.Errorf("store: branch entry: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: branch journal: %w", err)
	}
	return nil
}

func scanBranchSession(rows scanner) (domain.Session, error) {
	var sess domain.Session
	var status, pending, plan, created, updated string
	if err := rows.Scan(&sess.ID, &sess.AgentID, &sess.Title, &status, &sess.Problem, &sess.Activity, &sess.StopReason, &pending, &plan, &created, &updated); err != nil {
		return domain.Session{}, fmt.Errorf("store: branch session: %w", err)
	}
	sess.Status = domain.SessionStatus(status)
	if err := decodeJSON(pending, &sess.Pending); err != nil {
		return domain.Session{}, err
	}
	if err := decodeJSON(plan, &sess.Plan); err != nil {
		return domain.Session{}, err
	}
	var err error
	if sess.CreatedAt, err = parseTime(created); err != nil {
		return domain.Session{}, err
	}
	if sess.UpdatedAt, err = parseTime(updated); err != nil {
		return domain.Session{}, err
	}
	return sess, nil
}

func scanBranchEntry(rows scanner, sessionID *string) (domain.Entry, error) {
	var entry domain.Entry
	var at, kind, tool, perm string
	if err := rows.Scan(sessionID, &entry.Seq, &at, &kind, &entry.Text, &tool, &perm, &entry.Answer, &entry.By); err != nil {
		return domain.Entry{}, fmt.Errorf("store: branch entry: %w", err)
	}
	entry.Kind = domain.EntryKind(kind)
	var err error
	if entry.At, err = parseTime(at); err != nil {
		return domain.Entry{}, err
	}
	if err := decodeJSON(tool, &entry.Tool); err != nil {
		return domain.Entry{}, err
	}
	if err := decodeJSON(perm, &entry.Permission); err != nil {
		return domain.Entry{}, err
	}
	return entry, nil
}
