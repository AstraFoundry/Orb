package cascade

import "slices"

// Keep the useful part of Codex tool history and Skydive recentCommands
// (ADR 057). Only acknowledged, local facts cross into the next decision.
// Layer numbers and member ordinals are descriptive, never host keys.
type drawingEffect struct {
	PaintBefore  []paintGroup     `json:"paint_before,omitempty"`
	PaintAfter   []paintGroup     `json:"paint_after,omitempty"`
	Spatial      *movementContext `json:"measured_destination_context,omitempty"`
	Rows         int              `json:"grid_rows,omitempty"`
	Columns      int              `json:"grid_columns,omitempty"`
	Action       string           `json:"action"`
	Layer        int              `json:"layer,omitempty"`
	On           int              `json:"on_layer,omitempty"`
	BeforeCount  int              `json:"members_before,omitempty"`
	AfterCount   int              `json:"members_after,omitempty"`
	BeforeColors []string         `json:"previous_colors,omitempty"`
	Colors       []string         `json:"applied_palette,omitempty"`
	Changes      []memberChange   `json:"member_changes,omitempty"`
	Retired      *inkObject       `json:"removed_addition,omitempty"`
	Restored     bool             `json:"reverted_previous_edit,omitempty"`
	Animated     bool             `json:"translation_played,omitempty"`
}

type memberChange struct {
	WidthRatio  float64    `json:"width_relative_to_before,omitempty"`
	HeightRatio float64    `json:"height_relative_to_before,omitempty"`
	Returned    bool       `json:"returned_to_prior_state,omitempty"`
	Left        int        `json:"left,omitempty"`
	Right       int        `json:"right,omitempty"`
	Up          int        `json:"up,omitempty"`
	Down        int        `json:"down,omitempty"`
	Units       string     `json:"units,omitempty"`
	Before      *inkObject `json:"before,omitempty"`
	After       *inkObject `json:"after,omitempty"`
}

// Grid names count up from the bottom while display coordinates count
// down from the top. Supply the actual signed motion without asking the
// reporter to infer the coordinate convention from dialogue.
func describeChange(prev, now *inkObject) memberChange {
	change := memberChange{Before: prev, After: now}
	if prev == nil || now == nil {
		return change
	}
	dx, dy, units := now.X-prev.X, now.Y-prev.Y, "design"
	if prev.Cell != "" && now.Cell != "" && prev.Cell != now.Cell {
		dx, dy, units = now.Column-prev.Column, now.Row-prev.Row, "cells"
	}
	if dx != 0 || dy != 0 {
		change.Left, change.Right = max(-dx, 0), max(dx, 0)
		change.Up, change.Down = max(-dy, 0), max(dy, 0)
		change.Units = units
	}
	return change
}

func members(p *canvasPlan) []inkObject {
	if p == nil || p.objects == nil {
		return nil
	}
	return p.objects.Objects
}

// A regenerated layer can reuse ordinal numbers without preserving member
// identity. Only local patches may report a before/after correspondence.
func (r *response) confirmedEffect(entry canvasLayer) drawingEffect {
	before, after := members(r.previous), members(entry.plan)
	e := drawingEffect{Action: "add", Rows: entry.Rows, Columns: entry.Columns, Layer: entry.Number, On: entry.On, BeforeCount: len(before), AfterCount: len(after), Colors: entry.Colors}
	if r.priorInk == "" {
		if entry.On > 0 {
			e.Action = "append"
		}
		if len(after) == 1 {
			e.Changes = []memberChange{{After: &after[0]}}
		}
		return e
	}
	e.Action = "replace"
	if r.previous != nil {
		e.BeforeColors = r.previous.styleColors()
	}
	switch entry.plan.Edit {
	case "recolor":
		e.Action = "recolor"
	case "edit_object":
		e.Action = "edit"
		e.Retired, e.Animated = r.retiredObject, r.translateInk
		e.Restored = r.undoPrevious && e.Retired == nil
		if e.Animated {
			e.Action = "translate"
		}
	default:
		return e
	}
	// Both local operations retain member identities. A full palette
	// says nothing about which members actually changed color.
	var prior *objectCatalog
	if r.previous != nil {
		prior = r.previous.priorObjects
	}
	e.Changes = memberChanges(before, after, prior)
	// Ordered paint carries information a set of colors loses. Individual
	// object deltas already contain the scoped before and after evidence.
	if e.Action == "recolor" && len(e.Changes) == 0 && r.previous != nil {
		e.PaintBefore = r.previous.paintOrder()
		e.PaintAfter = entry.plan.paintOrder()
	}
	return e
}

