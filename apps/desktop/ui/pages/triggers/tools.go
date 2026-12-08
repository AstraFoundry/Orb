package triggers

import (
	"encoding/json"
	"fmt"
	"strings"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Tools is what the Triggers page tells Orb (ADR 013): each trigger, when
// it runs and what it does, and turning one on, off or away.
func Tools(store *runtime.Store) runtime.PageDecl {
	list := store.State.Triggers
	var items []map[string]any
	for _, t := range list {
		item := map[string]any{"name": t.Name, "kind": t.Kind, "when": t.Spec, "does": t.Instruction, "on": t.Enabled, "byOrb": t.ByOrb}
		if t.LastOutcome != "" {
			item["last"] = t.LastOutcome
		}
		items = append(items, item)
	}
	find := func(name string) (domain.Trigger, error) {
		for _, t := range list {
			if strings.EqualFold(t.Name, name) {
				return t, nil
			}
		}
		return domain.Trigger{}, fmt.Errorf("no trigger %q", name)
	}
	name := map[string]any{"name": runtime.Str("The trigger's name.")}
	return runtime.PageDecl{
		Title:   store.Copy().Text(copy.TriggersTitle),
		Context: map[string]any{"triggers": items},
		Actions: []runtime.PageAction{
			{
				Tool: domain.PageTool{Name: "switch_trigger", Risk: domain.PageWrite, Description: "Turn a trigger on or off.",
					Parameters: runtime.Schema([]string{"name", "on"}, map[string]any{"name": name["name"],
						"on": map[string]any{"type": "boolean", "description": "true to turn it on."}})},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct {
						Name string
						On   bool
					}
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					t, err := find(a.Name)
					if err != nil {
						return "", err
					}
					return "Done.", store.Orb.EnableTrigger(t.ID, a.On)
				},
			},
			{
				Tool: domain.PageTool{Name: "delete_trigger", Risk: domain.PageDestructive, Description: "Delete a trigger.",
					Parameters: runtime.Schema([]string{"name"}, name)},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct{ Name string }
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					t, err := find(a.Name)
					if err != nil {
						return "", err
					}
					return "Deleted " + t.Name + ".", store.Orb.DeleteTrigger(t.ID)
				},
			},
		},
	}
}
