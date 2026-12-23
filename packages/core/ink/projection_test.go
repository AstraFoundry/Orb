package ink

import (
	"slices"
	"testing"
)

func TestProjectionCoversOrderedGeometryAndPaint(t *testing.T) {
	s := Stroke{ID: "first", Tool: "pen", Color: "red", Width: 3, Points: []Point{{X: 1, Y: 3, Color: "blue", Glyph: "★"}, {X: 3, Y: 7}, {Move: true, X: 1, Y: 3, Color: "green", Glyph: "☀"}, {X: 3, Y: 7}}}
	want := s.Projection()
	s.ID = "second"
	if len(want) != 64 || s.Projection() != want {
		t.Fatal("delivery IDs are not geometry")
	}
	for _, change := range []func(*Stroke){
		func(q *Stroke) { q.Points[0].Color = "green" },
		func(q *Stroke) { q.Points[1].X++ },
		func(q *Stroke) { q.Points[0].Glyph = "☀" },
		func(q *Stroke) {
			q.Points[0], q.Points[2] = q.Points[2], q.Points[0]
			q.Points[0].Move = false
			q.Points[2].Move = true
		},
		func(q *Stroke) { q.Square = true },
		func(q *Stroke) { q.Points[2].Move = false },
	} {
		q := s
		q.Points = slices.Clone(s.Points)
		change(&q)
		if q.Projection() == want {
			t.Fatal("missed geometry disagreement", q)
		}
	}
}
