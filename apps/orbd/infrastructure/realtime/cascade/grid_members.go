package cascade

import (
	"encoding/json"
	"fmt"
)

// A new placement is a separate layer. Resolve other occupants from
// confirmed layers in this exact grid frame, excluding the version being
// replaced. Expose only display addresses and styles, never layer keys.
type gridMember struct {
	Color  string `json:"color"`
	Symbol string `json:"symbol,omitempty"`
	Kind   string `json:"kind,omitempty"`
}

func (state *canvasState) gridMembers(base int, frame, replaced *canvasPlan) map[string]gridMember {
	var result map[string]gridMember
	for _, l := range state.Layers {
		p := l.plan
		if p == nil || p == replaced || p.baseLayer != base || p.objects == nil || !frame.sameFrame(p.placement) {
			continue
		}
		for _, o := range p.objects.Objects {
			if o.Cell == "" {
				continue
			}
			if result == nil {
				result = make(map[string]gridMember)
			}
			result[fmt.Sprintf("%d,%d", o.Column, o.Row)] = gridMember{o.Color, o.Symbol, o.Kind}
		}
	}
	return result
}

// Keep a repeated custom shape within the same member budget as symbols.
// Parts of a figure may share a cell within one new layer. A different
// confirmed layer owns its addressed positions until it is edited.
func (g *tileGrid) checkMembers(data []json.RawMessage) string {
	count := 0
	for _, record := range data {
		var v struct {
			Cells   []string
			Row     int
			Symbols string
		}
		if json.Unmarshal(record, &v) != nil {
			return "placement_format"
		}
		if v.Symbols != "" {
			for col, symbol := range []rune(v.Symbols) {
				if symbol != ' ' {
					v.Cells = append(v.Cells, fmt.Sprintf("%d,%d", col+1, v.Row))
				}
			}
		}
		count += max(1, len(v.Cells))
		if count > maxTiles {
			return "placement_count"
		}
		for _, cell := range v.Cells {
			if _, reserved := g.occupied[cell]; reserved {
				return "placement_occupied"
			}
		}
	}
	return ""
}
