package cascade

import (
	"slices"
	"strings"
)

// Keep diagnostic identifiers available to planning and telemetry, but
// present the known constraint itself at the answer and review boundary.
// A later failed repair can have a different cause from the measured veto.
func (e *taskEvidence) speechProjection() *taskEvidence {
	if e == nil {
		return nil
	}
	out := *e
	out.LatestMotion = e.lastMotion()
	out.Attempts = slices.Clone(e.Attempts)
	for i := range out.Attempts {
		a := &out.Attempts[i]
		if a.Detail != "" {
			a.Cause = ""
		} else {
			a.Cause = strings.ReplaceAll(a.Cause, "_", " ")
		}
		if a.Rejected != nil {
			travel := *a.Rejected
			travel.Issue = editIssueDetail(travel.Issue)
			a.Rejected = &travel
		}
	}
	return &out
}

// A past veto is often much richer than a success receipt. Bind the
// confirmed delta to its own turn before exposing a passive history.
// This never reuses the latest canvas after an intervening exchange.
type completedMotion struct {
	Offset *cellOffset `json:"actual_displacement,omitempty"`
	From   string      `json:"confirmed_origin"`
	To     string      `json:"confirmed_destination"`
	Vacant bool        `json:"destination_was_vacant_in_this_layer,omitempty"`
}

func (e *taskEvidence) lastMotion() *completedMotion {
	if e == nil || e.Gap != 0 || len(e.Exchange) != 0 || len(e.Attempts) == 0 {
		return nil
	}
	a := e.Attempts[len(e.Attempts)-1]
	if a.Historical || a.Status != "confirmed" || a.Stage != "receipt" || a.Effect != "translate" {
		return nil
	}
	return a.motion
}

const latestMotionGuide = ` For a question about the latest confirmed movement, use actual_displacement and the recorded endpoints. If explaining its feasibility use conditions before the motion. Respect requested response scope.`

// A rejection establishes a constraint, never the mental state of an
// actor. Keep the same standard when drafting and reviewing an answer.
const speechEvidenceGuide = ` Use only evidence relevant to this question. For spatial claims use measured bounds, order and displacement. Cell letters increase right and numbers increase upward. Paint is independent of symbol identity. Distinguish the recorded reason for an attempted operation from what the layout and activity rules imply for the user's requested action. No speculative strategy or predictions.`

// A completed command may remain the newest member change even though a
// more recent proposal failed. Preserve both for explicit history queries.
func (e *taskEvidence) latestRejection() *taskAttempt {
	if e == nil || e.Gap != 0 || len(e.Attempts) == 0 {
		return nil
	}
	last := &e.Attempts[len(e.Attempts)-1]
	if !last.Historical && last.Stage == "planning" && last.Status == "failed" {
		return last
	}
	return nil
}

// A model veto is evidence about a review, not a measurement. A later
// failed repair can invalidate the proposed explanation as well as the
// action. Carry that distinction through both drafts and both reviews.
const reviewAttribution = ` A review judgment concerns one proposal. It does not prove an external rule or a user error. The initial constraint concerns the first proposal, the last constraint the final attempt. Only not_executed identifies proposed endpoints. Use confirmed layout and task rules independently to explain a requested action, even if a rejected proposal targeted something else. A shared position alone cannot establish legality.`

func (e *taskEvidence) speechGuide() string {
	if e.lastMotion() != nil {
		return speechEvidenceGuide + latestMotionGuide
	}
	if e.hasArchivedMovement() {
		return speechEvidenceGuide + reviewAttribution + " A historical record may explain a past movement even without the live drawing. When explaining that rejection give the recorded origin and destination together as a proposal and state what prevented execution. If the user asks for specifics, an answer missing either recorded endpoint is incomplete. Treat successful archived positions as historical only."
	}
	if e.latestRejection() != nil {
		return speechEvidenceGuide + reviewAttribution + latestPlanningFailure
	}
	return speechEvidenceGuide
}

const latestPlanningFailure = ` The last attempt stopped before dispatch. It changed nothing. An earlier success alone cannot answer a question about that failure. This has no bearing on an unrelated question.`

