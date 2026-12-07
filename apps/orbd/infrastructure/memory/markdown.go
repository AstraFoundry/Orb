// Package memory persists selectable, private Markdown libraries for the daemon.
package memory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"orb.local/core/memory"
)

type Markdown struct {
	root string
	mu   sync.Mutex
}

func Open(root string) (*Markdown, error) {
	if root == "" {
		return nil, errors.New("memory library directory is required")
	}
	store := &Markdown{root: root}
	err := store.Create(context.Background(), memory.Library{ID: memory.DefaultLibrary, Name: "Default"})
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return store, nil
}

func (m *Markdown) Libraries(ctx context.Context) ([]memory.Library, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return nil, fmt.Errorf("list memory libraries: %w", err)
	}
	var libraries []memory.Library
	for _, entry := range entries {
		if !entry.IsDir() || !memory.ValidLibraryID(entry.Name()) {
			continue
		}
		name, err := readText(filepath.Join(m.root, entry.Name(), "name"), 1024)
		if err != nil {
			return nil, err
		}
		libraries = append(libraries, memory.Library{ID: entry.Name(), Name: name})
	}
	return libraries, nil
}

func (m *Markdown) Create(ctx context.Context, library memory.Library) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := validateLibrary(ctx, library); err != nil {
		return err
	}
	if err := os.MkdirAll(m.root, 0o700); err != nil {
		return fmt.Errorf("create memory root: %w", err)
	}
	dir, err := os.MkdirTemp(m.root, ".library-")
	if err != nil {
		return fmt.Errorf("stage memory library: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := writeFile(filepath.Join(dir, "name"), strings.TrimSpace(library.Name)); err != nil {
		return err
	}
	path := filepath.Join(m.root, library.ID)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("create memory library: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(dir, path); err != nil {
		return fmt.Errorf("create memory library: %w", err)
	}
	return nil
}

func (m *Markdown) Rename(ctx context.Context, library memory.Library) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := validateLibrary(ctx, library); err != nil {
		return err
	}
	dir, err := m.libraryPath(library.ID)
	if err != nil {
		return err
	}
	return replaceFile(dir, "name", strings.TrimSpace(library.Name))
}

func (m *Markdown) Selected(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := readText(filepath.Join(m.root, "selected"), 64)
	if errors.Is(err, os.ErrNotExist) {
		return memory.DefaultLibrary, nil
	}
	if err != nil {
		return "", err
	}
	_, err = m.libraryPath(id)
	return id, err
}

func (m *Markdown) Select(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := m.libraryPath(id); err != nil {
		return err
	}
	return replaceFile(m.root, "selected", id)
}

func (m *Markdown) Load(ctx context.Context, id string) (memory.Documents, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return memory.Documents{}, err
	}
	dir, err := m.libraryPath(id)
	if err != nil {
		return memory.Documents{}, err
	}
	docs, _, err := load(dir)
	return docs, err
}

// Commit publishes a complete pair of Markdown documents through one atomic
// pointer change. Readers only see a pair from one revision.
func (m *Markdown) Commit(ctx context.Context, id string, previous, next memory.Documents) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	dir, err := m.libraryPath(id)
	if err != nil {
		return err
	}
	current, old, err := load(dir)
	if err != nil {
		return err
	}
	if current != previous {
		return memory.ErrStale
	}

	generation, err := os.MkdirTemp(dir, ".docs-")
	if err != nil {
		return fmt.Errorf("stage memory documents: %w", err)
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(generation)
		}
	}()
	if err := writeFile(filepath.Join(generation, "USER.md"), next.User); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(generation, "MEMORY.md"), next.Facts); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	base := filepath.Base(generation)
	if old == "" {
		if err := replaceFile(dir, "current", base); err != nil {
			return err
		}
		published = true
		return nil
	}
	prior, err := readPointer(dir, "previous")
	if err != nil {
		return err
	}
	if err := replaceFile(dir, "previous", old); err != nil {
		return err
	}
	if err := replaceFile(dir, "current", base); err != nil {
		if prior == "" {
			_ = os.Remove(filepath.Join(dir, "previous"))
		} else {
			_ = replaceFile(dir, "previous", prior)
		}
		return err
	}
	published = true
	if prior != "" && prior != old && prior != base && validGeneration(prior) {
		if err := os.RemoveAll(filepath.Join(dir, prior)); err != nil {
			return fmt.Errorf("remove retired memory revision: %w", err)
		}
	}
	return nil
}

