package plugins

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Tools is what the Plugins page tells Orb (ADR 013): the tab or the plugin
// shown, the plugins, skills, connectors and recent changes with their
// state, and what Orb may do there, as the user would. Orb cannot change
// Self-improvement here or anywhere: only the user does, in Settings.
func Tools(store *runtime.Store, st *State, props Props) runtime.PageDecl {
	s := store.State
	var plugins []map[string]any
	for _, p := range s.Plugins {
		plugins = append(plugins, map[string]any{"id": p.ID, "name": p.Name, "status": p.Status, "source": p.Source, "version": p.Version, "about": p.Description})
	}
	var skills []map[string]any
	for _, k := range s.Skills {
		skills = append(skills, map[string]any{"name": k.Name, "kind": k.Kind, "status": k.Status, "about": k.Description})
	}
	var connectors []map[string]any
	for _, k := range s.Connectors {
		connectors = append(connectors, map[string]any{"name": k.Name, "transport": k.Transport, "enabled": k.Enabled})
	}
	var changes []map[string]any
	for i, ch := range s.Changes {
		if i == 10 {
			break
		}
		changes = append(changes, map[string]any{"id": ch.ID, "title": ch.Title, "by": ch.By, "kind": ch.Kind, "plugin": ch.Plugin, "undoable": ch.Undoable && ch.Undone == "", "undone": ch.Undone != ""})
	}
	ctx := map[string]any{"tab": tabNames[st.Tab], "plugins": plugins, "skills": skills, "connectors": connectors, "changes": changes}
	if id, ok := PluginOf(props.Path); ok {
		if p, found := store.Plugin(id); found {
			ctx = map[string]any{"plugin": p}
		}
	}
	find := func(name string) (domain.Plugin, error) {
		for _, p := range store.State.Plugins {
			if strings.EqualFold(string(p.ID), name) || strings.EqualFold(p.Name, name) {
				return p, nil
			}
		}
		return domain.Plugin{}, fmt.Errorf("no plugin %q", name)
	}
	pluginParam := runtime.Str("The plugin's name or ID.")
	return runtime.PageDecl{
		Title:   store.Copy().Text(copy.NavPlugins),
		Context: ctx,
		Actions: []runtime.PageAction{
			{
				Tool: domain.PageTool{Name: "switch_tab", Risk: domain.PageRead, Description: "Show the Plugins, Skills, Connectors or History tab.",
					Parameters: runtime.Schema([]string{"tab"}, map[string]any{"tab": runtime.Str("The tab.", tabNames...)})},
				Run: func(raw json.RawMessage) (string, error) {
					var a struct{ Tab string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					i := slices.Index(tabNames, a.Tab)
					if i < 0 {
						return "", fmt.Errorf("no tab %q", a.Tab)
					}
					st.Tab = i
					props.Navigate("/plugins")
					return "Showing " + a.Tab + ".", nil
				},
			},
			{
				Tool: domain.PageTool{Name: "open_plugin", Risk: domain.PageRead, Description: "Show a plugin's own page: what it adds, may do, its settings and versions.",
					Parameters: runtime.Schema([]string{"plugin"}, map[string]any{"plugin": pluginParam})},
				Run: func(raw json.RawMessage) (string, error) {
					var a struct{ Plugin string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					p, err := find(a.Plugin)
					if err != nil {
						return "", err
					}
					props.Navigate(runtime.PluginPath(p.ID))
					return "Showing " + p.Name + ".", nil
				},
			},
			{
				Tool: domain.PageTool{Name: "turn_plugin", Risk: domain.PageWrite,
					Description: "Turn a plugin on or off, as its switch does. A plugin waiting for the user's answer in the Feed is answered there, not here.",
					Parameters:  runtime.Schema([]string{"plugin", "on"}, map[string]any{"plugin": pluginParam, "on": map[string]any{"type": "boolean"}})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct {
						Plugin string
						On     bool
					}
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					p, err := find(a.Plugin)
					if err != nil {
						return "", err
					}
					if !switchable(p) {
						return "", fmt.Errorf("%s can't be switched from here", p.Name)
					}
					return "Done.", store.Orb.EnablePlugin(p.ID, a.On)
				},
			},
			{
				Tool: domain.PageTool{Name: "use_plugin_version", Risk: domain.PageWrite, Description: "Put an earlier version of a plugin back.",
					Parameters: runtime.Schema([]string{"plugin", "version"}, map[string]any{"plugin": pluginParam, "version": map[string]any{"type": "integer", "description": "The version number, as the plugin's page lists it."}})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct {
						Plugin  string
						Version int
					}
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					p, err := find(a.Plugin)
					if err != nil {
						return "", err
					}
					return fmt.Sprintf("Put back version %d.", a.Version), store.Orb.RollbackPlugin(p.ID, a.Version)
				},
			},
			{
				Tool: domain.PageTool{Name: "undo_change", Risk: domain.PageWrite, Description: "Undo a change in the History by its ID.",
					Parameters: runtime.Schema([]string{"id"}, map[string]any{"id": runtime.Str("The change's ID.")})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ ID string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					return "Undone.", store.Orb.UndoChange(domain.ChangeID(a.ID))
				},
			},
			{
				Tool: domain.PageTool{Name: "add_plugin", Risk: domain.PageWrite, Description: "Add a plugin from a folder or a git URL; it starts off.",
					Parameters: runtime.Schema([]string{"source"}, map[string]any{"source": runtime.Str("A folder path or a git URL.")})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ Source string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					return "Added.", store.Orb.InstallPlugin(strings.TrimSpace(a.Source))
				},
			},
			{
				Tool: domain.PageTool{Name: "remove_plugin", Risk: domain.PageDestructive, Description: "Remove a plugin the user or Orb added. Built-in parts can only be turned off.",
					Parameters: runtime.Schema([]string{"plugin"}, map[string]any{"plugin": pluginParam})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ Plugin string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					p, err := find(a.Plugin)
					if err != nil {
						return "", err
					}
					return "Removed " + p.Name + ".", store.Orb.RemovePlugin(p.ID)
				},
			},
			{
				Tool: domain.PageTool{Name: "learn_skill", Risk: domain.PageWrite,
					Description: "Have Orb learn a website or an app as a skill, as the Learn field does.",
					Parameters:  runtime.Schema([]string{"target"}, map[string]any{"target": runtime.Str("A website address or an app's path.")})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ Target string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					if strings.TrimSpace(a.Target) == "" {
						return "", fmt.Errorf("say what to learn")
					}
					return "Learning " + a.Target + ".", store.Orb.Learn(strings.TrimSpace(a.Target))
				},
			},
			{
				Tool: domain.PageTool{Name: "remove_skill", Risk: domain.PageDestructive, Description: "Remove a skill by name.",
					Parameters: runtime.Schema([]string{"name"}, map[string]any{"name": runtime.Str("The skill's name.")})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ Name string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					for _, k := range s.Skills {
						if strings.EqualFold(k.Name, a.Name) {
							return "Removed " + k.Name + ".", store.Orb.DeleteSkill(k.ID)
						}
					}
					return "", fmt.Errorf("no skill %q", a.Name)
				},
			},
			{
				Tool: domain.PageTool{Name: "remove_connector", Risk: domain.PageDestructive, Description: "Remove a connector by name, with its secrets.",
					Parameters: runtime.Schema([]string{"name"}, map[string]any{"name": runtime.Str("The connector's name.")})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ Name string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					for _, k := range s.Connectors {
						if strings.EqualFold(k.Name, a.Name) {
							return "Removed " + k.Name + ".", store.Orb.RemoveConnector(k.ID)
						}
					}
					return "", fmt.Errorf("no connector %q", a.Name)
				},
			},
		},
	}
}
