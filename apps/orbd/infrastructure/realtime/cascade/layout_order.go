package cascade

import "slices"

// Layout is projected from measured members, as for the layer catalog in
// ADR 061. Entries index the supplied slice in paint order starting at one.
// Ties matter, both for alignment and for coincident independent objects.
// Keep space linear in the catalog and never compare unrelated frames.
type layoutOrder struct {
	Frame      string  `json:"frame"`
	Horizontal [][]int `json:"centers_left_to_right_by_member_number"`
	Vertical   [][]int `json:"centers_top_to_bottom_by_member_number"`
	Top        [][]int `json:"top_edges_high_to_low_by_member_number,omitempty"`
	Stacks     [][]int `json:"shared_cell_back_to_front_by_member_number,omitempty"`
}

func compareLayout(members []memberLocation) *layoutOrder {
	if len(members) < 2 || len(members) > maxTiles {
		return nil
	}
	grid := slices.ContainsFunc(members, func(m memberLocation) bool { return m.Bounds == nil })
	x, y, tops := map[int][]int{}, map[int][]int{}, map[int][]int{}
	stacks := map[string][]int{}
	for i, m := range members {
		if m.Cell != "" {
			stacks[m.Cell] = append(stacks[m.Cell], i+1)
		}
		var left, vertical int
		if grid {
			col, row := cellCoordinates(m.Cell)
			if col == 0 || row == 0 {
				return nil
			}
			left, vertical = col, -row
		} else {
			if m.Bounds == nil {
				return nil
			}
			b := m.Bounds
			left, vertical = b.Left+b.Right, b.Top+b.Bottom
			tops[b.Top] = append(tops[b.Top], i+1)
		}
		x[left] = append(x[left], i+1)
		y[vertical] = append(y[vertical], i+1)
	}
	order := &layoutOrder{Frame: "free", Horizontal: sortedBands(x), Vertical: sortedBands(y)}
	if grid {
		order.Frame = "cell_centers"
	} else {
		order.Top = sortedBands(tops)
	}
	for i, m := range members {
		if stack := stacks[m.Cell]; len(stack) > 1 && stack[0] == i+1 {
			order.Stacks = append(order.Stacks, stack)
		}
	}
	return order
}

func sortedBands(axis map[int][]int) [][]int {
	keys := make([]int, 0, len(axis))
	for k := range axis {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([][]int, 0, len(keys))
	for _, k := range keys {
		out = append(out, axis[k])
	}
	return out
}

// The old layout is useful for comparisons only when every member still
// has its identity and the two snapshots share their order and frame.
func previousLayout(plan *canvasPlan) *layoutOrder {
	before, after := plan.priorObjects, plan.objects
	if before == nil || after == nil || len(before.Objects) != len(after.Objects) || before.Columns != after.Columns || before.Rows != after.Rows {
		return nil
	}
	for i, a := range before.Objects {
		b := after.Objects[i]
		if a.ID != b.ID || (a.Cell == "") != (b.Cell == "") {
			return nil
		}
	}
	old := compareLayout(describeMembers(before))
	if old == nil {
		return nil
	}
	current := compareLayout(describeMembers(after))
	if current == nil || current.Frame != old.Frame {
		return nil
	}
	return old
}
