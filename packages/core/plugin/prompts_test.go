package plugin

import (
	"strings"
	"testing"

	"orb.local/core/domain"
)

func TestComposeOrderAndBudget(t *testing.T) {
	got, problems := Compose("voice.instructions", []Fragment{
		{Plugin: "a", Name: "Alpha", Text: "Be brief."},
		{Plugin: "b", Name: "Beta", Text: "Use names."},
	})
	if len(problems) != 0 {
		t.Fatal(problemText(problems))
	}
	if !strings.Contains(got, "## Alpha\nBe brief.") || !strings.Contains(got, "## Beta\nUse names.") {
		t.Fatal(got)
	}
	if strings.Index(got, "Alpha") > strings.Index(got, "Beta") {
		t.Fatal(got)
	}
	long := strings.Repeat("a", 700)
	_, problems = Compose("voice.persona", []Fragment{{Name: "Talker", Text: long}})
	if !hasProblem(problems, "Talker") || !hasProblem(problems, "overflows") {
		t.Fatal(problemText(problems))
	}
	_, problems = Compose("agent.main", []Fragment{{Name: "Talker", Text: "Hi", Replace: true}})
	if !hasProblem(problems, "voice.persona") {
		t.Fatal(problemText(problems))
	}
	_, problems = Compose("voice.persona", []Fragment{
		{Name: "One", Text: "A", Replace: true},
		{Name: "Two", Text: "B", Replace: true},
	})
	if !hasProblem(problems, "Only one plugin") {
		t.Fatal(problemText(problems))
	}
	replaced, problems := Compose("voice.persona", []Fragment{{Name: "One", Plugin: domain.PluginID("one"), Text: "Calm.", Replace: true}})
	if len(problems) != 0 || !strings.Contains(replaced, "## One\nCalm.") {
		t.Fatalf("%q %s", replaced, problemText(problems))
	}
}

func TestSlotTable(t *testing.T) {
	slot, ok := LookupSlot("memory.consolidate")
	if !ok || slot.Budget != 800 || slot.Replace {
		t.Fatalf("%+v %v", slot, ok)
	}
	persona, ok := LookupSlot("voice.persona")
	if !ok || !persona.Replace || persona.Budget != 600 {
		t.Fatalf("%+v", persona)
	}
}
