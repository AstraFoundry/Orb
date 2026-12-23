package cascade

import "slices"

// The editor works in named cells. Avoid mixing renderer coordinates
// (increasing downwards) with cell numbers (increasing upwards). Keep
// measured dimensions and leave free-form geometry in its native frame.
func inCellFrame(o *inkObject) *inkObject {
	if o == nil || o.Cell == "" {
		return o
	}
	out := *o
	out.Row, out.Column, out.RowFromBottom = 0, 0, 0
	if !o.absoluteCell {
		out.X, out.Y = 0, 0
	}
	return &out
}

func (c *objectCatalog) inCellFrame() *objectCatalog {
	if c == nil || c.grid == nil {
		return c
	}
	out := *c
	out.Objects = slices.Clone(c.Objects)
	for i := range out.Objects {
		out.Objects[i] = *inCellFrame(&out.Objects[i])
	}
	return &out
}

func (r *objectRecovery) inCellFrame() *objectRecovery {
	if r == nil {
		return nil
	}
	return &objectRecovery{Before: r.Before.inCellFrame(), Added: inCellFrame(r.Added)}
}

func (p editPreview) inCellFrame() editPreview {
	p.Withdraw = inCellFrame(p.Withdraw)
	p.Changes = slices.Clone(p.Changes)
	for i := range p.Changes {
		d := &p.Changes[i]
		d.Before, d.After = inCellFrame(d.Before), inCellFrame(d.After)
	}
	return p
}

func (task objectTask) commands() []drawingEffect {
	out := slices.Clone(task.recent)
	for i := range out {
		e := &out[i]
		p := editPreview{e.Changes, e.Retired}.inCellFrame()
		e.Changes, e.Retired = p.Changes, p.Withdraw
	}
	return out
}

// For a single destination distinguish adjacency from a shift in the
// same direction that leaves the object on a different row or column.
type relativePosition struct {
	Reference       int    `json:"relative_to_id"`
	ReferenceCell   string `json:"reference_cell"`
	ReferenceSymbol string `json:"reference_symbol,omitempty"`
	ReferenceColor  string `json:"reference_paint,omitempty"`
	SameRow         bool   `json:"same_row"`
	SameColumn      bool   `json:"same_column"`
	Adjacent        bool   `json:"directly_adjacent"`
	Relation        string `json:"destination_relation"`
	Distance        int    `json:"distance_cells,omitempty"`
}

type measuredDestination struct {
	Occupied  bool               `json:"occupied_before"`
	Cell      string             `json:"cell"`
	Top       bool               `json:"top_edge"`
	Bottom    bool               `json:"bottom_edge"`
	Left      bool               `json:"left_edge"`
	Right     bool               `json:"right_edge"`
	Relations []relativePosition `json:"relations,omitempty"`
}

func (task objectTask) destination(p editPreview) *measuredDestination {
	if len(p.Changes) != 1 || p.Changes[0].After == nil || p.Changes[0].Before == nil || p.Withdraw != nil || len(task.catalog.Objects) > maxTiles {
		return nil
	}
	dest := p.Changes[0].After
	if dest.Cell == "" || task.plan.delegated || !p.Changes[0].Before.movesTo(task.catalog.grid, *dest) || p.Changes[0].Before.Cell == dest.Cell {
		return nil
	}
	out := &measuredDestination{Occupied: len(task.occupants(dest.Cell)) > 0, Cell: dest.Cell, Top: dest.Row == 1, Bottom: dest.Row == task.catalog.Rows, Left: dest.Column == 1, Right: dest.Column == task.catalog.Columns}
	for _, o := range task.catalog.Objects {
		if o.ID == dest.ID || o.Cell == "" {
			continue
		}
		dx, dy := dest.Column-o.Column, dest.RowFromBottom-o.RowFromBottom
		rel := relativePosition{
			Reference: o.ID, ReferenceCell: o.Cell, ReferenceSymbol: o.Symbol,
			ReferenceColor: o.Color, SameRow: dy == 0, SameColumn: dx == 0,
		}
		switch {
		case dx == 0 && dy == 0:
			rel.Relation = "center"
		case dx == 0 && dy > 0:
			rel.Relation, rel.Distance = "above", dy
		case dx == 0:
			rel.Relation, rel.Distance = "below", -dy
		case dy == 0 && dx > 0:
			rel.Relation, rel.Distance = "right", dx
		case dy == 0:
			rel.Relation, rel.Distance = "left", -dx
		default:
			rel.Relation = "different row and column"
		}
		rel.Adjacent = rel.Distance == 1
		out.Relations = append(out.Relations, rel)
	}
	return out
}

