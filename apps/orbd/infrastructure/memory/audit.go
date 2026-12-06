package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"orb.local/core/memory"
)

func (m *Markdown) Audit(ctx context.Context, entry memory.ExtractionAudit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(m.root, "extraction.jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open memory extraction audit: %w", err)
	}
	if err := errors.Join(json.NewEncoder(file).Encode(entry), file.Close()); err != nil {
		return fmt.Errorf("write memory extraction audit: %w", err)
	}
	return nil
}
