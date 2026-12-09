package runtime

import (
	"context"
	"encoding/json"

	"orb.local/core/realtime"
	"orb.local/core/skill"
)

const (
	toolListSkills  = "list_skills"
	toolViewSkill   = "view_skill"
	toolManageSkill = "manage_skill"
)

// skillTools exposes progressive disclosure and manage on the skills directory.
// They stay optional, so the fixed voice prompt does not grow a copy of every
// skill. The session pin tells the agent to load one skill by name.
func skillTools(root string) map[string]realtime.ToolHandler {
	lib := skill.Library{Root: root}
	return map[string]realtime.ToolHandler{
		toolListSkills: {
			Tool: realtime.Tool{
				Name:        toolListSkills,
				Description: "List Orb skill names. Names only, no skill bodies.",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
			Run: func(context.Context, json.RawMessage) (any, error) {
				names, err := lib.List()
				if err != nil {
					return nil, err
				}
				if names == nil {
					names = []string{}
				}
				return map[string]any{"names": names}, nil
			},
		},
		toolViewSkill: {
			Tool: realtime.Tool{
				Name:        toolViewSkill,
				Description: "View one skill, or one file inside it. Pass file to read a single file.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string"},
						"file": map[string]any{"type": "string", "description": "Path inside the skill. Omit to read SKILL.md."},
					},
					"required": []string{"name"},
				},
			},
			Run: func(_ context.Context, raw json.RawMessage) (any, error) {
				var args struct {
					Name string `json:"name"`
					File string `json:"file"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return nil, err
				}
				var text string
				var err error
				if args.File == "" {
					text, err = lib.View(args.Name)
				} else {
					text, err = lib.ViewFile(args.Name, args.File)
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"text": text}, nil
			},
		},
		toolManageSkill: {
			Tool: realtime.Tool{
				Name:        toolManageSkill,
				Description: "Create, patch, or delete a skill or one file inside it. Patch an existing skill before creating one.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"action":   map[string]any{"type": "string", "enum": []string{"create", "patch", "delete"}},
						"name":     map[string]any{"type": "string"},
						"category": map[string]any{"type": "string"},
						"file":     map[string]any{"type": "string", "description": "Path inside the skill. Omit to change the skill itself."},
						"old":      map[string]any{"type": "string", "description": "Patch text that appears once."},
						"new":      map[string]any{"type": "string"},
					},
					"required": []string{"action", "name"},
				},
			},
			Run: func(_ context.Context, raw json.RawMessage) (any, error) {
				var args struct {
					Action   string `json:"action"`
					Name     string `json:"name"`
					Category string `json:"category"`
					File     string `json:"file"`
					Old      string `json:"old"`
					New      string `json:"new"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return nil, err
				}
				err := lib.Manage(skill.Request{
					Action:   skill.Action(args.Action),
					Name:     args.Name,
					Category: args.Category,
					File:     args.File,
					Old:      args.Old,
					New:      args.New,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"status": "ok"}, nil
			},
		},
	}
}
