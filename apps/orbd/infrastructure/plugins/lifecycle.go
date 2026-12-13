package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"orb.local/core/domain"
	"orb.local/core/jsonschema"
	"orb.local/core/plugin"
)

// Enable turns a plugin on or off. Missing permissions are asked in the Feed.
func (m *Manager) Enable(id domain.PluginID, on bool) error {
	if plugin.IsBuiltIn(id) {
		return m.enableBuiltIn(id, on)
	}
	m.mu.Lock()
	st, ok := m.state.Plugins[id]
	if !ok {
		m.mu.Unlock()
		return errors.New("That plugin is not installed.")
	}
	if !on {
		if !st.Enabled && m.running[id] == nil {
			m.mu.Unlock()
			return nil
		}
		name := m.displayLocked(id)
		m.mu.Unlock()
		if err := m.host.Stop(id); err != nil {
			return err
		}
		m.mu.Lock()
		st = m.state.Plugins[id]
		st.Enabled = false
		m.state.Plugins[id] = st
		delete(m.running, id)
		delete(m.queued, id)
		m.recordLocked(domain.ChangeDisabled, id, "Turned off "+name, "", domain.PluginUser, undoBody{Enabled: true, Generation: st.Live}, true)
		m.recomputeLocked()
		err := m.saveLocked()
		m.mu.Unlock()
		m.emitApply()
		m.touch()
		return err
	}
	report, dir, n, err := m.prepareLocked(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	missing := plugin.Missing(granted(st), report.Permissions)
	if len(plugin.Widened(granted(st), report.Permissions)) > 0 {
		missing = plugin.Widened(granted(st), report.Permissions)
	}
	name := report.Manifest.Name
	m.mu.Unlock()
	if len(missing) > 0 {
		return m.ask(id, n, dir, report, missing, true)
	}
	if err := m.swapIn(id, n, dir, report, domain.ChangeEnabled, "Turned on "+name, ""); err != nil {
		return err
	}
	return nil
}

func (m *Manager) enableBuiltIn(id domain.PluginID, on bool) error {
	item := builtinByID(id, "en")
	if !on && (item.Protected || !item.Optional) {
		return fmt.Errorf("%s stays on.", item.Name)
	}
	m.mu.Lock()
	st := m.state.Plugins[id]
	st.Enabled = on
	st.Source = domain.PluginBuiltIn
	if st.InstalledAt.IsZero() {
		st.InstalledAt = m.now()
	}
	m.state.Plugins[id] = st
	kind := domain.ChangeEnabled
	title := "Turned on " + item.Name
	if !on {
		kind = domain.ChangeDisabled
		title = "Turned off " + item.Name
	}
	m.recordLocked(kind, id, title, "", domain.PluginUser, undoBody{Enabled: !on}, true)
	m.recomputeLocked()
	err := m.saveLocked()
	m.mu.Unlock()
	m.emitApply()
	m.touch()
	return err
}

// Reload reads the folder again and swaps a clean generation in.
func (m *Manager) Reload(id domain.PluginID) error {
	if plugin.IsBuiltIn(id) {
		return errors.New("That part of Orb has no folder to reload.")
	}
	report, dir, n, err := m.snapshotFolder(id)
	if err != nil {
		return err
	}
	if len(report.Problems) > 0 {
		m.mu.Lock()
		m.noteProblemsLocked(id, n, report.Problems)
		err = m.saveLocked()
		m.mu.Unlock()
		m.touch()
		return err
	}
	return m.routeGeneration(id, n, dir, report, true)
}

// Rollback makes an archived generation live.
func (m *Manager) Rollback(id domain.PluginID, generation int) error {
	if plugin.IsBuiltIn(id) {
		return errors.New("That part of Orb has no earlier version.")
	}
	m.mu.Lock()
	st, ok := m.state.Plugins[id]
	if !ok {
		m.mu.Unlock()
		return errors.New("That plugin is not installed.")
	}
	if err := plugin.RollbackTarget(st.Generations, st.Live, generation); err != nil {
		m.mu.Unlock()
		return errors.New(err.Error())
	}
	prev := st.Live
	m.mu.Unlock()
	dir := m.archiveDir(id, generation)
	report := plugin.Check(os.DirFS(dir), m.env(id))
	if len(report.Problems) > 0 {
		return errors.New(report.Problems[0].Message)
	}
	if widened := plugin.Widened(granted(st), report.Permissions); len(widened) > 0 {
		return m.ask(id, generation, dir, report, widened, false)
	}
	if m.voiceBusy() {
		m.mu.Lock()
		m.queued[id] = queuedGen{N: generation, Dir: dir, Report: report}
		m.mu.Unlock()
		return nil
	}
	return m.swapIn(id, generation, dir, report, domain.ChangeRollback, "Rolled back "+report.Manifest.Name, "", prev)
}

// Remove turns a plugin off and moves its folder to the Trash.
func (m *Manager) Remove(id domain.PluginID) error {
	if plugin.IsBuiltIn(id) {
		item := builtinByID(id, "en")
		return fmt.Errorf("%s cannot be removed.", item.Name)
	}
	m.mu.Lock()
	st, ok := m.state.Plugins[id]
	if !ok {
		m.mu.Unlock()
		return errors.New("That plugin is not installed.")
	}
	name := m.displayLocked(id)
	dev, path := st.Dev, st.Path
	m.mu.Unlock()
	if err := m.host.Stop(id); err != nil {
		return err
	}
	trashPath := ""
	var err error
	if !dev {
		trash := m.hooks.Trash
		if trash == nil {
			trash = trashDir
		}
		trashPath, err = trash(m.installDir(id))
		if err != nil {
			return err
		}
	}
	m.mu.Lock()
	delete(m.state.Plugins, id)
	delete(m.running, id)
	delete(m.queued, id)
	m.dropFeedLocked(id)
	m.recordLocked(domain.ChangeRemoved, id, "Removed "+name, "", domain.PluginUser, undoBody{
		Trash: trashPath, Path: path, Dev: dev, Source: domain.PluginUser, Enabled: st.Enabled, Generation: st.Live,
	}, true)
	m.recomputeLocked()
	err = m.saveLocked()
	m.mu.Unlock()
	m.emitApply()
	m.touch()
	return err
}

// Configure sets a plugin's settings. A value the schema refuses is not saved.
func (m *Manager) Configure(id domain.PluginID, values json.RawMessage) error {
	m.mu.Lock()
	defer func() {
		m.mu.Unlock()
	}()
	schema := m.schemaLocked(id)
	if len(bytes.TrimSpace(schema)) == 0 {
		return errors.New("That plugin has no settings.")
	}
	st := m.state.Plugins[id]
	if plugin.IsBuiltIn(id) {
		if st.Source == "" {
			st.Source = domain.PluginBuiltIn
			st.Enabled = true
			st.InstalledAt = m.now()
		}
	} else if _, ok := m.state.Plugins[id]; !ok {
		return errors.New("That plugin is not installed.")
	}
	current := st.Settings
	if len(bytes.TrimSpace(current)) == 0 {
		current = jsonschema.Defaults(schema)
	}
	next, err := applyValues(schema, current, values)
	if err != nil {
		return err
	}
	prev := append(json.RawMessage(nil), st.Settings...)
	st.Settings = next
	m.state.Plugins[id] = st
	name := m.displayLocked(id)
	m.recordLocked(domain.ChangeTuned, id, "Changed settings of "+name, "", domain.PluginUser, undoBody{Settings: prev}, true)
	m.recomputeLocked()
	if err := m.saveLocked(); err != nil {
		return err
	}
	m.mu.Unlock()
	m.emitApply()
	m.touch()
	m.mu.Lock()
	return nil
}

func applyValues(schema, current, patch json.RawMessage) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(patch, &obj) != nil || obj == nil {
		return nil, errors.New("Settings must be a JSON object.")
	}
	keys := make([]string, 0, len(obj))
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	next := current
	for _, key := range keys {
		updated, problems := plugin.Set(schema, next, key, obj[key])
		if len(problems) > 0 {
			return nil, errors.New(problems[0].Message)
		}
		next = updated
	}
	if problems := jsonschema.Validate(schema, next); len(problems) > 0 {
		return nil, errors.New(problems[0].Message)
	}
	return next, nil
}

