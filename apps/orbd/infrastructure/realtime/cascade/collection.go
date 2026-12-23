package cascade

import (
	"encoding/json"

	"orb.local/core/llm"
)

// Batch edits operate only on the selected version. Recovery and
// delegation remain separate operations with narrower capabilities.
func offerCollection(props map[string]any, objects []inkObject) {
	ids := make([]int, len(objects))
	for i, o := range objects {
		ids[i] = o.ID
	}
	id := map[string]any{"type": "integer", "enum": ids}
	props["ids"] = map[string]any{"type": "array", "minItems": 1, "maxItems": len(ids), "uniqueItems": true, "items": id, "description": "Current member IDs receiving this same patch. Use instead of id."}
	fields := map[string]any{"id": id, "ids": props["ids"]}
	for _, key := range collectionProperties {
		if spec, ok := props[key]; ok {
			fields[key] = spec
		}
	}
	props["edits"] = map[string]any{"type": "array", "minItems": 1, "maxItems": len(ids), "items": map[string]any{"type": "object", "additionalProperties": false, "properties": fields}, "description": "Use alone for simultaneous patches to disjoint sets. Each patch addresses id or ids."}
}

var collectionProperties = []string{"color", "shift", "distance", "cell", "row", "column", "x", "y", "relation", "to_id", "gap", "symbol", "path", "scale_percent", "delete"}

// Never mix a collection with a separate operation or nested recovery.
// Decode each patch separately to reject nulls, duplicates and aliases.
func collectionDeltas(raw []byte, limit int) ([]objectDelta, bool) {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil || keys["ids"] == nil && keys["edits"] == nil {
		return nil, false
	}
	edits := []json.RawMessage{raw}
	if keys["edits"] != nil {
		var env struct{ Edits []json.RawMessage }
		if !llm.DecodeProposal(raw, &env, "edits") || len(env.Edits) < 1 || len(env.Edits) > limit {
			return nil, true
		}
		edits = env.Edits
	}
	var deltas []objectDelta
	for _, part := range edits {
		var edit struct {
			objectDelta
			IDs []int `json:"ids"`
		}
		var fields map[string]json.RawMessage
		if !llm.DecodeProposal(part, &fields, append([]string{"id", "ids"}, collectionProperties...)...) ||
			(fields["id"] != nil) == (fields["ids"] != nil) || json.Unmarshal(part, &edit) != nil {
			return nil, true
		}
		if fields["id"] != nil {
			edit.IDs = []int{edit.ID}
		}
		if len(edit.IDs) == 0 || len(edit.IDs)+len(deltas) > limit || edit.objectDelta == (objectDelta{ID: edit.ID}) {
			return nil, true
		}
		for _, id := range edit.IDs {
			d := edit.objectDelta
			d.ID = id
			deltas = append(deltas, d)
		}
	}
	return deltas, true
}

func (c *objectCatalog) collectionPatch(deltas []objectDelta, grid *tileGrid) (objectPatch, string) {
	if len(deltas) == 0 || len(c.Objects) < 2 {
		return objectPatch{}, invalidProposal
	}
	next, raw, issue := c.applyDeltas(deltas)
	if issue == invalidPosition {
		return objectPatch{rejectedFree: c.rejectedFreePositions(deltas)}, issue
	}
	if issue != "" {
		return objectPatch{}, issue
	}
	patch := objectPatch{next: next, args: raw, change: objectChange{translateInk: c.translationsTo(next)}}
	if len(deltas) == 1 && !deltas[0].Delete {
		patch.focus = deltas[0].ID
	}
	return patch, ""
}
