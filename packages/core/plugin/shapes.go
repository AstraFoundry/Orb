package plugin

import (
	"encoding/json"
	"fmt"
	"sort"

	"orb.local/core/domain"
)

// keyShape is the set of keys an object in the manifest may use.
// Decoding uses json.Decoder DisallowUnknownFields; this walk reports
// every unknown key, not only the first.
type keyShape struct {
	keys    []string
	objects map[string]*keyShape
	arrays  map[string]*keyShape
	opaque  map[string]bool
}

func (s *keyShape) allows(key string) bool {
	if s == nil {
		return false
	}
	for _, item := range s.keys {
		if item == key {
			return true
		}
	}
	return false
}

func shape(keys ...string) *keyShape {
	return &keyShape{keys: keys, opaque: map[string]bool{}}
}

func walkUnknown(file string, data []byte, obj map[string]json.RawMessage, item *keyShape) []domain.PluginProblem {
	if item == nil || obj == nil {
		return nil
	}
	keys := make([]string, 0, len(obj))
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var problems []domain.PluginProblem
	for _, key := range keys {
		if !item.allows(key) {
			problems = append(problems, problem(file, lineOf(data, key), fmt.Sprintf("Remove %q. The manifest does not use it.", key), "Unknown keys are refused so a typo is caught."))
			continue
		}
		if item.opaque[key] {
			continue
		}
		raw := obj[key]
		if child, ok := item.objects[key]; ok {
			var nested map[string]json.RawMessage
			if json.Unmarshal(raw, &nested) == nil && isJSONObject(raw) {
				problems = append(problems, walkUnknown(file, data, nested, child)...)
			}
		}
		if child, ok := item.arrays[key]; ok {
			var elems []json.RawMessage
			if json.Unmarshal(raw, &elems) == nil {
				for _, elem := range elems {
					var nested map[string]json.RawMessage
					if json.Unmarshal(elem, &nested) == nil && isJSONObject(elem) {
						problems = append(problems, walkUnknown(file, data, nested, child)...)
					}
				}
			}
		}
	}
	return problems
}

var (
	actionShape = &keyShape{
		keys:   []string{"kind", "tool", "args", "text", "path", "key", "value", "confirm"},
		opaque: map[string]bool{"args": true, "value": true},
	}
	skillShape     = shape("path")
	connectorShape = &keyShape{keys: []string{"id", "command", "args", "env", "url", "secret"}, opaque: map[string]bool{"env": true}}
	promptShape    = shape("slot", "file", "mode")
	patchShape     = &keyShape{keys: []string{"plugin", "settings"}, opaque: map[string]bool{"settings": true}}
	hookShape      = shape("event", "match", "command", "timeout_ms")
	triggerShape   = shape("id", "kind", "spec", "prompt")
	agentShape     = shape("id", "name", "instructions", "tools", "model")
	contextShape   = shape("id", "tool", "every", "max_chars")
	intentShape    = &keyShape{keys: []string{"phrases", "action"}, objects: map[string]*keyShape{"action": actionShape}}
	cardShape      = shape("id", "slot", "view", "order")
	pageShape      = shape("id", "title", "icon", "view", "entry", "sidebar")
	blockShape     = &keyShape{keys: []string{"name", "title", "entry", "props"}, opaque: map[string]bool{"props": true}}
	toolShape      = &keyShape{
		keys:    []string{"name", "description", "risk", "parameters", "pages", "action"},
		objects: map[string]*keyShape{"action": actionShape},
		opaque:  map[string]bool{"parameters": true},
	}
	themeShape = &keyShape{keys: []string{"id", "name", "accent", "orb"}, opaque: map[string]bool{"orb": true}}
	evalShape  = shape("file")
)

var contributesShape = &keyShape{
	keys: []string{"skills", "connectors", "prompts", "patches", "hooks", "triggers", "agents", "context", "intents", "cards", "pages", "blocks", "tools", "themes", "evals"},
	arrays: map[string]*keyShape{
		"skills": skillShape, "connectors": connectorShape, "prompts": promptShape, "patches": patchShape,
		"hooks": hookShape, "triggers": triggerShape, "agents": agentShape, "context": contextShape,
		"intents": intentShape, "cards": cardShape, "pages": pageShape, "blocks": blockShape,
		"tools": toolShape, "themes": themeShape, "evals": evalShape,
	},
}

var manifestShape = &keyShape{
	keys: []string{"spec", "id", "name", "version", "description", "icon", "author", "engines", "requires", "permissions", "settings", "contributes"},
	objects: map[string]*keyShape{
		"engines":     shape("orb"),
		"contributes": contributesShape,
	},
	opaque: map[string]bool{"settings": true},
}
