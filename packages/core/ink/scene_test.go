package ink

import (
	"strings"
	"testing"
)

func TestPackets(t *testing.T) {
	var s Scene
	apply := func(u Update) {
		t.Helper()
		before := s
		next, paint, e := s.Apply(u)
		if e != nil || !paint {
			t.Fatal(u, e)
		}
		if _, again, e := next.Apply(u); again || e != nil {
			t.Fatal("repaint on retransmission", u)
		}
		if before.Preview != nil && before.Preview == next.Preview {
			t.Fatal("modified visible stroke")
		}
		s = next
	}
	reject := func(u Update) {
		t.Helper()
		if _, paint, e := s.Apply(u); e == nil || paint {
			t.Fatal("accepted", u)
		}
	}
	label := Update{ID: "title", Phase: "ready", Tool: "text", Text: "Start", Path: "1,1"}
	apply(label)
	start := Update{ID: "path", Phase: "begin", Tool: "marker", Path: "0,0 100,10"}
	apply(start)
	reject(label)
	reject(Update{ID: "path", Seq: 2, Phase: "delta", Path: "120,80"})
	apply(Update{ID: "path", Seq: 1, Phase: "delta", Path: "120,80"})
	reject(start)
	apply(Update{ID: "path", Seq: 2, Phase: "pause"})
	reject(Update{ID: "path", Seq: 3, Phase: "delta", Path: "140,80"})
	apply(Update{ID: "path", Seq: 3, Phase: "resume", Path: "140,80"})
	reject(Update{ID: "path", Seq: 4, Phase: "ready", Path: "0,0 20,1"})
	apply(Update{ID: "path", Seq: 4, Phase: "ready", Path: "0,0 100,10 120,80 140,80 1000,1000"})
	if s.Preview != nil || len(s.Marks) != 2 || len(s.Marks[1].Points) != 5 {
		t.Fatal(s)
	}
	reject(start)
	apply(Update{ID: "path", Phase: "erase"})
	reject(start)
	start.ID = "other"
	apply(start)
	apply(Update{ID: "other", Seq: 1, Phase: "cancel"})
	reject(start)
	if s.Preview != nil || len(s.Marks) != 1 || s.Marks[0].Text != "Start" {
		t.Fatal(s)
	}
}
func TestInvalidPackets(t *testing.T) {
	for _, u := range []Update{
		{ID: "a", Phase: "begin", Tool: "click", Path: "0,0"},
		{ID: "a", Phase: "ready", Tool: "text", Text: "a\nb", Path: "0,0"},
		{ID: "a", Phase: "ready", Tool: "text", Text: "a", Path: "0,0 1,1"},
		{ID: "a", Phase: "begin", Tool: "pen", Path: "-1,0"},
		{ID: "a", Phase: "begin", Tool: "pen", Path: "10,1001"},
		{ID: "a", Phase: "begin", Tool: "pen", Path: strings.Repeat("1,1 ", 2049)},
		{ID: "a", Phase: "begin", Tool: "pen", Path: "1,NaN"},
		{ID: "a", Phase: "begin", Tool: "pen", Path: "1,1", Width: 100},
	} {
		if _, paint, e := (Scene{}).Apply(u); e == nil || paint {
			t.Fatal("accepted invalid packet")
		}
	}
}

func TestInkCaptionAndReplacement(t *testing.T) {
	a := Update{ID: "caption", Tool: "pen", Phase: "ready", Path: "0,0 500,500 1000,1000", Anchor: "North"}
	start := Scene{}
	if _, _, err := start.Apply(a); err == nil {
		t.Fatal("unresolved caption drawn")
	}
	u, err := a.ResolveAnchor(Point{X: 121, Y: 520}, Point{X: 200, Y: 580})
	if err != nil || u.Anchor != "" || u.Path != "121,520 161,550 200,580" {
		t.Fatal(u, err)
	}
	for _, end := range []Point{{}, {X: 1001, Y: 504}, {X: 1000, Y: 1001}, {X: 320, Y: 520}} {
		if _, err := a.ResolveAnchor(Point{X: 121, Y: 520}, end); err == nil {
			t.Fatal("invalid region", end)
		}
	}
	s, _, err := start.Apply(u)
	if err != nil {
		t.Fatal(err)
	}
	next := Update{ID: "replacement", Tool: "marker", Phase: "begin", Replace: true, Path: "900,300 500,100"}
	if _, _, err = s.Apply(next); err == nil {
		t.Fatal("partial replacement removed ink")
	}
	next.Phase = "ready"
	replaced, paint, err := s.Apply(next)
	if err != nil || !paint || len(replaced.Marks) != 1 || replaced.Marks[0].ID != "replacement" || s.Marks[0].ID != "caption" {
		t.Fatal(replaced, s, err)
	}
	if _, paint, err = replaced.Apply(next); err != nil || paint {
		t.Fatal("duplicate replacement")
	}
}

func TestInkLiftAndAtomicCorrection(t *testing.T) {
	s := Scene{}
	for _, id := range []string{"keep", "previous"} {
		var err error
		s, _, err = s.Apply(Update{ID: id, Phase: "ready", Tool: "pen", Path: "25,25 300,300"})
		if err != nil {
			t.Fatal(err)
		}
	}
	u := Update{ID: "new", Phase: "begin", Tool: "pen", Path: "20,20 20,600 | 400,200 580,100"}
	for _, invalid := range []string{"| 20,10 30,40", "40,90|20,30", "0,0 1,1 |", "0,0 1,1 | | 0,0 1,1"} {
		bad := u
		bad.Path = invalid
		if _, _, err := s.Apply(bad); err == nil {
			t.Fatal(invalid)
		}
	}
	preview, _, err := s.Apply(u)
	if err != nil || !preview.Preview.Points[2].Move || len(preview.Confirmed().Marks) != 2 {
		t.Fatal(preview, err)
	}
	end := Update{ID: "new", Seq: 1, Phase: "ready", Replace: true, Path: "20,20 20,600 400,200 580,100"}
	if _, _, err := preview.Apply(end); err == nil {
		t.Fatal("final joined two strokes")
	}
	end.Path = u.Path
	result, paint, err := preview.Apply(end)
	if err != nil || !paint || len(result.Marks) != 2 || result.Marks[0].ID != "keep" || result.Marks[1].ID != "new" || !result.Marks[1].Points[2].Move {
		t.Fatal(result, err)
	}
	if _, changed, err := result.Apply(Update{ID: "previous", Phase: "ready", Tool: "pen", Path: "25,25 300,300"}); err == nil || changed {
		t.Fatal("delayed packet resurrected a replaced mark")
	}
	if _, changed, err := result.Apply(end); err != nil || changed {
		t.Fatal("replayed correction")
	}
}
