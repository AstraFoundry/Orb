// Package agent presents the coding agents Orb mounts: their short marks,
// names and availability.
package agent

import (
	"strings"

	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/theme"

	"github.com/egoist/mygo/ui"
)

var marks = map[domain.AgentID]string{
	"claude": "Cl", "codex": "Cx", "cursor": "Cu", "opencode": "Oc",
	"agy": "Ag", "kimi": "Ki", "qwen": "Qw", "gemini": "Ge",
}

// Mark is an agent's two-letter mark, drawn on its moon and its tile.
func Mark(id domain.AgentID) string {
	if m, ok := marks[id]; ok {
		return m
	}
	s := []rune(strings.ToUpper(string(id)))
	if len(s) > 2 {
		s = s[:2]
	}
	if len(s) == 2 {
		s[1] = []rune(strings.ToLower(string(s[1])))[0]
	}
	return string(s)
}

// Find returns the agent with id from the list.
func Find(agents []domain.Agent, id domain.AgentID) (domain.Agent, bool) {
	for _, a := range agents {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Agent{}, false
}

// Name is the agent's product name, or its ID while unknown.
func Name(agents []domain.Agent, id domain.AgentID) string {
	if a, ok := Find(agents, id); ok && a.Name != "" {
		return a.Name
	}
	return string(id)
}

// Availability returns the word and color for an agent's availability.
func Availability(t theme.Tokens, a domain.AgentAvailability) (copy.Key, ui.Color) {
	switch a {
	case domain.AgentReady:
		return copy.AgentReady, t.Success
	case domain.AgentProbing:
		return copy.AgentProbing, t.Faint
	case domain.AgentNeedsAuth:
		return copy.AgentNeedsAuth, t.Warning
	case domain.AgentMissing:
		return copy.AgentMissing, t.Faint
	case domain.AgentBroken:
		return copy.AgentBroken, t.Danger
	}
	return copy.AgentUnknown, t.Faint
}

// Tile is the agent's mark on a small paper tile, for rows and headers.
func Tile(c *ui.Context, t theme.Tokens, id domain.AgentID, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Radius(size*0.3).Center().Background(t.Card).Border(1, t.Border).Children(func() {
		ui.Text(c, Mark(id)).FontSize(size*0.42).FontWeight(600).TextColor(t.Text).AccessHidden(true)
	})
}
