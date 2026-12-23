package cascade

import "slices"

// Like Skydive's separation between recent commands, identified drawings
// and playback, this metadata is local to a single verified transition.
// No model can supply layer keys or request arbitrary layer deletion.
type objectChange struct {
	translateInk  bool
	retireInk     string
	retiredObject *inkObject
	undoPrevious  bool
}

// Only the last confirmed version can be reversed. Copy recovery also
// requires a leaf layer so removing it cannot invalidate a dependent
// placement or renumber any retained layers.
type objectRecovery struct {
	Before *objectCatalog `json:"before_previous_edit,omitempty"`
	Added  *inkObject     `json:"latest_addition,omitempty"`
	retire string
}

func (s *canvasState) objectRecovery(layer int) *objectRecovery {
	if s == nil || s.Uncertain || s.mark == "" || layer < 1 || layer > len(s.Layers) {
		return nil
	}
	source := s.Layers[layer-1]
	if source.plan == nil || source.plan.objects == nil || source.key == "" {
		return nil
	}
	if source.key == s.mark {
		if prior := source.plan.priorObjects; prior != nil {
			return &objectRecovery{Before: prior}
		}
		return nil
	}
	top := s.Layers[len(s.Layers)-1]
	if top.key != s.mark || top.plan == nil || top.plan.objects == nil || len(top.plan.objects.Objects) != 1 ||
		source.On != top.On || source.plan.baseLayer != top.plan.baseLayer || source.plan.square != top.plan.square ||
		source.plan.detached || top.plan.detached {
		return nil
	}
	if source.plan.baseLayer != 0 && (source.On == 0 || source.plan.placement == nil || !source.plan.placement.sameFrame(top.plan.placement)) {
		return nil
	}
	return &objectRecovery{Added: &top.plan.objects.Objects[0], retire: top.key}
}

func (s *canvasState) excludeAddition(sketch *inkStream, r *response) {
	if sketch.grid == nil {
		return
	}
	// Recompute from the exact retained frame rather than clearing the
	// destination, which could mask an independent occupant.
	frame := *sketch.grid
	kept := *s
	kept.Layers = kept.Layers[:len(kept.Layers)-1]
	frame.occupied = kept.gridMembers(r.previous.baseLayer, r.base, r.previous)
	sketch.grid = &frame
}

// Validate the entire transition by stable identity, including any
// restored member. Only moves can opt in to host interpolation.
func (c *objectCatalog) translationsTo(next *objectCatalog) bool {
	if c == nil || next == nil || len(c.Objects) != len(next.Objects) {
		return false
	}
	changed := false
	for i, old := range c.Objects {
		target := next.Objects[i]
		if old == target {
			continue
		}
		// A free primitive becomes an absolute path when first moved.
		// Compare either direction so undo can recover its typed source.
		if !old.movesTo(c.grid, target) && !target.movesTo(c.grid, old) {
			return false
		}
		changed = true
	}
	return changed
}

func (o inkObject) movesTo(g *tileGrid, target inkObject) bool {
	if o.Cell != "" && !o.absoluteCell {
		return o.place(g, target.Column, target.Row) && o == target
	}
	return o.moveFree(g, target.X, target.Y) && o == target
}

// A cascading correction can affect both the restored object and the
// newly chosen one. The host still receives one immutable revision.
func (c *objectCatalog) correctDelta(d objectDelta, recovery *objectRecovery) (*objectCatalog, string, objectChange, string) {
	base := c
	change := objectChange{undoPrevious: d.UndoPrevious}
	if d.UndoPrevious {
		if recovery == nil {
			return nil, "", objectChange{}, invalidReversal
		}
		if recovery.Before != nil {
			base = recovery.Before
		} else {
			if recovery.retire == "" || recovery.Added == nil {
				return nil, "", objectChange{}, invalidReversal
			}
			change.retireInk, change.retiredObject = recovery.retire, recovery.Added
		}
		d.UndoPrevious = false
	}
	var next *objectCatalog
	var raw string
	if change.undoPrevious && d == (objectDelta{}) {
		next = base
		var ok bool
		raw, ok = next.geometry()
		if !ok {
			return nil, "", objectChange{}, invalidGeometry
		}
	} else {
		var issue string
		next, raw, issue = base.applyDelta(d)
		if issue != "" {
			if change.undoPrevious && issue == noChange {
				return nil, "", objectChange{}, invalidReversal
			}
			return nil, "", objectChange{}, issue
		}
	}
	if change.retireInk == "" && slices.Equal(c.Objects, next.Objects) {
		return nil, "", objectChange{}, noChange
	}
	change.translateInk = c.translationsTo(next)
	// Removing a duplicated addition can only restore the original as-is
	// or translate it. Never allow a second deletion or a coincident redraw.
	if change.retireInk != "" && next != base && !change.translateInk {
		return nil, "", objectChange{}, invalidReversal
	}
	return next, raw, change, ""
}

// A palette pass can change several members at once. Give the planner the
// actual reversible subset rather than an all-or-nothing undo switch.
// The catalog is ordered by identity and only paint may differ.
func (task objectTask) reversiblePaint() []int {
	if task.recovery == nil || task.recovery.Before == nil || task.catalog == nil {
		return nil
	}
	previous, current := task.recovery.Before.Objects, task.catalog.Objects
	if len(previous) != len(current) {
		return nil
	}
	var changed []int
	for i, old := range previous {
		if old == current[i] {
			continue
		}
		old.Color = current[i].Color
		if old != current[i] {
			return nil
		}
		changed = append(changed, old.ID)
	}
	if len(changed) < 2 {
		return nil
	}
	return changed
}

func (task objectTask) restorePaint(ids, allowed []int) (objectPatch, string) {

	if len(ids) == 0 || len(ids) > len(allowed) {
		return objectPatch{}, invalidReversal
	}
	next := *task.catalog
	next.Objects = slices.Clone(next.Objects)
	for n, id := range ids {
		if !slices.Contains(allowed, id) || slices.Contains(ids[:n], id) {
			return objectPatch{}, invalidReversal
		}
		i := slices.IndexFunc(next.Objects, func(o inkObject) bool { return o.ID == id })
		if i < 0 {
			return objectPatch{}, invalidReversal
		}
		next.Objects[i].Color = task.recovery.Before.Objects[i].Color
	}
	args, ok := next.geometry()
	if !ok {
		return objectPatch{}, invalidGeometry
	}
	patch := objectPatch{next: &next, args: args}
	if len(ids) == 1 {
		patch.focus = ids[0]
	}
	return patch, ""
}
