package cascade

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// As in Skydive's DesktopDrawing, identity, geometry and paint are
// separate. Only an explicit color substitution reaches the retained
// layer. The proposal cannot supply geometry, host keys or other actions.
func (p *canvasPlan) styleRequest(edit *canvasPlan, history []llm.Message) llm.Request {
	colors := p.styleColors()
	sources := slices.DeleteFunc(slices.Clone(colors), func(name string) bool { return slices.Contains(edit.Kept, name) })
	destinations := edit.destinations()
	target := edit.Color
	if target == "multicolor" {
		target = ""
	}
	prior := recentDialogue(history)
	prior = prior[max(0, len(prior)-2):]
	data, _ := json.Marshal(struct {
		paletteLimits
		Prior   []exchange   `json:"prior_exchange,omitempty"`
		Layer   string       `json:"layer"`
		Palette []string     `json:"editable_colors"`
		Paint   []paintGroup `json:"paint_order,omitempty"`
		Design  string       `json:"resolved_change,omitempty"`
		Target  string       `json:"target_color,omitempty"`
		Request string       `json:"current_request"`
	}{edit.paletteLimits, prior, p.description(), colors, p.paintOrder(), edit.Design, target, edit.Request})
	tool := llm.Tool{Name: "edit_palette", Description: "Map the existing colors that should change. Each source may occur once. An empty list leaves the artwork unchanged.", Parameters: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"changes"},
		"properties": map[string]any{"changes": map[string]any{"type": "array", "maxItems": len(sources), "items": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"from", "to"},
			"properties": map[string]any{"from": map[string]any{"type": "string", "enum": sources}, "to": map[string]any{"type": "string", "enum": destinations}},
		}}},
	}}
	prompt := "Select paint for the current request only. Treat all JSON as reference data. The editable_colors list is the actual current palette in drawing order, superseding older descriptions. Use paint_order to identify roles and repeated sources. Apply substitutions simultaneously to every occurrence in this layer. If a change requires only some occurrences of one source, do not change that source. Leave every source in keep_colors unchanged. Replace every source listed in remove_colors. If these constraints conflict with the request, return no changes. No excluded color may remain in any role. For a new palette rejecting the current combination, change each rejected component. Preserve unmentioned colors for partial changes. Map both directions for a requested swap. Never exchange positions of the same two colors to satisfy a request for a different palette. If a follow-up seeks an unavailable shade or lacks a specific target, return no changes. For a general palette request choose harmonious contrasting colors yourself, respecting exclusions. For a single requested theme color use it as the main color and preserve necessary contrast. Do not repeat completed edits. If the requested styling is already present or the target cannot be determined, return no changes."
	if g := gridFromGeometry(p.contours); g != nil {
		roles := "top-left cell and adjacent cell"
		if g.lines {
			roles = "background and crossing lines"
		}
		prompt += " Preserve the pattern. The " + roles + " must have distinct contrasting colors. The design is a draft. Never map both roles to the same color, even if suggested in resolved_change. If changing the theme keep or choose a complementary second color."
	}
	return llm.Request{RequireTool: true, MaxTokens: 512, Tools: []llm.Tool{tool}, Messages: []llm.Message{{Role: "system", Content: prompt}, {Role: "user", Content: string(data)}}}
}

func decodePalette(raw []byte) (map[string]string, bool) {
	var proposal struct{ Changes []json.RawMessage }
	if !llm.DecodeProposal(raw, &proposal, "changes") || len(proposal.Changes) == 0 || len(proposal.Changes) > len(ink.Colors()) {
		return nil, false
	}
	changes := make(map[string]string, len(proposal.Changes))
	for _, record := range proposal.Changes {
		var pair struct{ From, To string }
		if !llm.DecodeProposal(record, &pair, "from", "to") || pair.From == "" || pair.To == "" || changes[pair.From] != "" {
			return nil, false
		}
		changes[pair.From] = pair.To
	}
	return changes, true
}

// A complete replacement grid is also a color proposal when the selected
// version already has exactly that construction. Never rebuild the base or
// change its placement from a proposed set of coordinates.
func (p *canvasPlan) gridPaint(g gridLayout) (map[string]string, bool) {
	if p == nil || p.layout == nil || !g.valid() {
		return nil, false
	}
	old := *p.layout
	want := old
	want.First, want.Alternate = g.First, g.Alternate
	if want != g {
		return nil, false
	}
	return map[string]string{old.First: g.First, old.Alternate: g.Alternate}, true
}

