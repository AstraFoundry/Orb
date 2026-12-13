package plugin

import (
	"bytes"
	"encoding/json"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/jsonschema"
)

// CheckSettings reports every way a settings schema leaves spec §5.
func CheckSettings(schema json.RawMessage) []domain.PluginProblem {
	if len(bytes.TrimSpace(schema)) == 0 {
		return nil
	}
	return schemaProblems(manifestFile, jsonschema.CheckSchema(schema, jsonschema.SettingsForm))
}

// Values merges stored onto the schema defaults. A stored object that does
// not fit the schema is refused whole and the defaults are returned.
func Values(schema, stored json.RawMessage) (json.RawMessage, []domain.PluginProblem) {
	defaults := jsonschema.Defaults(schema)
	if len(bytes.TrimSpace(defaults)) == 0 {
		defaults = json.RawMessage(`{}`)
	}
	if len(bytes.TrimSpace(stored)) == 0 {
		return defaults, nil
	}
	merged, err := jsonschema.Merge(defaults, stored)
	if err != nil {
		return defaults, []domain.PluginProblem{problem("", 0, "Settings must be a JSON object.", "Use an object of field values.")}
	}
	if problems := jsonschema.Validate(schema, merged); len(problems) > 0 {
		return defaults, schemaProblems("", problems)
	}
	return merged, nil
}

// Set changes one key. A value the schema refuses leaves values unchanged.
func Set(schema, values json.RawMessage, key string, value json.RawMessage) (json.RawMessage, []domain.PluginProblem) {
	key = strings.TrimSpace(key)
	if key == "" {
		return values, []domain.PluginProblem{problem("", 0, "Name the setting to change.", "Use one of the form's fields.")}
	}
	patch, err := json.Marshal(map[string]json.RawMessage{key: value})
	if err != nil {
		return values, []domain.PluginProblem{problem("", 0, "That value is not JSON.", "Use a JSON value the field allows.")}
	}
	next, err := jsonschema.Merge(values, patch)
	if err != nil {
		return values, []domain.PluginProblem{problem("", 0, "Settings must be a JSON object.", "Use an object of field values.")}
	}
	if problems := jsonschema.Validate(schema, next); len(problems) > 0 {
		return values, schemaProblems("", problems)
	}
	return next, nil
}

func schemaProblems(file string, problems []jsonschema.Problem) []domain.PluginProblem {
	out := make([]domain.PluginProblem, 0, len(problems))
	for _, item := range problems {
		out = append(out, problem(file, 0, item.Message, item.Hint))
	}
	return out
}
