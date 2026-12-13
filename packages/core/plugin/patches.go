package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"orb.local/core/domain"
	"orb.local/core/jsonschema"
)

// Built-in plugin ids (spec §7).
const (
	IDVoice      domain.PluginID = "orb.voice"
	IDAgent      domain.PluginID = "orb.agent"
	IDMemory     domain.PluginID = "orb.memory"
	IDSurface    domain.PluginID = "orb.surface"
	IDLookout    domain.PluginID = "orb.lookout"
	IDInherit    domain.PluginID = "orb.inherit"
	IDAppearance domain.PluginID = "orb.appearance"
	IDApproval   domain.PluginID = "orb.approval"
	IDPlugins    domain.PluginID = "orb.plugins"
	IDEvals      domain.PluginID = "orb.evals"
)

// BuiltIn is one of Orb's own plugins. Settings is the schema orbd supplies;
// this package does not invent the knobs.
type BuiltIn struct {
	ID          domain.PluginID
	Name        string
	Description string
	Optional    bool
	Protected   bool
	Settings    json.RawMessage
	Defaults    json.RawMessage
}

// BuiltIns is the v1 catalog with Optional and Protected set. Schemas are empty
// until orbd fills them in.
func BuiltIns() []BuiltIn {
	return []BuiltIn{
		{ID: IDVoice, Name: "Voice", Description: "End-of-turn wait, continuation, onset, backchannel, and stage length."},
		{ID: IDAgent, Name: "Agent", Description: "Parallel branches and the dispatch gate."},
		{ID: IDMemory, Name: "Memory", Description: "Memory injection and idle consolidation."},
		{ID: IDSurface, Name: "Surface", Description: "Routing budget and voice-note enrichment."},
		{ID: IDLookout, Name: "Lookout", Description: "The read-only patrol.", Optional: true},
		{ID: IDInherit, Name: "Inherit", Description: "Offers other agents' setups.", Optional: true},
		{ID: IDAppearance, Name: "Appearance", Description: "Whether Orb may change its own look.", Optional: true},
		{ID: IDApproval, Name: "Approval", Description: "The permission ceiling and approval policy.", Protected: true},
		{ID: IDPlugins, Name: "Plugins", Description: "The plugin host.", Protected: true},
		{ID: IDEvals, Name: "Evals", Description: "The evaluator and the frozen suite.", Protected: true},
	}
}

// IsBuiltIn reports whether id is one of the v1 built-in plugins.
func IsBuiltIn(id domain.PluginID) bool {
	for _, item := range BuiltIns() {
		if item.ID == id {
			return true
		}
	}
	return false
}

// Live is a plugin that is on, in install order.
type Live struct {
	ID       domain.PluginID
	Name     string
	Version  string
	Manifest Manifest
	// Fragments are this plugin's prompt texts, loaded by the host.
	// Check uses them for slot budgets and does not open another plugin's folder.
	Fragments []Fragment
}

// Conflict is a patch that does not apply: the target is protected, the
// value leaves the target's schema, or a later plugin writes a key an
// earlier one already set.
type Conflict struct {
	Target  domain.PluginID
	Key     string
	Earlier domain.PluginID
	Later   domain.PluginID
	Message string
	Hint    string
}

