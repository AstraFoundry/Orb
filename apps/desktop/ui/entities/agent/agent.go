// Package agent presents the coding agents Orb mounts: their short marks,
// names and availability.
package agent

import (
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"

	"github.com/egoist/mygo/ui"
)

// Mark is the agent's LobeHub mark; agents LobeHub has no mark for get
// the terminal icon.
func Mark(id domain.AgentID) icons.Mark {
	if m, ok := icons.For(string(id)); ok {
		return m
	}
	return icons.Mark{SVG: icons.Terminal}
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
	return ui.Box(c).Size(size, size).Radius(size*0.28).Center().Background(t.Card).Border(1, t.Border).Children(func() {
		Mark(id).Element(c, size*0.62, t.Text).AccessHidden(true)
	})
}