// Undo swaps the current pointer back to the single retained previous generation.
func (m *Markdown) Undo(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := m.libraryPath(id)
	if err != nil {
		return err
	}
	current, err := readPointer(dir, "current")
	if err != nil {
		return err
	}
	previous, err := readPointer(dir, "previous")
	if err != nil {
		return err
	}
	if previous == "" || previous == current {
		return errors.New("memory has no previous revision")
	}
	if _, err := os.Stat(filepath.Join(dir, previous)); err != nil {
		return fmt.Errorf("open previous memory revision: %w", err)
	}
	if err := replaceFile(dir, "current", previous); err != nil {
		return fmt.Errorf("restore previous memory revision: %w", err)
	}
	if current == "" {
		if err := os.Remove(filepath.Join(dir, "previous")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("restore previous memory revision: %w", err)
		}
		return nil
	}
	if err := replaceFile(dir, "previous", current); err != nil {
		_ = replaceFile(dir, "current", current)
		return fmt.Errorf("restore previous memory revision: %w", err)
	}
	return nil
}

func load(dir string) (memory.Documents, string, error) {
	generation, err := readPointer(dir, "current")
	if err != nil || generation == "" {
		return memory.Documents{}, "", err
	}
	user, err := readText(filepath.Join(dir, generation, "USER.md"), 128000)
	if err != nil {
		return memory.Documents{}, "", err
	}
	facts, err := readText(filepath.Join(dir, generation, "MEMORY.md"), 128000)
	if err != nil {
		return memory.Documents{}, "", err
	}
	return memory.Documents{User: user, Facts: facts}, generation, nil
}

func readPointer(dir, name string) (string, error) {
	generation, err := readText(filepath.Join(dir, name), 64)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	generation = strings.TrimSpace(generation)
	if generation == "" {
		return "", nil
	}
	if !validGeneration(generation) {
		return "", errors.New("invalid memory document revision")
	}
	return generation, nil
}

func validGeneration(name string) bool {
	return strings.HasPrefix(name, ".docs-") && len(name) > len(".docs-") && filepath.Base(name) == name
}

func (m *Markdown) libraryPath(id string) (string, error) {
	if !memory.ValidLibraryID(id) {
		return "", errors.New("invalid memory library ID")
	}
	path := filepath.Join(m.root, id)
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("open memory library: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("invalid memory library directory")
	}
	return path, nil
}

func validateLibrary(ctx context.Context, library memory.Library) error {
	if !memory.ValidLibraryID(library.ID) || strings.TrimSpace(library.Name) == "" || len(library.Name) > 1024 {
		return errors.New("invalid memory library")
	}
	return ctx.Err()
}

func readText(path string, limit int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open memory file: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return "", fmt.Errorf("read memory file: %w", err)
	}
	if int64(len(data)) > limit {
		return "", errors.New("memory file exceeds the size limit")
	}
	return string(data), nil
}

func writeFile(path, text string) error {
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write memory file: %w", err)
	}
	return nil
}

func replaceFile(dir, name, content string) error {
	file, err := os.CreateTemp(dir, ".write-")
	if err != nil {
		return fmt.Errorf("stage memory file: %w", err)
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(content)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write staged memory file: %w", err)
	}
	if err := os.Rename(file.Name(), filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("publish memory file: %w", err)
	}
	return nil
}

var (
	_ memory.Store     = (*Markdown)(nil)
	_ memory.UndoStore = (*Markdown)(nil)
)
