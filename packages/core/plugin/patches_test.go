package plugin

import (
	"encoding/json"
	"testing"

	"orb.local/core/domain"
)

func TestResolvePatches(t *testing.T) {
	builtins := BuiltIns()
	for i, item := range builtins {
		if item.ID == IDVoice {
			builtins[i].Settings = json.RawMessage(`{"type":"object","properties":{"endpoint_ms":{"type":"integer","minimum":200,"maximum":2000,"default":500}}}`)
		}
	}
	first := Live{ID: "early", Name: "Early", Manifest: Manifest{Contributes: Contributions{Patches: []PatchContribution{{
		Plugin: "orb.voice", Settings: map[string]json.RawMessage{"endpoint_ms": json.RawMessage("700")},
	}}}}}
	second := Live{ID: "late", Name: "Late", Manifest: Manifest{Contributes: Contributions{Patches: []PatchContribution{{
		Plugin: "orb.voice", Settings: map[string]json.RawMessage{"endpoint_ms": json.RawMessage("800")},
	}}}}}
	effective, applied, conflicts := Resolve(builtins, []Live{first, second})
	if !hasConflict(conflicts, "Early") {
		t.Fatalf("%+v", conflicts)
	}
	if string(effective[IDVoice]) == "" || !json.Valid(effective[IDVoice]) {
		t.Fatal(string(effective[IDVoice]))
	}
	var values map[string]int
	if json.Unmarshal(effective[IDVoice], &values) != nil || values["endpoint_ms"] != 700 {
		t.Fatal(string(effective[IDVoice]))
	}
	if len(applied[IDVoice]) != 1 || applied[IDVoice][0].By != "early" {
		t.Fatalf("%+v", applied[IDVoice])
	}
}

func TestResolveProtectedAndUnknown(t *testing.T) {
	protected := Live{ID: "bad", Name: "Bad", Manifest: Manifest{Contributes: Contributions{Patches: []PatchContribution{
		{Plugin: "orb.approval", Settings: map[string]json.RawMessage{"ceiling": json.RawMessage("true")}},
		{Plugin: "orb.missing", Settings: map[string]json.RawMessage{"x": json.RawMessage("1")}},
	}}}}
	_, _, conflicts := Resolve(BuiltIns(), []Live{protected})
	if !hasConflict(conflicts, "Approval") || !hasConflict(conflicts, "no built-in") {
		t.Fatalf("%+v", conflicts)
	}
	if !IsBuiltIn(IDEvals) || IsBuiltIn("focus-timer") {
		t.Fatal("builtin catalog")
	}
	for _, item := range BuiltIns() {
		switch item.ID {
		case IDLookout, IDInherit, IDAppearance:
			if !item.Optional || item.Protected {
				t.Fatal(item.ID)
			}
		case IDApproval, IDPlugins, IDEvals:
			if item.Optional || !item.Protected {
				t.Fatal(item.ID)
			}
		default:
			if item.Optional || item.Protected {
				t.Fatal(item.ID)
			}
		}
	}
}

func TestResolveSchemaBound(t *testing.T) {
	builtins := []BuiltIn{{
		ID: IDVoice, Name: "Voice",
		Settings: json.RawMessage(`{"type":"object","properties":{"endpoint_ms":{"type":"integer","minimum":200,"maximum":2000}}}`),
	}}
	live := Live{ID: "late", Name: "Late", Manifest: Manifest{Contributes: Contributions{Patches: []PatchContribution{{
		Plugin: "orb.voice", Settings: map[string]json.RawMessage{"endpoint_ms": json.RawMessage("50")},
	}}}}}
	_, applied, conflicts := Resolve(builtins, []Live{live})
	if len(conflicts) != 1 || len(applied[IDVoice]) != 0 {
		t.Fatalf("conflicts %+v applied %+v", conflicts, applied)
	}
}

func hasConflict(conflicts []Conflict, needle string) bool {
	for _, item := range conflicts {
		if hasProblem([]domain.PluginProblem{{Message: item.Message, Hint: item.Hint}}, needle) {
			return true
		}
	}
	return false
}
