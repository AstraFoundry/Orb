package ink

import (
	"strings"
	"testing"
)

const symbolBox = "blue@265A:10,20 30,40"

func TestGlyphBox(t *testing.T) {
	u := Update{ID: "g", Tool: "pen", Phase: "ready", Square: true,
		Path: "0,0 1,1 | " + symbolBox + " | red@1f680:0,0 1000,1000 | green!:0,0 51,0 51,80 0,0"}
	scene, paint, err := (Scene{}).Apply(u)
	if err != nil || !paint || len(scene.Marks) != 1 {
		t.Fatal(err)
	}
	p := scene.Marks[0].Points
	if len(p) != 10 || p[2] != (Point{X: 10, Y: 20, Glyph: "\u265a", Color: "blue", Move: true}) ||
		p[3] != (Point{X: 30, Y: 40}) || p[4].Glyph != "\U0001f680" || !p[6].Fill || p[6].Glyph != "" {
		t.Fatal("mixed subpaths changed style or geometry", p)
	}
	if _, again, err := scene.Apply(u); err != nil || again {
		t.Fatal("duplicate symbol painted twice")
	}
	u.Square, u.Anchor = false, "Caption"
	if _, err := u.ResolveAnchor(Point{}, Point{X: 1000, Y: 1000}); err == nil {
		t.Fatal("accepted a symbol in an anchored path")
	}
}

func TestGlyphRejectsUntrustedData(t *testing.T) {
	invalid := []string{
		"blue!@265A:1,2 5,6", "blue@265A!:1,2 5,6", "@265A:1,2 5,6", "unknown@265A:1,2 5,6",
		"blue@265A:1,2", "blue@265A:1,2 1,3", "blue@265A:1,2 5,2", "blue@265A:5,6 1,2",
		"blue@265A:1,2 3,4 5,6", "blue@265A:1,2 3,4 1,2", "2,2 " + symbolBox, symbolBox + " | blue@265A:42,42",
	}
	for _, code := range []string{"", "265A@33", "265A+FE0F", "265A200D", "0x265A", "000265A", "-1", "zz", "20", "A", "7F", "D800", "FFFD", "110000", "0301", "200D", "FE0F", "0041", "4E2D", "0031", "002E", "\u265a"} {
		invalid = append(invalid, "red@"+code+":0,0 10,10")
	}
	for _, p := range invalid {
		for _, phase := range []string{"begin", "ready"} {
			if _, paint, err := (Scene{}).Apply(Update{ID: "g", Phase: phase, Tool: "pen", Path: p}); err == nil || paint {
				t.Fatalf("accepted %q during %s", p, phase)
			}
		}
	}
	for _, tool := range []string{"pen", "text"} {
		if _, paint, err := (Scene{}).Apply(Update{ID: "g", Phase: "ready", Tool: tool, Text: "x", Path: symbolBox}); err == nil || paint {
			t.Fatal("mixed text and symbol", tool)
		}
	}
}

func TestGlyphPreviewIsAtomic(t *testing.T) {
	s, _, err := (Scene{}).Apply(Update{ID: "g", Phase: "begin", Tool: "marker", Path: symbolBox})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []Update{
		{ID: "g", Seq: 1, Phase: "delta", Path: "50,60"},
		{ID: "g", Seq: 1, Phase: "delta", Path: symbolBox},
		{ID: "g", Seq: 1, Phase: "ready", Path: symbolBox + " 50,60"},
		{ID: "g", Seq: 1, Phase: "ready", Path: "blue@265B:10,20 30,40"},
		{ID: "g", Seq: 1, Phase: "ready", Path: "blue:10,20 30,40"},
	} {
		if next, paint, err := s.Apply(u); err == nil || paint || next.Preview != s.Preview {
			t.Fatal("invalid extension changed preview", u)
		}
	}
	paused, _, err := s.Apply(Update{ID: "g", Seq: 1, Phase: "pause"})
	if err != nil {
		t.Fatal(err)
	}
	if _, paint, err := paused.Apply(Update{ID: "g", Seq: 2, Phase: "resume", Path: "50,60"}); err == nil || paint {
		t.Fatal("resume extended the symbol")
	}
	delta, _, err := s.Apply(Update{ID: "g", Seq: 1, Phase: "delta", Path: "| " + symbolBox + " | 1,1 2,2"})
	if err != nil {
		t.Fatal(err)
	}
	final, paint, err := delta.Apply(Update{ID: "g", Seq: 2, Phase: "ready", Path: symbolBox + " | " + symbolBox + " | 1,1 2,2"})
	if err != nil || !paint || len(final.Marks) != 1 || len(final.Marks[0].Points) != 6 {
		t.Fatal("valid lifted suffix rejected", err)
	}
}

func TestGlyphVisibleSceneBudget(t *testing.T) {
	path := strings.Repeat(symbolBox+" | ", 127) + symbolBox
	full, _, err := (Scene{}).Apply(Update{ID: "g", Phase: "begin", Tool: "pen", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, paint, err := full.Apply(Update{ID: "g", Seq: 1, Phase: "delta", Path: "| " + symbolBox}); err == nil || paint {
		t.Fatal("oversize preview accepted")
	}
	full, _, err = full.Apply(Update{ID: "g", Seq: 1, Phase: "ready"})
	if err != nil {
		t.Fatal(err)
	}
	if _, paint, err := full.Apply(Update{ID: "extra", Phase: "ready", Tool: "pen", Path: symbolBox}); err == nil || paint {
		t.Fatal("symbol budget bypassed across strokes")
	}
	full, _, err = full.Apply(Update{ID: "line", Phase: "ready", Tool: "pen", Path: "5,6 8,9"})
	if err != nil {
		t.Fatal("ordinary ink blocked", err)
	}
	rev := Update{ID: "new", Phase: "begin", Tool: "pen", Path: path}
	if _, paint, err := full.Revise(rev, 1); err == nil || paint {
		t.Fatal("wrong layer credited for symbol budget")
	}
	preview, _, err := full.Revise(rev, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, paint, err := preview.Revise(Update{ID: "new", Seq: 1, Phase: "ready", Replace: true}, 0); err != nil || !paint {
		t.Fatal("valid replacement double counted the retired layer", err)
	}
}
