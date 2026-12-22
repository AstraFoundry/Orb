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

func TestInkColorsAndFillsRemainPartOfThePreview(t *testing.T) {
	const triangle = "magenta!:100,100 200,100 150,200 100,100"
	first := Update{ID: "picture", Tool: "pen", Phase: "begin", Square: true, Path: triangle}
	preview, _, err := (Scene{}).Apply(first)
	if err != nil {
		t.Fatal(err)
	}
	delta := Update{ID: first.ID, Seq: 1, Phase: "delta", Path: "| cyan:300,300 400,400"}
	for _, bad := range []string{"red:100,200 300,400", "| cyan:300,300", "| scarlet:300,300 400,400", "| 300,300 red:400,400"} {
		u := delta
		u.Path = bad
		if _, changed, err := preview.Apply(u); err == nil || changed {
			t.Fatal("invalid lift or color", u)
		}
	}
	s, _, err := preview.Apply(delta)
	if err != nil {
		t.Fatal(err)
	}
	end := Update{ID: first.ID, Seq: 2, Phase: "ready", Path: triangle + " " + delta.Path}
	for _, bad := range []string{strings.Replace(end.Path, "magenta", "blue", 1), strings.Replace(end.Path, "!", "", 1), strings.Replace(end.Path, "cyan", "red", 1)} {
		u := end
		u.Path = bad
		if _, changed, err := s.Apply(u); err == nil || changed {
			t.Fatal("mutated prefix", bad)
		}
	}
	final, _, err := s.Apply(end)
	if err != nil || len(final.Marks) != 1 || !final.Marks[0].Square || !final.Marks[0].Points[0].Fill || !final.Marks[0].Points[4].Move || final.Marks[0].Points[4].Color != "cyan" {
		t.Fatal(err)
	}
	first.Phase = "ready"
	first.Path = "red!:10,20 30,40 20,70 100,300 | green:10,10 20,20"
	if _, _, err := (Scene{}).Apply(first); err == nil {
		t.Fatal("accepted open fill")
	}
}

func TestRevisePreservesLayerOrderAtCapacity(t *testing.T) {
	s := Scene{Marks: make([]Stroke, 32)}
	for i := range s.Marks {
		s.Marks[i] = Stroke{Width: i + 1, Points: []Point{{X: i}, {X: i + 1}}}
	}
	u := Update{ID: "edit", Tool: "pen", Phase: "begin", Path: "40,50 60,70"}
	if _, _, err := s.Apply(u); err == nil {
		t.Fatal("accepted addition at capacity")
	}
	preview, _, err := s.Revise(u, 5)
	if err != nil || preview.Preview == nil {
		t.Fatal(err)
	}
	finish := Update{ID: "edit", Seq: 1, Phase: "ready", Replace: true}
	if _, _, err = preview.Revise(finish, 32); err == nil {
		t.Fatal("out of range")
	}
	next, _, err := preview.Revise(finish, 5)
	if err != nil || len(next.Marks) != 32 || next.Marks[5].ID != "edit" || s.Marks[5].ID != "" {
		t.Fatal("not atomic", err)
	}
	for i, m := range next.Marks {
		if i != 5 && m.Points[0].X != i {
			t.Fatal("changed layer", i)
		}
	}
}

func TestReviseCountsOnlyVisiblePointsAtCapacity(t *testing.T) {
	var full Scene
	for i, n := range []int{2048, 1024, 2048, 2048, 1024} {
		full.Marks = append(full.Marks, Stroke{ID: string(rune('a' + i)), Tool: "pen", Points: make([]Point, n)})
	}
	const slot = 1
	begin := Update{ID: "revision", Phase: "begin", Tool: "pen", Path: "10,20 30,40"}
	if _, paint, err := full.Apply(begin); err == nil || paint {
		t.Fatal("addition exceeded the point limit")
	}
	preview, paint, err := full.Revise(begin, slot)
	if err != nil || !paint || preview.Preview == nil {
		t.Fatal("the hidden original exhausted the preview budget", err)
	}
	cancelled, _, err := preview.Revise(Update{ID: begin.ID, Seq: 1, Phase: "cancel"}, slot)
	if err != nil || cancelled.Preview != nil || cancelled.Marks[slot].ID != "b" {
		t.Fatal("cancellation lost the original", err)
	}
	delta := Update{ID: begin.ID, Seq: 1, Phase: "delta", Path: strings.Repeat(" 50,60", 1022)}
	preview, _, err = preview.Revise(delta, slot)
	if err != nil || len(preview.Preview.Points) != 1024 {
		t.Fatal("replacement could not use its full budget", err)
	}
	for _, tooLarge := range []Update{
		{ID: begin.ID, Seq: 2, Phase: "delta", Path: "80,90"},
		{ID: begin.ID, Seq: 2, Phase: "ready", Replace: true, Path: begin.Path + delta.Path + " 80,90"},
	} {
		if _, paint, err := preview.Revise(tooLarge, slot); err == nil || paint {
			t.Fatal("excess point in", tooLarge.Phase)
		}
	}
	revised, paint, err := preview.Revise(Update{ID: begin.ID, Seq: 2, Phase: "ready", Replace: true}, slot)
	if err != nil || !paint || revised.Preview != nil || len(revised.Marks) != len(full.Marks) ||
		revised.Marks[slot].ID != begin.ID || len(revised.Marks[slot].Points) != 1024 || full.Marks[slot].ID != "b" {
		t.Fatal("replacement did not commit in place", err)
	}
}
