package jsonschema

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCheckSchemaSettingsForm(t *testing.T) {
	ok := []byte(`{
		"type": "object",
		"properties": {
			"minutes": {"type": "integer", "title": "Minutes", "minimum": 5, "maximum": 90, "default": 25},
			"label": {"type": "string", "title": "Label", "maxLength": 40, "default": "Focus"},
			"mode": {"type": "string", "title": "Mode", "enum": ["work", "rest"], "x-labels": ["Work", "Rest"]},
			"on": {"type": "boolean", "title": "On", "default": true}
		},
		"required": ["minutes"]
	}`)
	if problems := CheckSchema(ok, SettingsForm); len(problems) != 0 {
		t.Fatalf("clean form: %+v", problems)
	}
	for _, test := range []struct {
		name, schema, want string
	}{
		{"nested", `{"type":"object","properties":{"a":{"type":"object","title":"A","properties":{"b":{"type":"integer","title":"B","minimum":0,"maximum":1}}}}}`, "flat"},
		{"array", `{"type":"object","properties":{"a":{"type":"array","title":"A","items":{"type":"integer"}}}}`, "lists"},
		{"title", `{"type":"object","properties":{"a":{"type":"boolean"}}}`, "title"},
		{"long title", `{"type":"object","properties":{"a":{"type":"boolean","title":"` + strings.Repeat("x", 41) + `"}}}`, "40"},
		{"free string", `{"type":"object","properties":{"a":{"type":"string","title":"A"}}}`, "200"},
		{"bounds", `{"type":"object","properties":{"a":{"type":"integer","title":"A","minimum":1}}}`, "maximum"},
		{"unknown", `{"type":"object","properties":{"a":{"type":"boolean","title":"A"}},"pattern":"^x"}`, "pattern"},
		{"labels", `{"type":"object","properties":{"a":{"type":"string","title":"A","enum":["a","b"],"x-labels":["A"]}}}`, "label"},
		{"bad default", `{"type":"object","properties":{"a":{"type":"integer","title":"A","minimum":1,"maximum":3,"default":9}}}`, "default"},
	} {
		t.Run(test.name, func(t *testing.T) {
			problems := CheckSchema(json.RawMessage(test.schema), SettingsForm)
			if !mentions(problems, test.want) {
				t.Fatalf("problems = %+v, want %q", problems, test.want)
			}
		})
	}
}

func TestCheckSchemaProps(t *testing.T) {
	ok := []byte(`{"type":"object","properties":{
		"days":{"type":"array","items":{"type":"integer"}},
		"range":{"type":"object","properties":{"min":{"type":"integer"},"max":{"type":"number"}}}
	}}`)
	if problems := CheckSchema(ok, Props); len(problems) != 0 {
		t.Fatalf("props: %+v", problems)
	}
	nested := []byte(`{"type":"object","properties":{"range":{"type":"object","properties":{"inner":{"type":"object","properties":{"x":{"type":"integer"}}}}}}}`)
	if problems := CheckSchema(nested, Props); !mentions(problems, "one level") {
		t.Fatalf("nested object: %+v", problems)
	}
	objects := []byte(`{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object"}}}}`)
	if problems := CheckSchema(objects, Props); !mentions(problems, "scalars") {
		t.Fatalf("array of objects: %+v", problems)
	}
	open := []byte(`{"type":"object"}`)
	if problems := CheckSchema(open, Props); len(problems) != 0 {
		t.Fatalf("open object: %+v", problems)
	}
}

func TestValidateMergeDefaults(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","required":["minutes"],"properties":{
		"minutes":{"type":"integer","title":"Minutes","minimum":5,"maximum":90,"default":25},
		"label":{"type":"string","title":"Label","maxLength":8,"enum":["Focus","Rest"]}
	}}`)
	defaults := Defaults(schema)
	var got map[string]any
	if err := json.Unmarshal(defaults, &got); err != nil || got["minutes"] != float64(25) {
		t.Fatalf("defaults = %s (%v)", defaults, err)
	}
	if problems := Validate(schema, defaults); len(problems) != 0 {
		t.Fatalf("defaults invalid: %+v", problems)
	}
	if problems := Validate(schema, []byte(`{"minutes":4,"label":"Focus"}`)); !mentions(problems, "at least") {
		t.Fatalf("low: %+v", problems)
	}
	if problems := Validate(schema, []byte(`{"minutes":25,"label":"Nope"}`)); !mentions(problems, "listed") {
		t.Fatalf("enum: %+v", problems)
	}
	if problems := Validate(schema, []byte(`{"minutes":25,"extra":1}`)); !mentions(problems, "extra") {
		t.Fatalf("extra: %+v", problems)
	}
	if problems := Validate(schema, []byte(`{"label":"Focus"}`)); !mentions(problems, "required") {
		t.Fatalf("required: %+v", problems)
	}
	merged, err := Merge([]byte(`{"minutes":25,"label":"Focus"}`), []byte(`{"minutes":30,"label":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(merged, &got); err != nil {
		t.Fatal(err)
	}
	if got["minutes"] != float64(30) || got["label"] != nil {
		t.Fatalf("merged = %s", merged)
	}
	if _, err := Merge([]byte(`[1]`), []byte(`{}`)); err == nil {
		t.Fatal("array values merged")
	}
	props := json.RawMessage(`{"type":"object","properties":{"days":{"type":"array","items":{"type":"integer"}}}}`)
	if problems := Validate(props, []byte(`{"days":[3,5,2]}`)); len(problems) != 0 {
		t.Fatalf("days: %+v", problems)
	}
	if problems := Validate(props, []byte(`{"days":[3,"5"]}`)); !mentions(problems, "whole number") {
		t.Fatalf("bad day: %+v", problems)
	}
}

func mentions(problems []Problem, needle string) bool {
	for _, problem := range problems {
		if strings.Contains(problem.Message, needle) || strings.Contains(problem.Hint, needle) || strings.Contains(problem.Path, needle) {
			return true
		}
	}
	return false
}

func TestDefaultsEmpty(t *testing.T) {
	if got := Defaults([]byte(`{"type":"object","properties":{"a":{"type":"boolean","title":"A"}}}`)); !bytes.Equal(got, []byte(`{}`)) {
		t.Fatalf("defaults = %s", got)
	}
	if Defaults([]byte(`[]`)) != nil {
		t.Fatal("array schema returned defaults")
	}
}
