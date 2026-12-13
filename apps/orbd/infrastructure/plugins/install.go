package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

// Install adds a plugin from a folder or a git address. It stays off.
func (m *Manager) Install(source string) error {
	source = strings.TrimSpace(source)
	if source == "" {
		return errors.New("That is not a folder or a git address.")
	}
	dev := false
	dir := source
	cleanup := func() {}
	if isGitAddress(source) {
		cloned, err := gitClone(source)
		if err != nil {
			return err
		}
		dir = cloned
		cleanup = func() { _ = os.RemoveAll(cloned) }
	} else {
		info, err := os.Stat(source)
		if err != nil || !info.IsDir() {
			return errors.New("That is not a folder or a git address.")
		}
		abs, err := filepath.Abs(source)
		if err != nil {
			return fmt.Errorf("install plugin: %w", err)
		}
		dir = abs
		if _, err := os.Stat(filepath.Join(dir, pluginManifest)); err != nil {
			if !foreignLayout(dir) {
				return errors.New("That folder is not an Orb plugin.")
			}
		} else {
			dev = true
		}
	}
	defer cleanup()

	work := dir
	if !dev {
		work = ""
	}
	id, report, copied, err := m.materialize(dir, work)
	if err != nil {
		return err
	}
	if plugin.IsBuiltIn(id) {
		if copied != "" && copied != dir {
			_ = os.RemoveAll(copied)
		}
		return fmt.Errorf("%s is part of Orb.", id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.state.Plugins[id]; exists {
		if copied != "" && copied != dir {
			_ = os.RemoveAll(copied)
		}
		return fmt.Errorf("%s is already installed.", report.Manifest.Name)
	}
	now := m.now()
	st := plugin.PluginState{
		Enabled: false, Dev: dev, Source: domain.PluginUser, InstalledAt: now,
		Settings: pluginSettingsOrEmpty(report),
	}
	if dev {
		st.Path = dir
	}
	if len(report.Problems) == 0 {
		n := 1
		arch := m.archiveDir(id, n)
		from := dir
		if !dev {
			from = m.installDir(id)
		}
		if err := os.RemoveAll(arch); err != nil {
			return fmt.Errorf("archive plugin: %w", err)
		}
		if err := copyTree(from, arch); err != nil {
			return err
		}
		st.Generations = []plugin.Generation{{
			N: n, Version: report.Manifest.Version, At: now, By: domain.PluginUser, Note: "Installed",
		}}
	}
	m.state.Plugins[id] = st
	name := report.Manifest.Name
	if name == "" {
		name = string(id)
	}
	title := "Installed " + name
	if len(report.Problems) > 0 {
		title = name + " needs a fix"
	}
	m.recordLocked(domain.ChangeInstalled, id, title, "", domain.PluginUser, undoBody{Path: st.Path, Dev: dev}, true)
	if err := m.saveLocked(); err != nil {
		return err
	}
	return nil
}

const pluginManifest = "orb-plugin.json"

func (m *Manager) materialize(src, devDir string) (domain.PluginID, plugin.Report, string, error) {
	dest := ""
	if devDir == "" {
		// Copied below once the id is known. Import into a temp copy first
		// when the folder is a foreign layout, so the user's folder is untouched.
	}
	checkDir := src
	if devDir == "" && foreignLayout(src) && !hasManifest(src) {
		tmp, err := os.MkdirTemp(m.dir, ".import-*")
		if err != nil {
			return "", plugin.Report{}, "", fmt.Errorf("import plugin: %w", err)
		}
		if err := copyTree(src, tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return "", plugin.Report{}, "", err
		}
		manifest, problems := plugin.Import(os.DirFS(tmp))
		if manifest.ID == "" {
			_ = os.RemoveAll(tmp)
			if len(problems) > 0 {
				return "", plugin.Report{}, "", errors.New(problems[0].Message)
			}
			return "", plugin.Report{}, "", errors.New("That folder is not an Orb plugin.")
		}
		raw, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			_ = os.RemoveAll(tmp)
			return "", plugin.Report{}, "", fmt.Errorf("write plugin manifest: %w", err)
		}
		if err := os.WriteFile(filepath.Join(tmp, pluginManifest), append(raw, '\n'), 0o644); err != nil {
			_ = os.RemoveAll(tmp)
			return "", plugin.Report{}, "", fmt.Errorf("write plugin manifest: %w", err)
		}
		checkDir = tmp
		dest = tmp
	}
	report := plugin.Check(os.DirFS(checkDir), m.env(""))
	id := domain.PluginID(report.Manifest.ID)
	if id == "" {
		if dest != "" {
			_ = os.RemoveAll(dest)
		}
		if len(report.Problems) > 0 {
			return "", report, "", errors.New(report.Problems[0].Message)
		}
		return "", report, "", errors.New("That folder is not an Orb plugin.")
	}
	if devDir == "" {
		final := m.installDir(id)
		if err := os.RemoveAll(final); err != nil {
			if dest != "" {
				_ = os.RemoveAll(dest)
			}
			return "", report, "", fmt.Errorf("install plugin: %w", err)
		}
		from := checkDir
		if err := copyTree(from, final); err != nil {
			if dest != "" {
				_ = os.RemoveAll(dest)
			}
			return "", report, "", err
		}
		if dest != "" && dest != final {
			_ = os.RemoveAll(dest)
		}
		dest = final
		report = plugin.Check(os.DirFS(final), m.env(""))
	}
	return id, report, dest, nil
}

func (m *Manager) env(except domain.PluginID) plugin.Env {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.envLocked(except)
}

func (m *Manager) envLocked(except domain.PluginID) plugin.Env {
	env := plugin.Env{
		OrbVersion: orbVersion,
		BuiltIns:   m.builtinsLocked(),
		Language:   m.language(),
	}
	for id, st := range m.state.Plugins {
		if plugin.IsBuiltIn(id) || st.Dev && st.Path == "" && !st.Enabled {
			continue
		}
		if plugin.IsBuiltIn(id) {
			continue
		}
		env.Installed = append(env.Installed, plugin.Installed{ID: id, Version: versionOf(st)})
		if id == except || m.running[id] == nil {
			continue
		}
		env.Live = append(env.Live, m.liveOf(id))
	}
	sortLive(env.Live, m.state)
	return env
}

func (m *Manager) builtinsLocked() []plugin.BuiltIn {
	catalog := builtinCatalog(m.language())
	for i, item := range catalog {
		st := m.state.Plugins[item.ID]
		if len(item.Settings) == 0 {
			continue
		}
		values, _ := plugin.Values(item.Settings, st.Settings)
		item.Defaults = values
		catalog[i] = item
	}
	return catalog
}

func (m *Manager) liveOf(id domain.PluginID) plugin.Live {
	live := m.running[id]
	item := plugin.Live{ID: id, Name: live.manifest.Name, Version: live.manifest.Version, Manifest: live.manifest}
	item.Fragments = m.fragments(live)
	return item
}

func versionOf(st plugin.PluginState) string {
	if gen, ok := plugin.LiveGeneration(st.Generations, st.Live); ok {
		return gen.Version
	}
	if len(st.Generations) > 0 {
		return st.Generations[0].Version
	}
	return ""
}

func hasManifest(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, pluginManifest))
	return err == nil
}

