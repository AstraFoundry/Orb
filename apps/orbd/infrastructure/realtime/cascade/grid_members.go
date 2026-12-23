package cascade

import (
	"encoding/json"
	"fmt"
)

// Address and stacking order describe the observed scene. Member IDs are
// local to their layer. The final member at an address is uppermost, and
// Below retains all earlier members in paint order, including hidden ones.
type gridMember struct {
	Layer  int          `json:"layer"`
	ID     int          `json:"id"`
	Color  string       `json:"color"`
	Symbol string       `json:"symbol,omitempty"`
	Kind   string       `json:"kind,omitempty"`
	Below  []gridMember `json:"below,omitempty"`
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
			key := fmt.Sprintf("%d,%d", o.Column, o.Row)
			member := gridMember{Layer: l.Number, ID: o.ID, Color: o.Color, Symbol: o.Symbol, Kind: o.Kind}
			if prev, ok := result[key]; ok {
				lower := prev.Below
				prev.Below = nil
				member.Below = append(lower, prev)
			}
			result[key] = member
		}
	}
	return result
}

// Bound work by actual instances. Reusing an address never erases a
// member from the count or grants extra capacity.
func placementCount(data []json.RawMessage) (int, string) {
	count := 0
	for _, record := range data {
		var v struct {
			Cells   []string
			Symbols string
		}
		if json.Unmarshal(record, &v) != nil {
			return 0, "placement_format"
		}
		if v.Symbols == "" {
			count += max(1, len(v.Cells))
		} else {
			for _, symbol := range v.Symbols {
				if symbol != ' ' {
					count++
				}
			}
		}
		if count > maxTiles {
			return count, "placement_count"
		}
	}
	return count, ""
}

// A requested population constrains only the complete submission.
// The ordinary projector validates the format of each record.
func (g *tileGrid) checkMembers(data []json.RawMessage) string {
	count, issue := placementCount(data)
	if issue == "" && g.symbolCount > 0 && count != g.symbolCount {
		return "placement_count"
	}
	return issue
}

// Internal occupancy lookups use renderer indices. Only the model-facing
// copy needs named keys. Keep the entire stack and its paint order.
func (g *tileGrid) namedMembers() map[string]gridMember {
	members := make(map[string]gridMember, len(g.occupied))
	for key, v := range g.occupied {
		col, row, ok := g.address(key)
		if ok {
			members[cellName(col, g.rows+1-row)] = v
		}
	}
	return members
}