// Resolve applies plugins' patches, in order, onto builtin settings.
// The first map is the effective settings of each builtin. The second is
// the patches that applied, keyed by the target. conflicts are the patches
// that were refused; the later plugin is the one that fails.
func Resolve(builtins []BuiltIn, plugins []Live) (map[domain.PluginID]json.RawMessage, map[domain.PluginID][]domain.PluginPatch, []Conflict) {
	byID := map[domain.PluginID]BuiltIn{}
	effective := map[domain.PluginID]map[string]json.RawMessage{}
	for _, item := range builtins {
		byID[item.ID] = item
		base := item.Defaults
		if len(bytes.TrimSpace(base)) == 0 && len(bytes.TrimSpace(item.Settings)) > 0 {
			base = jsonschema.Defaults(item.Settings)
		}
		values := map[string]json.RawMessage{}
		if len(bytes.TrimSpace(base)) > 0 {
			_ = json.Unmarshal(base, &values)
		}
		if values == nil {
			values = map[string]json.RawMessage{}
		}
		effective[item.ID] = values
	}
	patched := map[domain.PluginID][]domain.PluginPatch{}
	owner := map[domain.PluginID]map[string]domain.PluginID{}
	names := map[domain.PluginID]string{}
	var conflicts []Conflict
	for _, live := range plugins {
		names[live.ID] = liveName(live)
		for _, patch := range live.Manifest.Contributes.Patches {
			target := domain.PluginID(patch.Plugin)
			item, ok := byID[target]
			if !ok {
				conflicts = append(conflicts, Conflict{
					Target: target, Later: live.ID,
					Message: fmt.Sprintf("There is no built-in plugin %s to patch.", target),
					Hint:    "Patch one of Orb's built-in plugins, or remove this patch.",
				})
				continue
			}
			if item.Protected {
				conflicts = append(conflicts, Conflict{
					Target: target, Later: live.ID,
					Message: fmt.Sprintf("%s takes no patches.", item.Name),
					Hint:    "Remove the patch. This part of Orb stays as it shipped.",
				})
				continue
			}
			if owner[target] == nil {
				owner[target] = map[string]domain.PluginID{}
			}
			keys := make([]string, 0, len(patch.Settings))
			for key := range patch.Settings {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				value := patch.Settings[key]
				if prev, exists := owner[target][key]; exists {
					conflicts = append(conflicts, Conflict{
						Target: target, Key: key, Earlier: prev, Later: live.ID,
						Message: fmt.Sprintf("%s already sets %s.", display(names, prev), key),
						Hint:    "Leave this key to the other plugin, or turn that plugin off.",
					})
					continue
				}
				if msg, hint := settingValue(item, key, value); msg != "" {
					conflicts = append(conflicts, Conflict{
						Target: target, Key: key, Later: live.ID,
						Message: msg, Hint: hint,
					})
					continue
				}
				owner[target][key] = live.ID
				effective[target][key] = value
				patched[target] = append(patched[target], domain.PluginPatch{Key: key, Value: value, By: live.ID})
			}
		}
	}
	out := map[domain.PluginID]json.RawMessage{}
	for id, values := range effective {
		encoded, err := json.Marshal(values)
		if err != nil {
			encoded = []byte(`{}`)
		}
		out[id] = encoded
	}
	return out, patched, conflicts
}

func settingValue(item BuiltIn, key string, value json.RawMessage) (string, string) {
	if string(bytes.TrimSpace(value)) == "null" || len(bytes.TrimSpace(value)) == 0 {
		return fmt.Sprintf("Give a value for %s.", key), "Null does not change a setting."
	}
	if len(bytes.TrimSpace(item.Settings)) == 0 {
		return "", ""
	}
	prop, ok := propertySchema(item.Settings, key)
	if !ok {
		return fmt.Sprintf("%s has no setting %s.", item.Name, key), "Use a key from its settings form."
	}
	problems := jsonschema.Validate(prop, value)
	if len(problems) == 0 {
		return "", ""
	}
	return problems[0].Message, problems[0].Hint
}

func propertySchema(schema json.RawMessage, key string) (json.RawMessage, bool) {
	var obj struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(schema, &obj) != nil || obj.Properties == nil {
		return nil, false
	}
	raw, ok := obj.Properties[key]
	return raw, ok
}

func liveName(live Live) string {
	if stringsTrim(live.Name) != "" {
		return live.Name
	}
	if stringsTrim(live.Manifest.Name) != "" {
		return live.Manifest.Name
	}
	return string(live.ID)
}

func display(names map[domain.PluginID]string, id domain.PluginID) string {
	if name := names[id]; name != "" {
		return name
	}
	return string(id)
}

func stringsTrim(s string) string {
	return string(bytes.TrimSpace([]byte(s)))
}
