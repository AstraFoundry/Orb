package runtime

import (
	"orb.local/core/ink"
	"testing"
	"testing/synctest"
)

// Fresh variants exercise a closed outline and a quadratic stroke
// followed by a straight line. Neither uses a layout or grid.
func TestInkCommandTransfer(t *testing.T) {
	cases := map[string]inkCommandCase{
		"closed_outline": {
			request: "Sketch a pink kite outline.", color: "pink",
			prefix: `{"points":["550,200","720,370",`, suffix: `"550,800","380,370","550,200"]}`,
			final: `{ "points": ["\u003550,200", "720,370", "550,800","380,370","550,200"] }`,
			want:  []ink.Point{{X: 550, Y: 200}, {X: 720, Y: 370}, {X: 550, Y: 800}, {X: 380, Y: 370}, {X: 550, Y: 200}},
		},
		"quadratic_arc": {
			request: "Draw an arch with a horizontal beam.", color: "multicolor",
			prefix: `{"strokes":[{"color":"red","fill":false,"path":"M200 620Q500 20 800 620"},`,
			suffix: `{"color":"green","fill":false,"path":"M200 620L800 620"}]}`,
			final:  `{ "strokes": [ {"path":"M200 620\u0051500 20 800 620", "color":"red", "fill":false}, {"path":"M200 620L800 620","fill":false,"color":"green"} ] }`,
			// The twelve equal-time samples follow x=200+600t and y=620-1200t(1-t).
			want: []ink.Point{{X: 200, Y: 620, Color: "red"}, {X: 250, Y: 528}, {X: 300, Y: 453}, {X: 350, Y: 395}, {X: 400, Y: 353}, {X: 450, Y: 328}, {X: 500, Y: 320}, {X: 550, Y: 328}, {X: 600, Y: 353}, {X: 650, Y: 395}, {X: 700, Y: 453}, {X: 750, Y: 528}, {X: 800, Y: 620}, {X: 200, Y: 620, Color: "green", Move: true}, {X: 800, Y: 620}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { synctest.Test(t, func(t *testing.T) { checkInkCommand(t, tc) }) })
	}
}