// Project the measured offset for an occupied proposal, using the same
// canonical cell names as placement. No actual movement is implied.
type cellOffset struct {
	Above int `json:"above,omitempty"`
	Below int `json:"below,omitempty"`
	Left  int `json:"left,omitempty"`
	Right int `json:"right,omitempty"`
}

func relativeCells(from, to string) *cellOffset {
	x, y := cellCoordinates(from)
	u, v := cellCoordinates(to)
	if x == 0 || y == 0 || u == 0 || v == 0 || from == to {
		return nil
	}
	return &cellOffset{max(0, v-y), max(0, y-v), max(0, x-u), max(0, u-x)}
}

type occupiedOffset struct {
	Origin string `json:"source_cell"`
	Target string `json:"occupied_cell"`
	cellOffset
}

func (e *taskEvidence) occupiedOffset() *occupiedOffset {
	last := e.latestRejection()
	if last == nil || last.Rejected == nil || last.Rejected.Issue != targetOccupied {
		return nil
	}
	p := last.Rejected
	d := relativeCells(p.From, p.To)
	if d == nil {
		return nil
	}
	return &occupiedOffset{p.From, p.To, *d}
}

func (e *taskEvidence) hasArchivedMovement() bool {
	return e != nil && len(e.Attempts) > 0 && e.Attempts[len(e.Attempts)-1].Historical
}

// The same measurement reaches the answer, its retry and its reviewer.
// No activity-specific rules or inferred strategy are stored. Recompute
// from the current version so older moves cannot borrow today's neighbors.
type movementContext struct {
	Closer    bool     `json:"moved_closer_to_grid_center"`
	Neighbors []string `json:"occupied_edge_neighbors_on_layer"`
}

func (state *canvasState) measuredContext(e drawingEffect) *movementContext {
	if state.Uncertain || state.Committed == nil || e.Layer < 1 || e.Layer > len(state.Layers) || state.Layers[e.Layer-1].plan != state.Committed || !(effectReport{Effect: e}).singleMotion() {
		return nil
	}
	c := state.Committed.objects
	if c == nil || c.grid == nil {
		return nil
	}
	d := e.Changes[0]
	if !slices.Contains(c.Objects, *d.After) {
		return nil
	}
	x, y := cellCoordinates(d.Before.Cell)
	u, v := cellCoordinates(d.After.Cell)
	if x == 0 || u == 0 || max(x, u) > c.Columns || max(y, v) > c.Rows {
		return nil
	}
	// Twice the offset avoids rounding the center of an even grid.
	distance := func(x, y int) int {
		dx, dy := 2*x-c.Columns-1, 2*y-c.Rows-1
		return dx*dx + dy*dy
	}
	m := &movementContext{Closer: distance(u, v) < distance(x, y), Neighbors: []string{}}
	for _, o := range c.Objects {
		a, b := cellCoordinates(o.Cell)
		if a != 0 && (a-u)*(a-u)+(b-v)*(b-v) == 1 {
			m.Neighbors = append(m.Neighbors, o.Cell)
		}
	}
	return m
}

// Bind evidence to the rejected operation's own layer and version. Neither
// a model veto nor the latest drawing can tell us what was present then.
// This view has no executable IDs and never enters the durable checkpoint.
type proposalLayout struct {
	Origin []memberLocation `json:"at_source"`
	Target []memberLocation `json:"at_destination"`
}

func measureProposal(c *objectCatalog, p *rejectedTravel) *proposalLayout {
	if c == nil || c.grid == nil || p == nil || p.From == p.To {
		return nil
	}
	for _, loc := range []string{p.From, p.To} {
		x, y := cellCoordinates(loc)
		if x < 1 || x > c.Columns || y < 1 || y > c.Rows || loc != cellName(x, y) {
			return nil
		}
	}
	view := &proposalLayout{Target: []memberLocation{}}
	for _, o := range describeMembers(c) {
		o.ID, o.Name = 0, ""
		switch o.Cell {
		case p.From:
			view.Origin = append(view.Origin, o)
		case p.To:
			view.Target = append(view.Target, o)
		}
	}
	if len(view.Origin) == 0 {
		return nil
	}
	return view
}