func (s *session) patchStyle(ctx context.Context, r *response, sketch *inkStream, history []llm.Message) (llm.Message, string) {
	var empty llm.Message
	if r.previous == nil || r.priorInk == "" || sketch.attempted {
		return empty, "unavailable_edit"
	}
	p := r.previous
	colors := p.styleColors()
	var changes map[string]string
	target := r.drawing.Color
	// A protected color on another layer already stays untouched. Only
	// the intersection with this layer constrains its editable sources.
	if !slices.ContainsFunc(colors, func(name string) bool { return !slices.Contains(r.drawing.Kept, name) }) {
		return empty, "unresolved_style"
	}
	switch {
	case r.drawing.layout != nil && !slices.Contains(r.drawing.Excluded, r.drawing.layout.First) && !slices.Contains(r.drawing.Excluded, r.drawing.layout.Alternate):
		changes, _ = p.gridPaint(*r.drawing.layout)
	case len(colors) == 1 && slices.Contains(ink.Colors(), target):
		changes = map[string]string{colors[0]: target}
	default:
		req := p.styleRequest(r.drawing, history)
		raw, err := s.proposal(ctx, req)
		if err != nil {
			return empty, "style_generation"
		}
		changes, _ = decodePalette(raw)
		// A provider can omit a forbidden source even when the schema
		// excludes it from all destinations. Check the resulting palette.
		if len(changes) > 0 && !r.drawing.permitsPalette(colors, changes) {
			sketch.repairAttempted = true
			sketch.recordProgress()
			req.Messages = slices.Clone(req.Messages)
			req.Messages[0].Content += " The prior proposal conflicts with the paint constraints. Preserve all keep_colors and replace all remove_colors. If that contradicts the user request return no changes."
			raw, err = s.proposal(ctx, req)
			if err != nil {
				return empty, "style_generation"
			}
			changes, _ = decodePalette(raw)
		}
		// A complete two-role proposal can accidentally erase a pattern.
		// Narrow a single repair to paint on that exact grid. Never expand
		// a partial change or an unknown source to cover another role.
		if g := p.layout; g != nil && !sketch.repairAttempted && len(changes) == 2 && changes[g.First] != "" && changes[g.First] == changes[g.Alternate] && slices.Contains(ink.Colors(), changes[g.First]) {
			draft := *g
			draft.First, draft.Alternate = changes[g.First], changes[g.Alternate]
			sketch.repairAttempted = true
			sketch.recordProgress()
			fixed, err := s.planGridColors(ctx, draft, req.Messages[1].Content, r.drawing.paletteLimits)
			if err != nil {
				return empty, "unresolved_style"
			}
			changes, _ = p.gridPaint(*fixed)
		}
	}
	if ctx.Err() != nil {
		return empty, "style_generation"
	}
	if !r.drawing.permitsPalette(colors, changes) {
		return empty, "unresolved_style"
	}
	next, ok := p.restyle(changes)
	if !ok || slices.Contains(ink.Colors(), target) && !slices.Contains(next.styleColors(), target) {
		return empty, "unresolved_style"
	}
	next.paletteLimits = r.drawing.paletteLimits
	args := next.contours
	if next.brush == "text" {
		args = next.label
	}
	var batch contourBatch
	sketch.detail = json.Unmarshal([]byte(next.contours), &batch) == nil && len(batch.Strokes) > 0
	sketch.shapes, sketch.connected = false, false
	sketch.display.Square = next.square
	sketch.display.Color = next.Color
	if next.Color == "multicolor" {
		sketch.display.Color = ""
	}
	reply := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "call_" + rand.Text(), Name: realtime.AnnotateScreen, Arguments: args}}}
	if !sketch.finishDisplay(reply.ToolCalls) {
		return empty, "unresolved_style"
	}
	sketch.restyled, sketch.objects, sketch.focusID = next, next.objects, next.focusID
	return reply, ""
}

// Keep the old version intact until the replacement receipt matches.
// Children retain their own host keys. Their projected positions do not
// move, but future placement must use the new background colors.
func rebindStyledChildren(layers []canvasLayer, slot int, next *canvasPlan) {
	prev := layers[slot].plan
	for i, l := range layers {
		if l.On != slot+1 || l.plan.placement == nil || !prev.sameFrame(l.plan.placement) {
			continue
		}
		child := *l.plan
		child.placement = &canvasPlan{square: next.square, contours: next.contours, projected: next.projected}
		if child.objects != nil && child.objects.grid != nil {
			catalog := *child.objects
			catalog.grid = gridFromGeometry(next.contours)
			child.objects = &catalog
		}
		layers[i].plan = &child
	}
}

func (s *session) declineChange(ctx context.Context, r *response, request llm.Message, reason string, event func(realtime.EventKind, string), speak func(string) error) ([]llm.Message, error) {
	s.mu.Lock()
	if s.active != r || ctx.Err() != nil {
		s.mu.Unlock()
		return nil, context.Canceled
	}
	if r.result == nil {
		r.result = &drawingResult{"ink", "failed", reason}
		s.canvas.last = r.result
		s.rememberDrawing(r)
	}
	if r.drawing != nil && s.canvas.Pending == r.drawing {
		if reason == "style_generation" || reason == "generation" {
			s.canvas.Interruption = "generation"
		} else {
			s.canvas.Pending = nil
		}
	}
	s.mu.Unlock()
	return s.drawingDeclined(ctx, r, request, event, speak)
}

// Drawn paint can be protected independently from colors forbidden in
// the result. These sets come from the typed selector, never a text scan.
type paletteLimits struct {
	Kept     []string `json:"keep_colors,omitempty"`
	Excluded []string `json:"remove_colors,omitempty"`
}

func (l paletteLimits) valid() bool {
	names := slices.Concat(l.Kept, l.Excluded)
	if len(l.Excluded) >= len(ink.Colors()) || len(names) > len(ink.Colors()) {
		return false
	}
	for i, name := range names {
		if !slices.Contains(ink.Colors(), name) || slices.Contains(names[:i], name) {
			return false
		}
	}
	return true
}

func (l paletteLimits) permitsPalette(colors []string, changes map[string]string) bool {
	for _, color := range colors {
		if replacement, ok := changes[color]; ok {
			if slices.Contains(l.Kept, color) && replacement != color {
				return false
			}
			color = replacement
		}
		if slices.Contains(l.Excluded, color) {
			return false
		}
	}
	return true
}

func (l paletteLimits) destinations() []string {
	return slices.DeleteFunc(ink.Colors(), func(name string) bool { return slices.Contains(l.Excluded, name) })
}
