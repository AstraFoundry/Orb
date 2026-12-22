package cascade

import (
	"strings"
	"testing"
)

const projectionBoard = `{"strokes":[{"kind":"rect","points":[100,100,900,900],"color":"white","fill":true,"tiles":{"rows":10,"columns":10,"alternate":"black","lines":true}}]}`

func TestProjectedBoundaryAfterRounding(t *testing.T) {
	g := gridFromGeometry(projectionBoard)
	if g == nil {
		t.Fatal("missing projection grid")
	}
	// At 80 units per cell the first two inner coordinates of a narrow L
	// round to the outer edges. The three remaining points span a triangle,
	// but each edge is retraced and the actual filled area is zero.
	const thin = `"kind":"polygon","points":[100,100,900,100,900,101,101,101,101,900,100,900]`
	const slit = `100,100,900,100,900,900,501,900,501,300,500,300,500,900,100,900`
	for _, tc := range []struct {
		name, shape string
		fill, want  bool
	}{
		{"collapsed L", thin, true, false},
		{"thin visible L", strings.ReplaceAll(thin, "101", "107"), true, true},
		{"closed slit", `"kind":"polygon","points":[` + slit + `]`, false, false},
		{"closed polyline slit", `"kind":"polyline","points":[` + slit + `,100,100]`, true, false},
		{"merged adjacent vertices", `"kind":"polygon","points":[100,100,101,100,900,100,900,900,100,900,100,101]`, true, true},
		{"subdivided return", `"path":"M 100 100 L 900 100 L 500 101 L 101 101 L 101 900 L 100 900 Z"`, true, false},
		{"second contour vanishes", `"path":"M 100 100 L 900 100 L 100 900 Z M 100 100 L 900 100 L 900 101 L 101 101 L 101 900 L 100 900 Z"`, true, false},
		{"opposite curved lobes", `"path":"M 100 100 Q 100 900 900 900 L 100 900 Q 100 100 900 100 Z"`, true, true},
		{"crossing stroke", `"kind":"polyline","points":[100,100,900,900,100,900,900,100]`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fill := "false"
			if tc.fill {
				fill = "true"
			}
			local := `{` + tc.shape + `,"color":"white","fill":` + fill + `}`
			if _, ok := contourPath([]byte(local)); !ok {
				t.Fatal("invalid local fixture")
			}
			stroke := strings.TrimSuffix(local, "}") + `,"cells":["1,1","3,3"]}`
			start := `{"strokes":[` + stroke
			preview, ok := g.contours(start+",", false, 0)
			full, complete := g.contours(start+"]}", true, 0)
			if ok != tc.want || complete != tc.want || complete && preview[0] != full[0] {
				t.Fatalf("unexpected projection: preview %t, final %t", ok, complete)
			}
		})
	}
}

func TestProjectedAreaOnOutlineEdit(t *testing.T) {
	g := gridFromGeometry(projectionBoard)
	c, ok := newObjectCatalog(`{"strokes":[{"kind":"circle","points":[500,500,100],"color":"green","cells":["1,1"],"fill":true}]}`, g)
	if !ok {
		t.Fatal("missing shape")
	}
	old := c.Objects[0]
	const path = "M 100 100 L 900 100 L 900 101 L 101 101 L 101 900 L 100 900 Z"
	if _, _, ok := c.apply(objectDelta{ID: 1, Path: path}); ok || c.Objects[0] != old {
		t.Fatal("empty replacement changed the catalog")
	}
	if _, _, ok := c.apply(objectDelta{ID: 1, Path: strings.ReplaceAll(path, "101", "107")}); !ok {
		t.Fatal("rejected a visible replacement")
	}
}
