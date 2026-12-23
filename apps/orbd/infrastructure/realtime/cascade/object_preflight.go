package cascade

import (
	"encoding/json"
	"fmt"
	"slices"

	"orb.local/core/llm"
)

// A planner and its isolated reviewer share the same measured frame.
// The member numbers in layout_order refer to the catalog slice, including
// stacks. IDs can be sparse after a deletion and must never be renumbered.
type spatialObservation struct {
	Margins []pathMargin `json:"canvas_margins,omitempty"`
	Order   *layoutOrder `json:"layout_order,omitempty"`
	Paths   []pathSize   `json:"path_measurements,omitempty"`
}

// Distance between the sampled path and each canvas edge. A necessary
// geometric bound for a rigid shift, independent of contact or permission.
// Curves may additionally be constrained by their control points.
type pathMargin struct {
	ID    int `json:"id"`
	Left  int `json:"left"`
	Right int `json:"right"`
	Up    int `json:"up"`
	Down  int `json:"down"`
}

type pathSize struct {
	ID     int    `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Units  string `json:"units"`
	Filled bool   `json:"filled"`
}

func (task objectTask) spatialObservation() spatialObservation {
	obs := spatialObservation{Order: compareLayout(describeMembers(task.catalog))}
	for _, o := range task.catalog.Objects {
		if b := o.freeBounds(); b != nil {
			obs.Margins = append(obs.Margins, pathMargin{o.ID, b.Left, 1000 - b.Right, b.Top, 1000 - b.Bottom})
		}
		if o.Cell == "" || o.Symbol != "" {
			continue
		}
		units := "cell_local"
		if o.absoluteCell {
			units = "design"
		}
		obs.Paths = append(obs.Paths, pathSize{o.ID, o.Width, o.Height, units, o.Fill})
	}
	return obs
}

// Cross-layer occupants belong only to the immutable placement frame.
// Skip the selected catalog's former version. A position may contain many
// members. Their presence alone is never a reason to withhold a change.
func (task objectTask) occupants(cell string) []gridMember {
	var stack []gridMember
	if task.frame != nil {
		col, row, valid := task.frame.address(cell)
		if top, ok := task.frame.occupied[fmt.Sprintf("%d,%d", col, row)]; valid && ok {
			stack = append(stack, top.Below...)
			top.Below = nil
			stack = append(stack, top)
		}
	}
	for _, o := range task.catalog.Objects {
		if o.Cell == cell {
			stack = append(stack, gridMember{Layer: task.plan.layer, ID: o.ID, Color: o.Color, Kind: o.Kind, Symbol: o.Symbol})
		}
	}
	slices.SortStableFunc(stack, func(a, b gridMember) int { return a.Layer - b.Layer })
	return stack
}

// SayCan-style feasibility feedback. Preserve travel and encounters, never
// declare that a route must be taken or that contact violates a rule.
func (task objectTask) travel(p editPreview) *stepCandidate {
	if len(p.Changes) != 1 || p.Withdraw != nil {
		return nil
	}
	d := p.Changes[0]
	if d.Before == nil || d.After == nil || d.Before.ID != d.After.ID || d.Before.Cell == "" || d.After.Cell == "" || d.Before.Cell == d.After.Cell {
		return nil
	}
	// Several free positions can share a measured address. Keep both
	// bounding boxes so the cell delta never erases subcell displacement.
	m := &stepCandidate{
		Before: d.Before.freeBounds(), After: d.After.freeBounds(),
		stepMotion: stepMotion{d.Before.ID, d.Before.Name, d.Before.Cell, d.After.Cell},
		Right:      d.Right - d.Left, Up: d.Up - d.Down, Between: []stepCrossing{},
		Origin:    task.catalog.memberFrame(d.Before.ID),
		Occupants: task.occupants(d.After.Cell),
	}
	// Integer lattice points on the segment, exclusive of both endpoints.
	n, b := d.Left+d.Right, d.Up+d.Down
	for b != 0 {
		n, b = b, n%b
	}
	for k := 1; k < n; k++ {
		c := cellName(d.Before.Column+k*m.Right/n, d.Before.RowFromBottom+k*m.Up/n)
		m.Between = append(m.Between, stepCrossing{c, len(task.occupants(c)) == 0})
	}
	return m
}

func (task objectTask) occupiedAddresses() []string {
	var addresses []string
	for _, o := range task.catalog.Objects {
		if o.Cell != "" {
			addresses = append(addresses, o.Cell)
		}
	}
	if task.frame != nil {
		for addr := range task.frame.namedMembers() {
			addresses = append(addresses, addr)
		}
	}
	slices.Sort(addresses)
	return slices.Compact(addresses)
}

func reportsObstruction(raw []byte) bool {
	var keys map[string]json.RawMessage
	return json.Unmarshal(raw, &keys) == nil && keys["blocked_cell"] != nil
}

// Validate only a reported condition. A specific ID identifies a source
// inside a stack. No occupant's identity is inferred at the destination.
func (task objectTask) obstruction(raw []byte) (objectPatch, string) {
	var report struct {
		ID     int    `json:"id"`
		Source string `json:"source_cell"`
		Cell   string `json:"blocked_cell"`
	}
	if task.plan.delegated || task.catalog.grid == nil || !llm.DecodeProposal(raw, &report, "id", "source_cell", "blocked_cell") || report.Cell == "" {
		return objectPatch{}, invalidReference
	}
	if report.Source != "" {
		if report.ID != 0 {
			return objectPatch{}, invalidReference
		}
		report.ID, _ = task.catalog.byCell(report.Source)
	}
	if report.ID > 0 {
		d := objectDelta{ID: report.ID, Cell: report.Cell}
		if step := task.catalog.rejectedPlacement(d, targetOccupied); step != nil && len(task.occupants(step.To)) > 0 {
			return objectPatch{rejectedStep: step}, targetOccupied
		}
	}
	return objectPatch{}, invalidReference
}

// Retain the identities of failed free placements, never their commands.
// Check siblings against the immutable catalog, never a partial result.
// A reversal may have a different identity space and is excluded.
func (c *objectCatalog) rejectedFreePositions(ds []objectDelta) []int {
	byID := make(map[int]objectDelta, len(ds))
	for _, d := range ds {
		if !d.Delete && !d.UndoPrevious {
			byID[d.ID] = d
		}
	}
	var ids []int
	for _, o := range c.Objects {
		if d, ok := byID[o.ID]; ok && o.freeBounds() != nil && c.revise(&o, d) == invalidPosition {
			ids = append(ids, o.ID)
		}
	}
	return ids
}
