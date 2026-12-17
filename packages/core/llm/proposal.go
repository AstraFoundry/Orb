package llm

import (
	"bytes"
	"encoding/json"
	"slices"
	"unicode/utf8"
)

// DecodeProposal accepts one flat, typed model proposal. Reject duplicate
// fields, case aliases and nulls instead of letting a later value silently
// override an earlier decision. Callers validate the operation and bounds.
func DecodeProposal(raw []byte, dst any, keys ...string) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool, len(keys))
	for d.More() {
		t, err := d.Token()
		key, ok := t.(string)
		if err != nil || !ok || seen[key] || !slices.Contains(keys, key) {
			return false
		}
		seen[key] = true
		var v json.RawMessage
		if d.Decode(&v) != nil || bytes.Equal(v, []byte("null")) {
			return false
		}
	}
	return json.Unmarshal(raw, dst) == nil
}