// Undo reverts one change.
func (m *Manager) Undo(id domain.ChangeID) error {
	m.mu.Lock()
	idx := -1
	for i := range m.changes {
		if m.changes[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return errors.New("That change is not in the history.")
	}
	ch := m.changes[idx]
	if !ch.Undoable || ch.Undone != "" {
		m.mu.Unlock()
		return errors.New("That change cannot be undone.")
	}
	body := m.undo[id]
	m.undoing = id
	m.mu.Unlock()
	err := m.applyUndo(ch, body)
	m.mu.Lock()
	if m.undoing == id {
		m.undoing = ""
	}
	m.mu.Unlock()
	return err
}

func (m *Manager) applyUndo(ch domain.Change, body undoBody) error {
	switch ch.Kind {
	case domain.ChangeInstalled:
		return m.Remove(ch.Plugin)
	case domain.ChangeEnabled:
		return m.Enable(ch.Plugin, false)
	case domain.ChangeDisabled:
		return m.Enable(ch.Plugin, true)
	case domain.ChangeTuned:
		m.mu.Lock()
		st := m.state.Plugins[ch.Plugin]
		st.Settings = body.Settings
		m.state.Plugins[ch.Plugin] = st
		m.finishUndoLocked(ch.ID, domain.ChangeTuned, ch.Plugin, "Undid a settings change")
		m.recomputeLocked()
		err := m.saveLocked()
		m.mu.Unlock()
		m.emitApply()
		m.touch()
		return err
	case domain.ChangeUpdated, domain.ChangeRollback:
		if body.Previous <= 0 {
			return errors.New("That change cannot be undone.")
		}
		return m.Rollback(ch.Plugin, body.Previous)
	case domain.ChangeRemoved:
		return m.restoreRemoved(ch, body)
	default:
		return errors.New("That change cannot be undone.")
	}
}

func (m *Manager) restoreRemoved(ch domain.Change, body undoBody) error {
	if body.Dev {
		if body.Path == "" {
			return errors.New("That change cannot be undone.")
		}
		if _, err := os.Stat(body.Path); err != nil {
			return errors.New("That folder is gone.")
		}
		return m.Install(body.Path)
	}
	if body.Trash == "" {
		return errors.New("That change cannot be undone.")
	}
	if _, err := os.Stat(body.Trash); err != nil {
		return errors.New("That plugin is no longer in the Trash.")
	}
	dest := m.installDir(ch.Plugin)
	if err := os.Rename(body.Trash, dest); err != nil {
		if err := copyTree(body.Trash, dest); err != nil {
			return fmt.Errorf("restore plugin: %w", err)
		}
		_ = os.RemoveAll(body.Trash)
	}
	if err := m.Install(dest); err != nil {
		return err
	}
	// Install of a folder with a manifest dev-links it. A restored copy should
	// live under plugins/<id>, so clear the dev link when the folder is ours.
	m.mu.Lock()
	st := m.state.Plugins[ch.Plugin]
	if st.Dev && filepath.Clean(st.Path) == filepath.Clean(dest) {
		st.Dev = false
		st.Path = ""
		m.state.Plugins[ch.Plugin] = st
		if err := m.saveLocked(); err != nil {
			m.mu.Unlock()
			return err
		}
	}
	m.mu.Unlock()
	m.touch()
	return nil
}

func (m *Manager) markUndone(id domain.ChangeID, kind domain.ChangeKind, plugin domain.PluginID, title string) {
	m.mu.Lock()
	m.finishUndoLocked(id, kind, plugin, title)
	_ = m.saveLocked()
	m.mu.Unlock()
	m.touch()
}

func (m *Manager) finishUndoLocked(id domain.ChangeID, kind domain.ChangeKind, plugin domain.PluginID, title string) {
	for i := range m.changes {
		if m.changes[i].ID == id {
			m.changes[i].Undoable = false
			m.changes[i].Undone = m.recordLocked(kind, plugin, title, "", domain.PluginUser, undoBody{}, false)
			return
		}
	}
}

// NoteFailure counts a connector, view, or hook failure.
func (m *Manager) NoteFailure(id domain.PluginID, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.noteFailureLocked(id, reason)
}

func (m *Manager) noteFailureLocked(id domain.PluginID, reason string) {
	now := m.now()
	var kept []time.Time
	for _, at := range m.hits[id] {
		if now.Sub(at) < healthWindow {
			kept = append(kept, at)
		}
	}
	kept = append(kept, now)
	m.hits[id] = kept
	m.samples = append(m.samples, signalSample{Name: "plugin_health", Value: 1, At: now, Day: now.Format("2006-01-02")})
	if len(kept) < healthLimit {
		return
	}
	m.hits[id] = nil
	m.failLocked(id, reason)
}

func (m *Manager) failLocked(id domain.PluginID, reason string) {
	st := m.state.Plugins[id]
	prev := 0
	if live := m.running[id]; live != nil {
		prev = live.previous
	}
	if prev == 0 {
		for _, gen := range st.Generations {
			if gen.N < st.Live && gen.N > prev {
				prev = gen.N
			}
		}
	}
	name := m.displayLocked(id)
	m.mu.Unlock()
	_ = m.host.Stop(id)
	restored := false
	if prev > 0 {
		dir := m.archiveDir(id, prev)
		report := plugin.Check(os.DirFS(dir), m.env(id))
		if len(report.Problems) == 0 {
			if err := m.swapIn(id, prev, dir, report, "", "", ""); err == nil {
				restored = true
			}
		}
	}
	m.mu.Lock()
	m.broken[id] = reason
	st = m.state.Plugins[id]
	if !restored {
		st.Enabled = false
		st.Live = 0
		delete(m.running, id)
		m.state.Plugins[id] = st
	}
	kind := domain.ChangeDisabled
	title := name + " stopped"
	if restored {
		kind = domain.ChangeRollback
		title = "Restored the previous " + name
	}
	m.recordLocked(kind, id, title, reason, domain.PluginOrb, undoBody{}, false)
	m.recomputeLocked()
	_ = m.saveLocked()
	m.postFailure(id, name, reason)
}

func (m *Manager) postFailure(id domain.PluginID, name, reason string) {
	item := domain.FeedItem{
		ID: domain.FeedID("plugin-fail-" + string(id)), Kind: domain.FeedWatch,
		Title: name + " stopped", Body: reason, Plugin: id, Source: "Plugins", CreatedAt: m.now(),
	}
	m.feed = append(m.feed, item)
	m.mu.Unlock()
	m.touch()
	m.mu.Lock()
}

func (m *Manager) prepareLocked(id domain.PluginID) (plugin.Report, string, int, error) {
	st, ok := m.state.Plugins[id]
	if !ok {
		return plugin.Report{}, "", 0, errors.New("That plugin is not installed.")
	}
	dir := m.folderLocked(id)
	m.mu.Unlock()
	report := plugin.Check(os.DirFS(dir), m.env(id))
	m.mu.Lock()
	if len(report.Problems) > 0 {
		m.noteProblemsLocked(id, 0, report.Problems)
		_ = m.saveLocked()
		if len(report.Problems) > 0 {
			return report, dir, 0, errors.New(report.Problems[0].Message)
		}
	}
	st = m.state.Plugins[id]
	n := plugin.NextGeneration(st.Generations)
	if st.Live == 0 && len(st.Generations) == 1 && len(st.Generations[0].Problems) == 0 {
		n = st.Generations[0].N
		return report, m.generationDir(id, st, n), n, nil
	}
	if err := m.archiveLocked(id, n, dir, report, "Enabled"); err != nil {
		return report, "", 0, err
	}
	return report, m.archiveDir(id, n), n, nil
}

func (m *Manager) generationDir(id domain.PluginID, st plugin.PluginState, n int) string {
	if st.Dev && st.Path != "" && st.Live == 0 {
		return st.Path
	}
	archived := m.archiveDir(id, n)
	if _, err := os.Stat(archived); err == nil {
		return archived
	}
	return m.folderLocked(id)
}

func (m *Manager) snapshotFolder(id domain.PluginID) (plugin.Report, string, int, error) {
	m.mu.Lock()
	if _, ok := m.state.Plugins[id]; !ok {
		m.mu.Unlock()
		return plugin.Report{}, "", 0, errors.New("That plugin is not installed.")
	}
	dir := m.folderLocked(id)
	m.mu.Unlock()
	report := plugin.Check(os.DirFS(dir), m.env(id))
	if len(report.Problems) > 0 {
		return report, dir, 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := plugin.NextGeneration(m.state.Plugins[id].Generations)
	if err := m.archiveLocked(id, n, dir, report, "Reloaded"); err != nil {
		return report, "", 0, err
	}
	return report, m.archiveDir(id, n), n, nil
}

func (m *Manager) archiveLocked(id domain.PluginID, n int, dir string, report plugin.Report, note string) error {
	arch := m.archiveDir(id, n)
	if err := os.RemoveAll(arch); err != nil {
		return fmt.Errorf("archive plugin: %w", err)
	}
	if err := copyTree(dir, arch); err != nil {
		return err
	}
	st := m.state.Plugins[id]
	by := st.Source
	if by == "" {
		by = domain.PluginUser
	}
	st.Generations = plugin.KeepGenerations(append(st.Generations, plugin.Generation{
		N: n, Version: report.Manifest.Version, At: m.now(), By: by, Note: note,
	}))
	m.state.Plugins[id] = st
	return m.saveLocked()
}

func (m *Manager) noteProblemsLocked(id domain.PluginID, n int, problems []domain.PluginProblem) {
	st := m.state.Plugins[id]
	if n > 0 {
		for i := range st.Generations {
			if st.Generations[i].N == n {
				st.Generations[i].Problems = problems
			}
		}
	}
	m.state.Plugins[id] = st
	_ = m.saveLocked()
}

func granted(st plugin.PluginState) []domain.PluginPermission {
	var out []domain.PluginPermission
	for _, p := range st.Granted {
		if p.Granted {
			out = append(out, p)
		}
	}
	return out
}

func builtinByID(id domain.PluginID, lang string) plugin.BuiltIn {
	for _, item := range builtinCatalog(lang) {
		if item.ID == id {
			return item
		}
	}
	return plugin.BuiltIn{ID: id, Name: string(id)}
}

func (m *Manager) displayLocked(id domain.PluginID) string {
	if plugin.IsBuiltIn(id) {
		return builtinByID(id, m.language()).Name
	}
	if live := m.running[id]; live != nil && live.manifest.Name != "" {
		return live.manifest.Name
	}
	return string(id)
}

func (m *Manager) schemaLocked(id domain.PluginID) json.RawMessage {
	if plugin.IsBuiltIn(id) {
		for _, item := range builtinCatalog(m.language()) {
			if item.ID == id {
				return item.Settings
			}
		}
	}
	if live := m.running[id]; live != nil {
		return live.manifest.Settings
	}
	dir := m.folderLocked(id)
	report := plugin.Check(os.DirFS(dir), m.envLocked(id))
	return report.Manifest.Settings
}

func (m *Manager) routeGeneration(id domain.PluginID, n int, dir string, report plugin.Report, explicit bool) error {
	m.mu.Lock()
	st := m.state.Plugins[id]
	widened := plugin.Widened(granted(st), report.Permissions)
	source := st.Source
	enabled := st.Enabled || m.running[id] != nil
	m.mu.Unlock()
	if len(widened) > 0 {
		return m.ask(id, n, dir, report, widened, false)
	}
	if !explicit && source == domain.PluginOrb {
		switch m.selfImprove() {
		case domain.SelfImproveOff:
			return nil
		default:
			return m.ask(id, n, dir, report, nil, false)
		}
	}
	if !enabled && !explicit {
		return nil
	}
	if m.voiceBusy() {
		m.mu.Lock()
		m.queued[id] = queuedGen{N: n, Dir: dir, Report: report}
		m.mu.Unlock()
		return nil
	}
	kind := domain.ChangeUpdated
	title := "Updated " + report.Manifest.Name
	if explicit && !enabled {
		kind = domain.ChangeEnabled
		title = "Turned on " + report.Manifest.Name
	}
	return m.swapIn(id, n, dir, report, kind, title, "")
}

func (m *Manager) swapIn(id domain.PluginID, n int, dir string, report plugin.Report, kind domain.ChangeKind, title, why string, prev ...int) error {
	var live *livePlugin
	err := m.host.Swap(id, func(scope *plugin.Scope) error {
		got, stageErr := m.stage(scope, id, dir, n, report)
		if stageErr != nil {
			return stageErr
		}
		live = got
		return nil
	})
	m.mu.Lock()
	st := m.state.Plugins[id]
	if err != nil {
		problem := domain.PluginProblem{Message: oneLine(err.Error())}
		m.noteProblemsLocked(id, n, []domain.PluginProblem{problem})
		if m.running[id] == nil {
			st.Enabled = false
		}
		m.state.Plugins[id] = st
		_ = m.saveLocked()
		m.mu.Unlock()
		m.touch()
		return errors.New(problem.Message)
	}
	previous := st.Live
	if len(prev) > 0 && prev[0] > 0 {
		previous = prev[0]
	}
	live.previous = previous
	m.running[id] = live
	st.Enabled = true
	st.Live = n
	st.Proposal = 0
	st.Asked = nil
	for i := range st.Generations {
		if st.Generations[i].N == n {
			st.Generations[i].Problems = nil
		}
	}
	m.state.Plugins[id] = st
	delete(m.queued, id)
	m.dropFeedLocked(id)
	if kind != "" {
		delete(m.broken, id)
		m.recordLocked(kind, id, title, why, actor(st.Source), undoBody{Generation: n, Previous: previous}, true)
	}
	m.recomputeLocked()
	saveErr := m.saveLocked()
	m.mu.Unlock()
	m.emitApply()
	m.touch()
	return saveErr
}

func actor(source domain.PluginSource) domain.PluginSource {
	if source == domain.PluginOrb {
		return domain.PluginOrb
	}
	return domain.PluginUser
}

func (m *Manager) generationNumber(id domain.PluginID) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Plugins[id].Live
}

// PromoteQueued swaps generations that waited for the voice turn to end.
func (m *Manager) PromoteQueued() {
	if m == nil || m.voiceBusy() {
		return
	}
	m.mu.Lock()
	queued := m.queued
	m.queued = map[domain.PluginID]queuedGen{}
	m.mu.Unlock()
	for id, item := range queued {
		_ = m.swapIn(id, item.N, item.Dir, item.Report, domain.ChangeUpdated, "Updated "+item.Report.Manifest.Name, "")
	}
}