// Even a rejected relative move has a measured destination. Resolve it
// against the immutable pre-edit member, never a model-supplied endpoint.
// A reversal can have several operands so it has no single travel record.
func (c *objectCatalog) rejectedPlacement(d objectDelta, issue string) *rejectedTravel {
	if d.UndoPrevious || d.Delete {
		return nil
	}
	for _, o := range c.Objects {
		if o.ID != d.ID || o.Cell == "" {
			continue
		}
		from := o.Cell
		if c.position(&o, d) && from != o.Cell {
			return &rejectedTravel{From: from, To: o.Cell, Issue: issue}
		}
	}
	return nil
}

// A previous mover can be a stationary landmark on the next turn. Offer
// its local frame as a fact. Never turn it into an implicit operand.
type movementFrame struct {
	ID        int               `json:"id"`
	Cell      string            `json:"cell"`
	Color     string            `json:"paint,omitempty"`
	Neighbors map[string]string `json:"adjacent_cells"`
}

func (task objectTask) recentFrame() *movementFrame {
	if len(task.recent) == 0 || task.catalog.grid == nil {
		return nil
	}
	e := task.recent[len(task.recent)-1]
	if e.Layer != task.plan.layer || !e.Animated || len(e.Changes) != 1 || e.Restored {
		return nil
	}
	d := e.Changes[0]
	o := d.After
	if d.Before == nil || o == nil || d.Before.ID != o.ID || d.Before.Cell == "" || d.Before.Cell == o.Cell || o.Cell == "" || !slices.Contains(task.catalog.Objects, *o) {
		return nil
	}
	if id, ok := task.catalog.byCell(o.Cell); !ok || id != o.ID {
		return nil
	}
	return task.catalog.memberFrame(o.ID)
}

func (c *objectCatalog) memberFrame(id int) *movementFrame {
	i := slices.IndexFunc(c.Objects, func(o inkObject) bool { return o.ID == id })
	if i < 0 || c.Objects[i].Cell == "" {
		return nil
	}
	o := c.Objects[i]
	f := &movementFrame{ID: o.ID, Cell: o.Cell, Color: o.Color, Neighbors: make(map[string]string)}
	for _, direction := range []string{"left", "right", "above", "below"} {
		x, y := o.Column, o.RowFromBottom
		switch direction {
		case "left":
			x--
		case "right":
			x++
		case "above":
			y++
		case "below":
			y--
		}
		if x >= 1 && x <= c.Columns && y >= 1 && y <= c.Rows {
			f.Neighbors[direction] = cellName(x, y)
		}
	}
	return f
}

// The reviewer selects the requested landmark relation, never a cell.
// Measure that postcondition on the original frame and the projected
// destination. A fresh proposal cannot forget the earlier constraint.
func (frame movementFrame) checkRelation(reference string, actor int, destination *measuredDestination, bound *relationMismatch) string {
	if bound != nil && bound.Reference != "" && (bound.Reference != frame.Cell || bound.Relation != reference || bound.Adjacent != frame.Neighbors[reference]) {
		return wrongEffect
	}
	// A matching endpoint may still receive a veto for another reason.
	// Preserve the landmark for the revision regardless of that verdict.
	if bound != nil && reference != "independent" {
		bound.Reference, bound.Relation, bound.Adjacent = frame.Cell, reference, frame.Neighbors[reference]
	}
	switch reference {
	case "independent":
		return ""
	case "same_cell":
		if actor == frame.ID || destination == nil || destination.Cell != frame.Cell {
			return wrongEffect
		}
		return ""
	case "above", "below", "left", "right":
		adjacent := frame.Neighbors[reference]
		if adjacent == "" {
			return wrongEffect
		}
		if actor == frame.ID || adjacent != destination.Cell {
			return wrongEffect
		}
		// This must be the same stationary member, not an equal-looking
		// sibling. Contradictory projections cannot release a change.
		for _, r := range destination.Relations {
			if r.Reference == frame.ID && r.ReferenceCell == frame.Cell && r.Distance == 1 && r.Adjacent && r.Relation == reference && (r.SameRow != r.SameColumn) {
				return ""
			}
		}
		return unverifiedChange
	default:
		return unverifiedChange
	}
}

// Edge constraints are selected by the model, never derived from dialogue.
// Preserve every explicit constraint across the single proposal revision.
func (d *measuredDestination) checkEdges(required []string, bound *relationMismatch) string {
	if d == nil {
		if len(required) != 0 || bound != nil && len(bound.Edges) > 0 {
			return unverifiedChange
		}
		return ""
	}
	measured := map[string]bool{"left": d.Left, "right": d.Right, "top": d.Top, "bottom": d.Bottom}
	for i, e := range required {
		if _, ok := measured[e]; !ok || slices.Contains(required[:i], e) {
			return unverifiedChange
		}
	}
	if bound != nil {
		for _, e := range required {
			if !slices.Contains(bound.Edges, e) {
				bound.Edges = append(bound.Edges, e)
			}
		}
		required = bound.Edges
	}
	for _, e := range required {
		if !measured[e] {
			return wrongEffect
		}
	}
	return ""
}