// Use the same measurement before dispatch and after the receipt. A
// proposal stays local to the verifier and cannot publish a result.
func memberChanges(before, after []inkObject, prior *objectCatalog) []memberChange {
	var changes []memberChange
	old := make(map[int]*inkObject, len(before))
	for i := range before {
		old[before[i].ID] = &before[i]
	}
	for i := range after {
		now := &after[i]
		prev := old[now.ID]
		if prev == nil || *prev != *now {
			change := describeChange(prev, now)
			if prior != nil {
				change.Returned = slices.Contains(prior.Objects, *now)
			}
			changes = append(changes, change)
		}
		delete(old, now.ID)
	}
	for i := range before {
		if prev := old[before[i].ID]; prev != nil {
			changes = append(changes, memberChange{Before: prev})
		}
	}
	return changes
}

func retainEffects(recent []drawingEffect, e drawingEffect) []drawingEffect {
	const limit = 6
	return append(slices.Clone(recent[max(0, len(recent)-limit+1):]), e)
}

// Keep the decision input small. A complete catalog with outlines belongs
// only to the isolated member planner.
// Free-canvas measurements are relative to the top left. Use the exact
// projected bounds, including the far edge for odd extents. Heights and
// widths in a grid catalog describe a local path and are not screen bounds.
type freeBounds struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

func (o inkObject) freeBounds() *freeBounds {
	if (o.Cell != "" && !o.absoluteCell) || o.Width == 0 && o.Height == 0 {
		return nil
	}
	x, y := o.X-o.Width/2, o.Y-o.Height/2
	return &freeBounds{x, y, x + o.Width, y + o.Height}
}

type memberLocation struct {
	Bounds *freeBounds  `json:"bounds_from_top_left,omitempty"`
	ID     int          `json:"id,omitempty"`
	Cell   string       `json:"cell,omitempty"`
	Kind   string       `json:"kind,omitempty"`
	Color  string       `json:"color,omitempty"`
	Symbol string       `json:"symbol,omitempty"`
	Name   string       `json:"unicode_name,omitempty"`
	Paint  *symbolPaint `json:"paint,omitempty"`
	X      int          `json:"x,omitempty"`
	Y      int          `json:"y,omitempty"`
}

func describeMembers(c *objectCatalog) []memberLocation {
	if c == nil || len(c.Objects) > maxTiles {
		return nil
	}
	out := make([]memberLocation, 0, len(c.Objects))
	for _, o := range c.Objects {
		m := memberLocation{ID: o.ID, Cell: o.Cell, Kind: o.Kind, Color: o.Color}
		if o.Symbol != "" {
			m.Symbol, m.Name = o.Symbol, o.Name
			m.Paint = &symbolPaint{Color: o.Color}
			m.Color = ""
		}
		if o.Cell == "" || o.absoluteCell {
			m.X, m.Y = o.X, o.Y
			m.Bounds = o.freeBounds()
		}
		out = append(out, m)
	}
	return out
}

// List only currently reversible relationships. Whether a change was
// mistaken or intentional is for the model to resolve from the dialogue.
type correctionScope struct {
	Original int  `json:"original_layer"`
	Addition int  `json:"withdrawable_addition_layer,omitempty"`
	Undo     bool `json:"can_reverse_last_member_edit,omitempty"`
}

func (state *canvasState) corrections() []correctionScope {
	if state == nil || state.Uncertain {
		return nil
	}
	var out []correctionScope
	for _, l := range state.Layers {
		rec := state.objectRecovery(l.Number)
		if rec == nil {
			continue
		}
		scope := correctionScope{Original: l.Number, Undo: rec.Before != nil}
		if rec.Added != nil {
			scope.Addition = len(state.Layers)
		}
		out = append(out, scope)
	}
	return out
}