func foreignLayout(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".claude-plugin", "plugin.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "gemini-extension.json")); err == nil {
		return true
	}
	found := false
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if d.Name() == "SKILL.md" {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func isGitAddress(source string) bool {
	// A leading dash would reach git as an option (--upload-pack=…), so an
	// address never starts with one.
	if strings.ContainsAny(source, "\n\r\x00") || strings.Contains(source, " ") || strings.HasPrefix(source, "-") {
		return false
	}
	if strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "git@") {
		return true
	}
	return strings.HasSuffix(strings.TrimSuffix(source, "/"), ".git")
}

func gitClone(source string) (string, error) {
	dest, err := os.MkdirTemp("", "orb-plugin-*")
	if err != nil {
		return "", fmt.Errorf("clone plugin: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// "--" ends git's options, and only https, ssh and local repositories
	// may be cloned: no ext:: or fd:: transports that run commands.
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", "--no-recurse-submodules", "--", source, dest)
	cmd.Env = append(pluginEnv(), "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh:file", "GIT_PROTOCOL_FROM_USER=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(dest)
		if ctx.Err() != nil {
			return "", errors.New("The git clone took too long.")
		}
		_ = out
		return "", errors.New("The git address could not be cloned.")
	}
	return dest, nil
}

func pluginSettingsOrEmpty(report plugin.Report) json.RawMessage {
	if report.Settings == nil {
		return nil
	}
	return report.Settings.Values
}

func sortLive(live []plugin.Live, state plugin.StateFile) {
	for i := 1; i < len(live); i++ {
		for j := i; j > 0; j-- {
			a := state.Plugins[live[j-1].ID].InstalledAt
			b := state.Plugins[live[j].ID].InstalledAt
			if !a.After(b) {
				break
			}
			live[j-1], live[j] = live[j], live[j-1]
		}
	}
}
