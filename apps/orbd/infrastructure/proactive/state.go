// Package proactive provides the daemon adapters for scheduled work and monitoring.
package proactive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"orb.local/core/domain"
	"orb.local/core/proactive"
)

type StateFile struct {
	Dir string
	// Legacy supplies Phase 1 trigger rows if no scheduler snapshot exists.
	Legacy interface {
		Triggers() ([]domain.Trigger, error)
	}
}

func (s StateFile) Load(ctx context.Context) (proactive.State, error) {
	var state proactive.State
	if err := ctx.Err(); err != nil {
		return state, err
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, "proactive.json"))
	if errors.Is(err, os.ErrNotExist) {
		if s.Legacy == nil {
			return state, nil
		}
		rows, err := s.Legacy.Triggers()
		if err != nil {
			return state, fmt.Errorf("read previous triggers: %w", err)
		}
		state.Rules = make(map[domain.TriggerID]proactive.Rule, len(rows))
		for _, row := range rows {
			state.Rules[row.ID] = proactive.Rule{Trigger: row}
		}
		return state, s.Save(ctx, state)
	}
	if err != nil {
		return state, fmt.Errorf("read proactive state: %w", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("decode proactive state: %w", err)
	}
	return state, nil
}

func (s StateFile) Save(ctx context.Context, state proactive.State) error {
	if s.Dir == "" {
		return errors.New("proactive state directory is required")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("create proactive state directory: %w", err)
	}
	f, err := os.CreateTemp(s.Dir, ".proactive-")
	if err != nil {
		return fmt.Errorf("stage proactive state: %w", err)
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(state)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return fmt.Errorf("write proactive state: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(s.Dir, "proactive.json")); err != nil {
		return fmt.Errorf("publish proactive state: %w", err)
	}
	return nil
}
