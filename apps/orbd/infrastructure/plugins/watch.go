package plugins

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

func (m *Manager) loop() {
	defer m.wg.Done()
	tick := time.NewTicker(m.interval)
	defer tick.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-tick.C:
			m.scan()
			m.flushPending()
			m.PromoteQueued()
			m.tickWatches()
			m.fillModels()
		}
	}
}

func (m *Manager) watchTargetsLocked() map[domain.PluginID]string {
	out := map[domain.PluginID]string{}
	for id, st := range m.state.Plugins {
		if plugin.IsBuiltIn(id) {
			continue
		}
		if st.Dev && st.Path != "" {
			out[id] = st.Path
			continue
		}
		if st.Source == domain.PluginOrb {
			out[id] = m.installDir(id)
		}
	}
	return out
}

func (m *Manager) scan() {
	m.mu.Lock()
	targets := m.watchTargetsLocked()
	m.mu.Unlock()
	for id, dir := range targets {
		sig := folderSignature(dir)
		m.mu.Lock()
		prev, seen := m.baseline[id]
		if !seen {
			m.baseline[id] = sig
			m.mu.Unlock()
			continue
		}
		if sig == prev {
			delete(m.pending, id)
			m.mu.Unlock()
			continue
		}
		stamp, ok := m.pending[id]
		if !ok || stamp.Sig != sig {
			m.pending[id] = watchStamp{Sig: sig, At: m.now()}
		}
		m.mu.Unlock()
	}
}

func (m *Manager) flushPending() {
	m.mu.Lock()
	now := m.now()
	var due []domain.PluginID
	for id, stamp := range m.pending {
		if now.Sub(stamp.At) < m.debounce {
			continue
		}
		m.baseline[id] = stamp.Sig
		delete(m.pending, id)
		due = append(due, id)
	}
	m.mu.Unlock()
	for _, id := range due {
		m.onWatch(id)
	}
}

func (m *Manager) onWatch(id domain.PluginID) {
	report, dir, n, err := m.snapshotFolder(id)
	if err != nil {
		if m.log != nil {
			m.log.Warn("plugin watch", "plugin", id, "err", err)
		}
		return
	}
	if len(report.Problems) > 0 {
		m.mu.Lock()
		st := m.state.Plugins[id]
		if m.running[id] == nil {
			st.Enabled = false
		}
		m.state.Plugins[id] = st
		m.noteProblemsLocked(id, 0, report.Problems)
		m.mu.Unlock()
		m.touch()
		return
	}
	if err := m.routeGeneration(id, n, dir, report, false); err != nil && m.log != nil {
		m.log.Warn("plugin swap", "plugin", id, "err", err)
	}
}

func folderSignature(dir string) string {
	var b strings.Builder
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".archive") {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		fmt.Fprintf(&b, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
		return nil
	})
	return b.String()
}
