package settings

import (
	"encoding/json"
	"fmt"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Tools is what the Settings page tells Orb (ADR 013): the choices a user
// makes here by hand, and making them by voice. Keys and accounts stay out.
func Tools(store *runtime.Store) runtime.PageDecl {
	s := store.State.Settings
	set := func(name, about string, values []string, apply func(*application.Settings, string)) runtime.PageAction {
		return runtime.PageAction{
			Tool: domain.PageTool{Name: name, Risk: domain.PageWrite, Description: about,
				Parameters: runtime.Schema([]string{"value"}, map[string]any{"value": runtime.Str("The new value.", values...)})},
			Work: func(raw json.RawMessage) (string, error) {
				var a struct{ Value string }
				if err := runtime.Args(raw, &a); err != nil {
					return "", err
				}
				ok := false
				for _, v := range values {
					ok = ok || v == a.Value
				}
				if !ok {
					return "", fmt.Errorf("no value %q", a.Value)
				}
				return "Set to " + a.Value + ".", store.Orb.UpdateSettings(func(x *application.Settings) { apply(x, a.Value) })
			},
		}
	}
	visual := s.Visual
	if visual == "" {
		visual = "off"
	}
	prompts := application.NormalizeSuggestions(s.Suggestions)
	if len(prompts) == 0 {
		prompts = defaultSuggestions(store.Copy())
	}
	return runtime.PageDecl{
		Title: store.Copy().Text(copy.SettingsTitle),
		Context: map[string]any{"language": s.Language, "proactivity": s.Proactivity, "visual": visual,
			"model": s.BrainModel, "voice": s.Voice, "appearance": s.Orb.Resolved(), "suggestions": prompts},
		Actions: []runtime.PageAction{
			set("set_language", "Change the language Orb shows and speaks.", []string{"en", "zh-Hans"},
				func(x *application.Settings, v string) { x.Language = application.Language(v) }),
			set("set_proactivity", "Change how freely Orb speaks up unprompted.", []string{"quiet", "balanced", "eager"},
				func(x *application.Settings, v string) { x.Proactivity = application.Proactivity(v) }),
			set("set_visual", "Change whether Orb may look at the screen: never, when asked, or all the time.", []string{"off", "on-demand", "live"},
				func(x *application.Settings, v string) { x.Visual = v }),
			{
				Tool: domain.PageTool{
					Name: "set_suggestions", Risk: domain.PageWrite,
					Description: "Set the starter prompts shown on Home while the conversation is empty; an empty list restores the defaults.",
					Parameters: runtime.Schema([]string{"suggestions"}, map[string]any{
						"suggestions": map[string]any{
							"type": "array", "maxItems": application.MaxSuggestions,
							"items":       map[string]any{"type": "string"},
							"description": "Up to 6 starter prompts, or [] to restore the defaults.",
						},
					}),
				},
				Work: func(raw json.RawMessage) (string, error) {
					var a struct {
						Suggestions []string `json:"suggestions"`
					}
					if err := runtime.Args(raw, &a); err != nil {
						return "", err
					}
					clean := application.NormalizeSuggestions(a.Suggestions)
					if clean == nil {
						clean = []string{}
					}
					err := store.Orb.UpdateSettings(func(x *application.Settings) { x.Suggestions = clean })
					if len(clean) == 0 {
						return "Restored default starter prompts.", err
					}
					return fmt.Sprintf("Updated %d starter prompts.", len(clean)), err
				},
			},
		},
	}
}
