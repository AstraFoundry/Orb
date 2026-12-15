package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"orb.local/core/gateway"
	"orb.local/core/task"
)

var (
	_ task.Store           = (*Store)(nil)
	_ gateway.SessionStore = (*Store)(nil)
)

func (s *Store) LoadTasks(ctx context.Context) ([]task.Task, error) {
	return loadRuntimeRecords[task.Task](ctx, s.db, "runtime tasks",
		`SELECT payload_json FROM runtime_tasks ORDER BY id`)
}

func (s *Store) LoadSessions(ctx context.Context) ([]gateway.SessionBinding, error) {
	return loadRuntimeRecords[gateway.SessionBinding](ctx, s.db, "gateway sessions",
		`SELECT payload_json FROM gateway_sessions ORDER BY id`)
}

func loadRuntimeRecords[T any](ctx context.Context, db *sql.DB, name, query string) ([]T, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", name, err)
	}
	defer rows.Close()
	var records []T
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		var record T
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return nil, fmt.Errorf("decode %s: %w", name, err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return records, nil
}

// A single upsert is atomic in SQLite. Imports reuse the same upserts inside
// an explicit transaction covering both collections.
type runtimeWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Store) SaveTask(ctx context.Context, receipt task.Task) error {
	if !receipt.State.Terminal() {
		return saveTask(ctx, s.db, receipt)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin receipt: %w", err)
	}
	defer tx.Rollback()
	if err := saveTask(ctx, tx, receipt); err != nil {
		return err
	}
	if err := recordResult(ctx, tx, receipt); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit receipt: %w", err)
	}
	return nil
}

func saveTask(ctx context.Context, db runtimeWriter, receipt task.Task) error {
	if receipt.ID == "" {
		return errors.New("store: task id is empty")
	}
	payload, err := encodeJSON(receipt)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO runtime_tasks(id, payload_json, updated_at)
		VALUES (?, ?, ?) ON CONFLICT(id) DO UPDATE SET
			payload_json = excluded.payload_json, updated_at = excluded.updated_at`,
		string(receipt.ID), payload, formatTime(receipt.UpdatedAt))
	if err != nil {
		return fmt.Errorf("save runtime task: %w", err)
	}
	return nil
}

func (s *Store) SaveSession(ctx context.Context, binding gateway.SessionBinding) error {
	return saveSessionBinding(ctx, s.db, binding)
}

func saveSessionBinding(ctx context.Context, db runtimeWriter, binding gateway.SessionBinding) error {
	if binding.ID == "" {
		return errors.New("store: gateway session id is empty")
	}
	payload, err := encodeJSON(binding)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO gateway_sessions(id, agent_id, owner, role, payload_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET
			agent_id = excluded.agent_id, owner = excluded.owner, role = excluded.role,
			payload_json = excluded.payload_json, updated_at = excluded.updated_at`,
		binding.ID, binding.AgentID, binding.Owner, string(binding.Role), payload, formatTime(binding.UpdatedAt))
	if err != nil {
		return fmt.Errorf("save gateway session: %w", err)
	}
	return nil
}

// ImportLegacyJournals fills each empty runtime table from its pre-SQLite
// journal. The source files remain available if startup needs to be retried.
func (s *Store) ImportLegacyJournals(ctx context.Context, dir string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin legacy journal import: %w", err)
	}
	defer tx.Rollback()
	if err := importJournal(ctx, tx, filepath.Join(dir, "tasks.json"),
		`SELECT EXISTS(SELECT 1 FROM runtime_tasks)`, saveTask); err != nil {
		return err
	}
	if err := importJournal(ctx, tx, filepath.Join(dir, "sessions.json"),
		`SELECT EXISTS(SELECT 1 FROM gateway_sessions)`, saveSessionBinding); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit legacy journal import: %w", err)
	}
	return nil
}

func importJournal[T any](ctx context.Context, tx *sql.Tx, path, existsQuery string, save func(context.Context, runtimeWriter, T) error) error {
	name := filepath.Base(path)
	var exists bool
	if err := tx.QueryRowContext(ctx, existsQuery).Scan(&exists); err != nil {
		return fmt.Errorf("check legacy journal %s: %w", name, err)
	}
	if exists {
		return nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read legacy journal %s: %w", name, err)
	}
	var records []T
	if err := json.Unmarshal(data, &records); err != nil {
		return fmt.Errorf("decode legacy journal %s: %w", name, err)
	}
	for _, record := range records {
		if err := save(ctx, tx, record); err != nil {
			return fmt.Errorf("import legacy journal %s: %w", name, err)
		}
	}
	return nil
}
