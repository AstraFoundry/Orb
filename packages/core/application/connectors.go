package application

import (
	"fmt"

	"orb.local/core/domain"
)

func (a *App) readConnectors() ([]domain.Connector, error) {
	if a.deps.Borrowing == nil {
		return nil, nil
	}
	items, err := a.deps.Borrowing.Connectors(a.ctx())
	if err != nil {
		return nil, err
	}
	return append([]domain.Connector(nil), items...), nil
}

// RemoveConnector drops one MCP server from Orb's config and its keychain secrets.
func (a *App) RemoveConnector(id domain.ConnectorID) error {
	if id == "" {
		return fmt.Errorf("that connector is gone")
	}
	if a.deps.Borrowing == nil {
		return fmt.Errorf("connectors are not available")
	}
	if err := a.deps.Borrowing.RemoveConnector(a.ctx(), id); err != nil {
		return err
	}
	a.hub.update(func(st *State) {
		next := make([]domain.Connector, 0, len(st.Connectors))
		for _, c := range st.Connectors {
			if c.ID != id {
				next = append(next, c)
			}
		}
		st.Connectors = next
	})
	return nil
}

// RefreshBorrowed reloads connectors and skills after an inheritance.
func (a *App) RefreshBorrowed() {
	connectors, connErr := a.readConnectors()
	var disk []domain.Skill
	var diskErr error
	if a.deps.Skills != nil {
		disk, diskErr = a.deps.Skills.Load()
	}
	a.hub.update(func(st *State) {
		if connErr == nil {
			st.Connectors = connectors
		}
		if diskErr == nil && a.deps.Skills != nil {
			st.Skills = mergeBorrowedSkills(st.Skills, disk)
		}
	})
	if connErr != nil {
		a.warn("connectors", "err", connErr)
	}
	if diskErr != nil {
		a.warn("skills load", "err", diskErr)
	}
	if a.deps.Store == nil || diskErr != nil {
		return
	}
	for _, sk := range disk {
		if err := a.deps.Store.SaveSkill(sk); err != nil {
			a.warn("save skill", "err", err, "skill", sk.ID)
		}
	}
}

// mergeBorrowedSkills keeps saved skill rows and takes origin, name, and path
// from disk so an inherited skill is Orb's own.
func mergeBorrowedSkills(saved, disk []domain.Skill) []domain.Skill {
	byID := map[domain.SkillID]domain.Skill{}
	for _, sk := range saved {
		byID[sk.ID] = sk
	}
	order := make([]domain.SkillID, 0, len(saved)+len(disk))
	seen := map[domain.SkillID]bool{}
	for _, sk := range saved {
		order = append(order, sk.ID)
		seen[sk.ID] = true
	}
	for _, sk := range disk {
		cur, ok := byID[sk.ID]
		if !ok {
			if sk.Status == "" {
				sk.Status = domain.SkillReady
			}
			byID[sk.ID] = sk
			order = append(order, sk.ID)
			continue
		}
		cur.Origin = sk.Origin
		if sk.Name != "" {
			cur.Name = sk.Name
		}
		if sk.Path != "" {
			cur.Path = sk.Path
		}
		if sk.Kind != "" {
			cur.Kind = sk.Kind
		}
		byID[sk.ID] = cur
		if !seen[sk.ID] {
			order = append(order, sk.ID)
			seen[sk.ID] = true
		}
	}
	out := make([]domain.Skill, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}
