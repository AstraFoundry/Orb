package runtime

import (
	"fmt"
	"testing"
)

// Mirror the reference and change dimensions without changing the last
// two utterances. Following a fixed slot or most recent array entry fails.
// Expectations come only from the cells visible in each committed scene.
func TestLiveObjectMirrors(t *testing.T) {
	model := liveLayerModel(t)
	for _, spec := range []struct {
		width, height int
		side          string
	}{
		{4, 3, "left"},
		{6, 4, "right"},
	} {
		t.Run(spec.side, func(t *testing.T) {
			run := runLayeredInk(t, model,
				fmt.Sprintf("Draw a bare tiled rectangle, %d columns wide and %d rows tall. Alternate mint and gray cells. No other marks.", spec.width, spec.height),
				fmt.Sprintf("Put an orange ◆ in each of the two bottom corners. Put a purple ☂ in the top %s corner of the grid. Only these three marks.", spec.side),
				"Turn the diamond in the same column as the umbrella blue.",
				"Now move that one up by exactly one square.")
			checkObjectFrames(t, run)
			grid, err := paintedGrid(openingPaths(run.commits[0].Marks[0]), spec.width, spec.height)
			if err != nil {
				t.Fatal(err)
			}
			col, other := 0, spec.width-1
			if spec.side == "right" {
				col, other = other, col
			}
			bottom := spec.height - 1
			var want paintedPosition
			for i, scene := range run.commits[1:] {
				paths := openingPaths(scene.Marks[1])
				if len(paths) != 3 {
					t.Fatalf("step %d painted %d members", i+2, len(paths))
				}
				got, err := readPaintedSymbols(grid, paths)
				if err != nil {
					t.Fatal(err)
				}
				switch i {
				case 0:
					for _, c := range []int{col, other} {
						if v := got[bottom][c]; v.glyph != '◆' || v.color != "orange" {
							t.Fatalf("incorrect corner item in column %d", c)
						}
					}
					if v := got[0][col]; v.glyph != '☂' || v.color != "purple" {
						t.Fatal("incorrect reference")
					}
					want = got
				case 1:
					want[bottom][col].color = "blue"
				case 2:
					v := want[bottom][col]
					v.bounds = got[bottom-1][col].bounds
					want[bottom-1][col] = v
					want[bottom][col] = paintedSymbol{}
				}
				if got != want {
					t.Fatalf("wrong member or changed neighbor at step %d", i+2)
				}
			}
		})
	}
}
