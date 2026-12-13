package plugin

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"orb.local/core/domain"
)

// Slot is one prompt slot from spec §4.3. Budget is characters, headings included.
type Slot struct {
	Name    string
	Title   string
	Budget  int
	Replace bool
}

// Slots is the v1 slot table.
var Slots = []Slot{
	{Name: "voice.persona", Title: "Voice persona", Budget: 600, Replace: true},
	{Name: "voice.instructions", Title: "Voice instructions", Budget: 1600},
	{Name: "agent.main", Title: "Main agent", Budget: 3000},
	{Name: "agent.worker", Title: "Worker instructions", Budget: 2000},
	{Name: "surface.writing", Title: "Writing spec", Budget: 2000},
	{Name: "memory.consolidate", Title: "Memory consolidation", Budget: 800},
}

// LookupSlot returns the slot with that name.
func LookupSlot(name string) (Slot, bool) {
	for _, slot := range Slots {
		if slot.Name == name {
			return slot, true
		}
	}
	return Slot{}, false
}

// Fragment is one plugin's text for a slot, already loaded.
type Fragment struct {
	Plugin  domain.PluginID
	Name    string
	Slot    string
	Text    string
	Replace bool
}

// Compose adds fragments in order under a heading with the plugin's name.
// A fragment that overflows the slot, or a replace the slot does not allow,
// is a problem that names the plugin. The string is empty when the
// composition breaks a rule, so a caller does not install it.
func Compose(slot string, fragments []Fragment) (string, []domain.PluginProblem) {
	spec, ok := LookupSlot(slot)
	if !ok {
		return "", []domain.PluginProblem{problem("", 0, fmt.Sprintf("Unknown prompt slot %q.", slot), "Use a slot from spec §4.3.")}
	}
	var problems []domain.PluginProblem
	var replacers []string
	for _, fragment := range fragments {
		if fragment.Replace {
			replacers = append(replacers, fragmentLabel(fragment))
		}
	}
	if len(replacers) > 0 && !spec.Replace {
		problems = append(problems, problem("", 0, fmt.Sprintf("Only voice.persona can be replaced. %s replaces %s.", strings.Join(replacers, " and "), slot), "Leave mode off to append the fragment."))
	}
	if len(replacers) > 1 || (len(replacers) == 1 && len(fragments) > 1) {
		problems = append(problems, problem("", 0, fmt.Sprintf("Only one plugin can replace the voice persona. %s.", strings.Join(namesOf(fragments), " and ")), "Keep a single replace and no other fragment on voice.persona."))
	}
	if len(problems) > 0 {
		return "", problems
	}
	var b strings.Builder
	used := 0
	written := 0
	for _, fragment := range fragments {
		if strings.TrimSpace(fragment.Text) == "" {
			problems = append(problems, problem("", 0, fmt.Sprintf("The prompt from %s is empty.", fragmentLabel(fragment)), "Write the fragment, or remove it."))
			continue
		}
		chunk := "## " + fragmentLabel(fragment) + "\n" + strings.TrimRight(fragment.Text, "\n")
		if written > 0 {
			chunk = "\n\n" + chunk
		}
		next := used + utf8.RuneCountInString(chunk)
		if next > spec.Budget {
			problems = append(problems, problem("", 0, fmt.Sprintf("%s overflows %s (%d characters).", fragmentLabel(fragment), slot, spec.Budget), "Shorten that fragment."))
			return "", problems
		}
		used = next
		written++
		b.WriteString(chunk)
	}
	if len(problems) > 0 {
		return "", problems
	}
	return b.String(), nil
}

func fragmentLabel(fragment Fragment) string {
	if strings.TrimSpace(fragment.Name) != "" {
		return fragment.Name
	}
	if fragment.Plugin != "" {
		return string(fragment.Plugin)
	}
	return "a plugin"
}

func namesOf(fragments []Fragment) []string {
	out := make([]string, 0, len(fragments))
	for _, fragment := range fragments {
		out = append(out, fragmentLabel(fragment))
	}
	return out
}
