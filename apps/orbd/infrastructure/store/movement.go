package store

import (
	"context"
	"database/sql"
	"fmt"
)

// One small record per selected memory library, independent of chat search.
// The value is a bounded result, never a transcript or display state.
func (s *Store) Movement(ctx context.Context, library string) ([]byte, error) {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", "movement.v1."+library).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load movement: %w", err)
	}
	return []byte(data), nil
}

func (s *Store) SaveMovement(ctx context.Context, library string, b []byte) error {
	key := "movement.v1." + library
	var err error
	if len(b) == 0 {
		_, err = s.db.ExecContext(ctx, "DELETE FROM meta WHERE key = ?", key)
	} else {
		_, err = s.db.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(b))
	}
	if err != nil {
		return fmt.Errorf("save movement: %w", err)
	}
	return nil
}
