package cascade

import (
	"context"
	"encoding/json"
	"slices"

	"orb.local/core/llm"
)

// Some providers omit the mode or repeat style fields outside drawing. Like
// LiveKit's argument feedback, allow one proposal before any dispatch.
// The invalid response is never executed or echoed to the model. Require
// the same operation, layer and style in a freshly validated envelope.
func (s *session) repairDrawingSelection(ctx context.Context, req llm.Request, raw []byte, edits []string, invalid error) (turnContext, error) {
	var mixed struct {
		Mode         *string
		Correction   *bool
		Brush, Color *string
		Width        *int
		Drawing      json.RawMessage `json:"drawing"`
	}
	if !llm.DecodeProposal(raw, &mixed, "mode", "drawing", "correction", "brush", "color", "width") ||
		mixed.Mode != nil && (*mixed.Mode != "ink" || mixed.Brush == nil && mixed.Color == nil && mixed.Width == nil) {
		return turnContext{}, invalid
	}
	draft, err := decodeContext([]byte(`{"mode":"ink","drawing":` + string(mixed.Drawing) + `}`))
	if err != nil || draft.gridDraft != nil ||
		!slices.Contains(edits, draft.Edit) || draft.Edit == "resume" ||
		mixed.Brush != nil && *mixed.Brush != draft.Brush || mixed.Color != nil && *mixed.Color != draft.Color ||
		mixed.Width != nil && *mixed.Width != draft.Width {
		return turnContext{}, invalid
	}
	scope, _ := json.Marshal(struct {
		Grid        *gridLayout `json:"grid,omitempty"`
		SymbolCount int         `json:"symbol_count,omitempty"`
		Edit        string      `json:"edit"`
		Layer       int         `json:"layer,omitempty"`
		Brush       string      `json:"brush,omitempty"`
		Color       string      `json:"color,omitempty"`
		Width       int         `json:"width,omitempty"`
		Redesign    bool        `json:"redesign,omitempty"`
	}{draft.Layout, draft.SymbolCount, draft.Edit, draft.Layer, draft.Brush, draft.Color, draft.Width, draft.Redesign})
	req.Messages = slices.Clone(req.Messages)
	req.Messages[0].Content += "\nThe envelope was invalid. No action was taken. Only if the current request authorizes this same edit, return mode ink and drawing at the root, including the exact same edit, layer and style. Otherwise use conversation. Put all drawing fields inside drawing. Preserve these nested fields: " + string(scope)
	fresh, err := s.proposal(ctx, req)
	if err != nil {
		return turnContext{}, err
	}
	var envelope struct{ Drawing json.RawMessage }
	c, err := decodeContext(fresh)
	if err != nil || c.gridDraft != nil || !llm.DecodeProposal(fresh, &envelope, "mode", "drawing", "correction") || envelope.Drawing == nil ||
		c.Mode != "ink" || c.Edit != draft.Edit || c.Layer != draft.Layer ||
		(c.Layout == nil) != (draft.Layout == nil) || c.Layout != nil && *c.Layout != *draft.Layout || c.SymbolCount != draft.SymbolCount || c.Brush != draft.Brush || c.Color != draft.Color || c.Width != draft.Width || c.Redesign != draft.Redesign {
		return turnContext{}, invalid
	}
	return c, nil
}
