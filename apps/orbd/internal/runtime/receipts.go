package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"orb.local/core/gateway"
	"orb.local/core/task"
)

// journal publishes each updated collection with a single rename. The daemon
// lock protects the directory from competing writers in another process.
type journal[ID comparable, Record any] struct {
	path string
	key  func(Record) ID
	mu   sync.Mutex
}

func (j *journal[ID, Record]) load() ([]Record, error) {
	data, err := os.ReadFile(j.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read runtime journal: %w", err)
	}
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("decode runtime journal: %w", err)
	}
	return records, nil
}

func (j *journal[ID, Record]) upsert(ctx context.Context, record Record) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	records, err := j.load()
	if err != nil {
		return err
	}
	id := j.key(record)
	for i, previous := range records {
		if j.key(previous) == id {
			records[i] = record
			return writeJournal(j.path, records)
		}
	}
	return writeJournal(j.path, append(records, record))
}

func writeJournal(path string, records any) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".receipt-*")
	if err != nil {
		return fmt.Errorf("create runtime journal: %w", err)
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(records)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("write runtime journal: %w", err)
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("publish runtime journal: %w", err)
	}
	return nil
}

type taskJournal struct{ journal[task.ID, task.Task] }

func (j *taskJournal) LoadTasks(context.Context) ([]task.Task, error) { return j.load() }
func (j *taskJournal) SaveTask(ctx context.Context, receipt task.Task) error {
	return j.upsert(ctx, receipt)
}

type sessionJournal struct {
	journal[string, gateway.SessionBinding]
}

func (j *sessionJournal) LoadSessions(context.Context) ([]gateway.SessionBinding, error) {
	return j.load()
}
func (j *sessionJournal) SaveSession(ctx context.Context, binding gateway.SessionBinding) error {
	return j.upsert(ctx, binding)
}
