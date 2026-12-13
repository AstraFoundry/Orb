package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

func (m *Manager) load() error {
	if err := readJSON(filepath.Join(m.dir, "state.json"), &m.state); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if m.state.Plugins == nil {
		m.state.Plugins = map[domain.PluginID]plugin.PluginState{}
	}
	if err := readJSON(filepath.Join(m.dir, "changes.json"), &m.changes); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := readJSON(filepath.Join(m.dir, "undo.json"), &m.undo); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if m.undo == nil {
		m.undo = map[domain.ChangeID]undoBody{}
	}
	for id, st := range m.state.Plugins {
		st.Generations = plugin.KeepGenerations(st.Generations)
		m.state.Plugins[id] = st
	}
	m.loadDrafts()
	m.loadSelf()
	return nil
}

func (m *Manager) saveLocked() error {
	if err := writeJSON(filepath.Join(m.dir, "state.json"), m.state); err != nil {
		return err
	}
	changes := m.changes
	if len(changes) > changeCap {
		changes = changes[:changeCap]
	}
	if err := writeJSON(filepath.Join(m.dir, "changes.json"), changes); err != nil {
		return err
	}
	return writeJSON(filepath.Join(m.dir, "undo.json"), m.undo)
}

func readJSON(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, data)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	ok = true
	return nil
}

func copyTree(src, dst string) error {
	if _, err := os.Lstat(src); err != nil {
		return fmt.Errorf("copy plugin: %w", err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return fmt.Errorf("copy plugin: %w", err)
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.IsDir():
			return os.MkdirAll(target, 0o755)
		default:
			return copyFile(path, target, info.Mode())
		}
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("copy %s: %w", filepath.Base(src), err)
	}
	return nil
}

func (m *Manager) archiveDir(id domain.PluginID, n int) string {
	return filepath.Join(m.dir, ".archive", string(id), fmt.Sprintf("%d", n))
}

func (m *Manager) installDir(id domain.PluginID) string {
	return filepath.Join(m.dir, string(id))
}

func (m *Manager) folderLocked(id domain.PluginID) string {
	st := m.state.Plugins[id]
	if st.Dev && st.Path != "" {
		return st.Path
	}
	return m.installDir(id)
}

func (m *Manager) recordLocked(kind domain.ChangeKind, id domain.PluginID, title, why string, by domain.PluginSource, body undoBody, lockPrevious bool) domain.ChangeID {
	undoable := lockPrevious
	linking := m.undoing
	if linking != "" {
		undoable = false
	}
	if lockPrevious {
		for i := range m.changes {
			if m.changes[i].Plugin == id && m.changes[i].Undoable && m.changes[i].Undone == "" {
				m.changes[i].Undoable = false
			}
		}
	}
	m.seq++
	changeID := domain.ChangeID(fmt.Sprintf("c%d-%d", m.now().UnixNano(), m.seq))
	m.changes = append([]domain.Change{{
		ID: changeID, At: m.now(), By: by, Kind: kind, Plugin: id,
		Title: title, Why: why, Undoable: undoable,
	}}, m.changes...)
	if linking != "" {
		for i := range m.changes {
			if m.changes[i].ID == linking {
				m.changes[i].Undoable = false
				m.changes[i].Undone = changeID
			}
		}
		m.undoing = ""
	}
	sort.SliceStable(m.changes, func(i, j int) bool { return m.changes[i].At.After(m.changes[j].At) })
	if len(m.changes) > changeCap {
		m.changes = m.changes[:changeCap]
	}
	body.Kind = kind
	body.Plugin = id
	m.undo[changeID] = body
	return changeID
}

func trashDir(dir string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the Trash: %w", err)
	}
	dest := filepath.Join(home, ".Trash", "orb-"+filepath.Base(dir)+"-"+fmt.Sprintf("%d", time.Now().UnixNano()))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", fmt.Errorf("open the Trash: %w", err)
	}
	if err := os.Rename(dir, dest); err != nil {
		if copyErr := copyTree(dir, dest); copyErr != nil {
			return "", fmt.Errorf("move the plugin to the Trash: %w", err)
		}
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			return "", fmt.Errorf("move the plugin to the Trash: %w", rmErr)
		}
	}
	return dest, nil
}
