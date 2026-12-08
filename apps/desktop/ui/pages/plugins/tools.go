package plugins

import (
	"encoding/json"
	"fmt"
	"strings"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Tools is what the Plugins page tells Orb (ADR 013): the tab shown, the
// skills and connectors with their state, and what Orb may do there.
func Tools(store *runtime.Store, st *State) runtime.PageDecl {
	s := store.State
	tab := "skills"
	if st.Tab == TabConnectors {
		tab = "connectors"
	}
	var skills []map[string]any
	for _, k := range s.Skills {
		skills = append(skills, map[string]any{"name": k.Name, "kind": k.Kind, "status": k.Status, "about": k.Description})
	}
	var connectors []map[string]any
	for _, k := range s.Connectors {
		connectors = append(connectors, map[string]any{"name": k.Name, "transport": k.Transport, "enabled": k.Enabled})
	}
	return runtime.PageDecl{
		Title:   store.Copy().Text(copy.NavPlugins),
		Context: map[string]any{"tab": tab, "skills": skills, "connectors": connectors},
		Actions: []runtime.PageAction{
			{
				Tool: domain.PageTool{Name: "switch_tab", Risk: domain.PageRead, Description: "Show the Skills or the Connectors tab.",
					Parameters: runtime.Schema([]string{"tab"}, map[string]any{"tab": runtime.Str("The tab.", "skills", "connectors")})},
				Run: func(raw json.RawMessage) (string, error) {
					var a struct{ Tab string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					switch a.Tab {
					case "skills":
						st.Tab = TabSkills
					case "connectors":
						st.Tab = TabConnectors
					default:
						return "", fmt.Errorf("no tab %q", a.Tab)
					}
					return "Showing " + a.Tab + ".", nil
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
