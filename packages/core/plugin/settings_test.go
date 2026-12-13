package plugin

import (
	"bytes"
	"testing"
)

func TestSettingsValuesAndSet(t *testing.T) {
	schema := []byte(`{
		"type": "object",
		"properties": {
			"minutes": {"type": "integer", "title": "Minutes", "minimum": 5, "maximum": 90, "default": 25},
			"tone": {"type": "string", "title": "Tone", "enum": ["soft", "firm"], "x-labels": ["Soft", "Firm"]}
		}
	}`)
	if problems := CheckSettings(schema); len(problems) != 0 {
		t.Fatal(problemText(problems))
	}
	values, problems := Values(schema, nil)
	if len(problems) != 0 || !bytes.Contains(values, []byte(`"minutes":25`)) {
		t.Fatalf("%s %s", values, problemText(problems))
	}
	next, problems := Set(schema, values, "minutes", []byte("40"))
	if len(problems) != 0 || !bytes.Contains(next, []byte(`"minutes":40`)) {
		t.Fatalf("%s %s", next, problemText(problems))
	}
	kept, problems := Set(schema, next, "minutes", []byte("1"))
	if len(problems) == 0 || !bytes.Equal(kept, next) {
		t.Fatalf("kept %s problems %s", kept, problemText(problems))
	}
	refused, problems := Values(schema, []byte(`{"minutes":1}`))
	if len(problems) == 0 || !bytes.Contains(refused, []byte(`"minutes":25`)) {
		t.Fatalf("refused %s %s", refused, problemText(problems))
	}
}

func TestSettingsFormRejectsNested(t *testing.T) {
	schema := []byte(`{"type":"object","properties":{"when":{"type":"object","title":"When"}}}`)
	problems := CheckSettings(schema)
	if !hasProblem(problems, "flat") {
		t.Fatal(problemText(problems))
	}
}
