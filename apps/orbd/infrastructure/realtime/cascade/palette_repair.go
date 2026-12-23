package cascade

import (
	"context"
	"encoding/json"
	"slices"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

var paletteDeclines = []string{"unresolved", "unsupported", "conflict", "already_satisfied"}

// A proposal has no execution authority. A decline or an unrecognized
// envelope terminates planning, even when accompanied by valid edits.
func readPalette(raw []byte) (map[string]string, string) {
	if changes, ok := decodePalette(raw); ok {
		return changes, ""
	}
	var proposal struct {
		Changes []json.RawMessage
		Decline *string
	}
	if !llm.DecodeProposal(raw, &proposal, "changes", "decline") || proposal.Changes == nil || len(proposal.Changes) != 0 {
		return nil, "invalid_proposal"
	}
	if proposal.Decline == nil {
		return nil, "empty_proposal"
	}
	if !slices.Contains(paletteDeclines, *proposal.Decline) {
		return nil, "invalid_proposal"
	}
	return nil, "declined"
}

// Check the resulting paint against the typed contract. Only the model
// chooses a design. A contrast request preserves distinct groups.
func (p *canvasPlan) evaluatePalette(edit *canvasPlan, colors []string, changes map[string]string) (*canvasPlan, string) {
	if len(changes) == 0 {
		return nil, "invalid_proposal"
	}
	if !edit.permitsPalette(colors, changes) {
		return nil, "constraint_conflict"
	}
	changed := false
	for from, to := range changes {
		if !slices.Contains(colors, from) || !slices.Contains(ink.Colors(), to) {
			return nil, "invalid_proposal"
		}
		changed = changed || from != to
	}
	if !changed {
		return nil, "unchanged"
	}
	next, ok := p.restyle(changes)
	if !ok {
		return nil, "constraint_conflict"
	}
	result := next.styleColors()
	if edit.Goal == "permute" && (len(result) != len(colors) || slices.ContainsFunc(result, func(c string) bool { return !slices.Contains(colors, c) })) {
		return nil, "constraint_conflict"
	}
	if slices.Contains(ink.Colors(), edit.Color) && !slices.Contains(result, edit.Color) {
		return nil, "constraint_conflict"
	}
	if edit.Goal == "simplify" && len(result) >= len(colors) {
		return nil, "constraint_conflict"
	}
	if edit.Goal == "contrast" && len(result) < len(colors) {
		return nil, "constraint_conflict"
	}
	// A palette is a data contract, not a visibility measurement. Spatial
	// context can make a permutation useful. Measure the rendered result
	// independently rather than treating palette membership as proof.
	return next, ""
}

func (s *session) planPalette(ctx context.Context, sketch *inkStream, p, edit *canvasPlan, colors []string, history []llm.Message) (*canvasPlan, string) {
	if !edit.paletteLimits.valid() {
		return nil, "constraint_conflict"
	}
	if len(colors) == 0 {
		return nil, "projection_failed"
	}
	if !slices.ContainsFunc(colors, func(name string) bool { return !slices.Contains(edit.Kept, name) }) {
		return nil, "protected_palette"
	}
	if edit.Goal == "permute" && (len(edit.allowedPaint(colors)) < 2 || slices.ContainsFunc(colors, func(c string) bool { return slices.Contains(edit.Excluded, c) })) {
		return nil, "constraint_conflict"
	}
	if edit.layout != nil && !slices.Contains(edit.Excluded, edit.layout.First) && !slices.Contains(edit.Excluded, edit.layout.Alternate) {
		changes, _ := p.gridPaint(*edit.layout)
		return p.evaluatePalette(edit, colors, changes)
	}
	if len(colors) == 1 && slices.Contains(ink.Colors(), edit.Color) {
		return p.evaluatePalette(edit, colors, map[string]string{colors[0]: edit.Color})
	}
	req := p.styleRequest(edit, history)
	for {
		raw, err := s.proposal(ctx, req)
		if err != nil || ctx.Err() != nil {
			return nil, "generation_failed"
		}
		changes, issue := readPalette(raw)
		if issue == "declined" || issue == "invalid_proposal" {
			return nil, issue
		}
		if issue == "" {
			var next *canvasPlan
			next, issue = p.evaluatePalette(edit, colors, changes)
			if issue == "" {
				return next, ""
			}
		}
		if sketch.repairAttempted {
			return nil, issue
		}
		// Preserve the existing narrow two-role repair for complete grid drafts.
		// It shares the same single retry as all other paint corrections.
		if g := p.layout; g != nil && edit.Goal == "" && len(changes) == 2 && changes[g.First] == changes[g.Alternate] && slices.Contains(ink.Colors(), changes[g.First]) && edit.permitsPalette(colors, changes) {
			draft := *g
			draft.First, draft.Alternate = changes[g.First], changes[g.Alternate]
			sketch.repairAttempted = true
			sketch.recordProgress()
			fixed, err := s.planGridColors(ctx, draft, req.Messages[1].Content, edit.paletteLimits)
			if err != nil {
				return nil, issue
			}
			changes, _ = p.gridPaint(*fixed)
			return p.evaluatePalette(edit, colors, changes)
		}
		if edit.Goal == "" && (len(changes) == 0 || edit.permitsPalette(colors, changes)) {
			return nil, issue
		}
		sketch.repairAttempted = true
		sketch.recordProgress()
		req.Messages = slices.Clone(req.Messages)
		// Only reflect typed, vocabulary-checked colors. An unknown source
		// or destination may itself contain instructions.
		if issue == "constraint_conflict" || issue == "unchanged" {
			if draft := knownPaint(changes); draft != "" {
				req.Messages[0].Content += "\nRejected source-to-destination mapping: " + draft
			}
		}
		req.Messages[0].Content += "\nNo edit was applied. The previous draft failed validation (" + issue + "). Replan from the original palette and constraints. Give one complete, effective mapping within the same scope or explicitly decline. Do not guess a specified substitution."
	}
}

func knownPaint(changes map[string]string) string {
	colors := ink.Colors()
	for from, to := range changes {
		if !slices.Contains(colors, from) || !slices.Contains(colors, to) {
			return ""
		}
	}
	draft, _ := json.Marshal(changes)
	return string(draft)
}
