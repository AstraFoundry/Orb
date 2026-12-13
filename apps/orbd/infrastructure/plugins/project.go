package plugins

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"

	"orb.local/core/domain"
	"orb.local/core/orbstyle"
	"orb.local/core/plugin"
)

// Projection is the plugin slice of application.State.
type Projection struct {
	Plugins []domain.Plugin
	Views   []domain.PluginView
	Tools   []domain.PluginTool
	Themes  []domain.Theme
	Changes []domain.Change
}

// Project fills Plugins, Views, Tools, Themes, and Changes.
// theme is cleared when that theme is no longer offered.
func (m *Manager) Project(theme string) (Projection, string) {
	if m == nil {
		return Projection{}, theme
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recomputeLocked()
	out := Projection{Changes: append([]domain.Change(nil), m.changes...)}
	for _, item := range builtinCatalog(m.language()) {
		out.Plugins = append(out.Plugins, m.builtinPlugin(item))
	}
	var installed []domain.Plugin
	for id, st := range m.state.Plugins {
		if plugin.IsBuiltIn(id) {
			continue
		}
		installed = append(installed, m.installedPlugin(id, st))
	}
	sort.Slice(installed, func(i, j int) bool {
		if installed[i].Name == installed[j].Name {
			return installed[i].ID < installed[j].ID
		}
		return installed[i].Name < installed[j].Name
	})
	installed = m.applyDraftsLocked(installed)
	out.Plugins = append(out.Plugins, installed...)
	seenTheme := theme == ""
	for _, id := range m.runningOrder() {
		live := m.running[id]
		out.Views = append(out.Views, live.views...)
		for _, tool := range live.manifest.Contributes.Tools {
			out.Tools = append(out.Tools, domain.PluginTool{
				Plugin: id,
				Tool: domain.PageTool{
					Name: tool.Name, Description: tool.Description,
					Parameters: tool.Parameters, Risk: tool.Risk,
				},
				Pages:  append([]string(nil), tool.Pages...),
				Action: tool.Action,
			})
		}
		for _, themeItem := range live.manifest.Contributes.Themes {
			item := domain.Theme{
				ID: themeItem.ID, Plugin: id, Name: themeItem.Name, Accent: themeItem.Accent,
			}
			if len(bytes.TrimSpace(themeItem.Orb)) > 0 {
				var style orbstyle.Style
				if json.Unmarshal(themeItem.Orb, &style) == nil {
					item.Orb = &style
				}
			}
			if theme != "" && theme == item.ID {
				seenTheme = true
			}
			out.Themes = append(out.Themes, item)
		}
	}
	if !seenTheme {
		theme = ""
	}
	return out, theme
}

func (m *Manager) builtinPlugin(item plugin.BuiltIn) domain.Plugin {
	st := m.state.Plugins[item.ID]
	status := domain.PluginOn
	if st.Source == domain.PluginBuiltIn && !st.Enabled {
		status = domain.PluginOff
	}
	p := domain.Plugin{
		ID: item.ID, Name: item.Name, Description: item.Description, Icon: builtinIcon(item.ID),
		Source: domain.PluginBuiltIn, Status: status, Optional: item.Optional, Protected: item.Protected,
		UpdatedAt: st.InstalledAt,
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = m.now()
	}
	if len(bytes.TrimSpace(item.Settings)) > 0 {
		values, _ := plugin.Values(item.Settings, st.Settings)
		p.Settings = &domain.PluginSettings{Schema: item.Settings, Values: values}
	}
	p.Patched = append([]domain.PluginPatch(nil), m.patched[item.ID]...)
	return p
}

func (m *Manager) installedPlugin(id domain.PluginID, st plugin.PluginState) domain.Plugin {
	p := domain.Plugin{
		ID: id, Name: string(id), Source: st.Source, Path: m.folderLocked(id),
		UpdatedAt: st.InstalledAt, Generation: st.Live,
		Permissions: append([]domain.PluginPermission(nil), st.Granted...),
	}
	if p.Source == "" {
		p.Source = domain.PluginUser
	}
	if live := m.running[id]; live != nil {
		p.Name = live.manifest.Name
		p.Description = live.manifest.Description
		p.Version = live.manifest.Version
		p.Icon = live.manifest.Icon
		p.Contributes = live.report.Contributes
		if live.report.Settings != nil {
			p.Settings = live.report.Settings
		}
	} else if report := m.cachedReport(id, st); report.Manifest.ID != "" || len(report.Problems) > 0 {
		p.Name = report.Manifest.Name
		p.Description = report.Manifest.Description
		p.Version = report.Manifest.Version
		p.Icon = report.Manifest.Icon
		p.Contributes = report.Contributes
		p.Problems = append(p.Problems, report.Problems...)
		if report.Settings != nil {
			p.Settings = report.Settings
		}
		if len(report.Permissions) > 0 && len(p.Permissions) == 0 {
			p.Permissions = report.Permissions
		}
	}
	if p.Name == "" {
		p.Name = string(id)
	}
	for _, gen := range st.Generations {
		p.Generations = append(p.Generations, domain.PluginGeneration{
			N: gen.N, Version: gen.Version, At: gen.At, By: gen.By, Note: gen.Note, Score: gen.Score,
			Live: gen.N == st.Live && m.running[id] != nil,
		})
		if gen.N == st.Live {
			p.Problems = append(p.Problems, gen.Problems...)
		}
	}
	switch {
	case m.broken[id] != "":
		p.Status = domain.PluginFailed
		if m.broken[id] != "" {
			p.Problems = append(p.Problems, domain.PluginProblem{Message: m.broken[id]})
		}
	case st.Proposal > 0 && m.running[id] == nil:
		p.Status = domain.PluginProposed
	case m.running[id] != nil:
		p.Status = domain.PluginOn
	case len(p.Problems) > 0 && st.Live == 0:
		p.Status = domain.PluginInvalid
	default:
		p.Status = domain.PluginOff
	}
	p.Patched = append([]domain.PluginPatch(nil), m.patched[id]...)
	return p
}

func (m *Manager) cachedReport(id domain.PluginID, st plugin.PluginState) plugin.Report {
	dir := m.folderLocked(id)
	if st.Live > 0 {
		archived := m.archiveDir(id, st.Live)
		if _, err := os.Stat(archived); err == nil {
			dir = archived
		}
	}
	return plugin.Check(os.DirFS(dir), m.envLocked(id))
}

func (m *Manager) recomputeLocked() {
	builtins := m.builtinsLocked()
	var live []plugin.Live
	for _, id := range m.runningOrder() {
		live = append(live, m.liveOf(id))
	}
	effective, patched, _ := plugin.Resolve(builtins, live)
	m.effect = effective
	m.patched = patched
	m.slots = map[string]string{}
	m.replace = false
	bySlot := map[string][]plugin.Fragment{}
	var skills []SkillRef
	for _, item := range live {
		for _, fragment := range item.Fragments {
			bySlot[fragment.Slot] = append(bySlot[fragment.Slot], fragment)
			if fragment.Slot == "voice.persona" && fragment.Replace {
				m.replace = true
			}
		}
		for _, skill := range item.Manifest.Contributes.Skills {
			skills = append(skills, SkillRef{Plugin: item.ID, Name: skill.Path, Dir: m.running[item.ID].dir})
		}
	}
	for slot, fragments := range bySlot {
		text, problems := plugin.Compose(slot, fragments)
		if len(problems) == 0 {
			m.slots[slot] = text
		}
	}
	m.skills = skills
	for id, raw := range effective {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		st := m.state.Plugins[id]
		if st.Source == "" {
			st.Source = domain.PluginBuiltIn
			st.Enabled = true
			st.InstalledAt = m.now()
		}
		m.state.Plugins[id] = st
	}
}

// Effective returns the resolved settings of one built-in plugin.
func (m *Manager) Effective(id domain.PluginID) json.RawMessage {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return append(json.RawMessage(nil), m.effect[id]...)
}
