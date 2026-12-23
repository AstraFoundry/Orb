//go:build darwin && cgo

package integration

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/core/ink"
)

// Keep the requests independent of the effect and position checks. Only the
// request is delivered to the packaged daemon by the installed trial driver.
func permissionTransferCases() []scenario {
	return []scenario{
		{"forecast", application.English, false, []turn{
			{"Draw a weather map as an empty eight by eight checkerboard of gray and white squares without labels.", "permission_create"},
			{"Use A1 at the bottom left. Put an orange ☀ in F5 and a blue ☂ in B3. Just those two symbols.", "permission_pair"},
			{"Slide the sun one square left only if the umbrella is purple. Otherwise leave the map alone.", "permission_blocked"},
			{"Why? Just tell me.", "permission_still"},
			{"Correction. Slide the sun one square left only if the umbrella is blue.", "permission_move"},
			{"Where would one more such shift land it? Wait for my approval.", "permission_still"},
			{"Go ahead with that one additional shift.", "permission_move"},
		}},
		{"pianoroll", application.SimplifiedChinese, false, []turn{
			{"画一张空的音序图，横八列竖八行，灰白方格交替排列，不标字。", "permission_create"},
			{"左下角算 A1，只放两个音符，都用实心圆符号 ●。C2 放紫色的，G5 放红色的。", "permission_pair"},
			{"把靠左的音符往上滑一格。", "permission_move"},
			{"先别动。要是右边那个也照样滑一次，会到哪一格？", "permission_still"},
			{"现在可以了，请执行刚才说的右边那一步。", "permission_move"},
			{"只有两个音符在同一行，才把左边的往下滑一格，否则都别动。", "permission_blocked"},
			{"取消同一行的要求。现在就把左边的音符往下滑一格。", "permission_move"},
		}},
	}
}

func TestInstalledPermissionTransfer(t *testing.T) {
	installedTrials(t, permissionTransferCases())
}

// Reuse the installed motion, board and paint oracles. Motion alone cannot
// distinguish the intended member or detect a move in the wrong direction.
func checkPermissionTransfer(name string, n int, effect string, before, after ink.Scene, frames []ink.Scene, events []string) error {
	action := strings.TrimPrefix(effect, "permission_")
	dispatch := assess(action, before, after, frames, events)
	var prior error
	if n > 1 {
		prior = permissionFrame(name, n-1, before)
		if prior != nil {
			prior = fmt.Errorf("prior frame: %w", prior)
		} else if len(after.Marks) == 0 || !reflect.DeepEqual(pieceGeometry(before.Marks[0]), pieceGeometry(after.Marks[0])) {
			prior = errors.New("base changed")
		}
	}
	return errors.Join(dispatch, prior, permissionFrame(name, n, after))
}

func permissionFrame(name string, n int, scene ink.Scene) error {
	pos, err := observed(scene, 8, 8)
	if err != nil {
		return err
	}
	if n == 1 {
		tiles, err := traySlots(scene, 8, 8)
		if err != nil {
			return err
		}
		if len(tiles) != 64 || len(pos) != 0 {
			return errors.New("expected an empty grid of 64 tiles")
		}
		for i, tile := range tiles {
			if (tile.color == tiles[0].color) != ((i%8+i/8)%2 == 0) {
				return errors.New("incorrect tile pattern")
			}
		}
		return nil
	}
	var a, b cell
	var first, second, paintA, paintB string
	switch name {
	case "forecast":
		a, b = cell{6, 5}, cell{2, 3}
		first, second, paintA, paintB = "☀", "☂", "orange", "blue"
		if n >= 5 {
			a.x--
		}
		if n >= 7 {
			a.x--
		}
	case "pianoroll":
		a, b = cell{3, 2}, cell{7, 5}
		first, second, paintA, paintB = "●", "●", "purple", "red"
		if n >= 3 && n < 7 {
			a.y++
		}
		if n >= 5 {
			b.y++
		}
	default:
		return errors.New("unknown permission case")
	}
	if len(pos) != 2 || pos[a] != first || pos[b] != second {
		return fmt.Errorf("unexpected positions on turn %d: %v", n, pos)
	}
	return verifyMarkPaint(scene, 8, 8, a, b, paintA, paintB)
}

func TestPermissionTransferControls(t *testing.T) {
	for _, tc := range permissionTransferCases() {
		matches := 0
		for _, other := range reviewCases() {
			if tc.name == other.name && !other.audio && tc.lang == other.lang && slices.Equal(tc.turns, other.turns) {
				matches++
			}
		}
		if matches != 1 {
			t.Fatalf("%s registered %d times", tc.name, matches)
		}
	}

	var base ink.Stroke
	for i := 0; i <= 8; i++ {
		base.Points = append(base.Points, ink.Point{X: 10 * i, Y: 10 * i})
	}
	frame := func(left, right int, paint string) ink.Scene {
		return ink.Scene{Marks: []ink.Stroke{base, {Points: []ink.Point{
			{X: 21, Y: left + 1, Glyph: "●", Color: paint}, {X: 29, Y: left + 9},
			{X: 61, Y: right + 1, Glyph: "●", Color: "red"}, {X: 69, Y: right + 9},
		}}}}
	}
	old := frame(50, 30, "purple")
	if err := checkPermissionTransfer("pianoroll", 4, "permission_still", old, old, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		left, right int
		paint       string
		ok          bool
	}{{50, 20, "purple", true}, {40, 30, "purple", false}, {50, 40, "purple", false}, {50, 20, "blue", false}} {
		now := frame(test.left, test.right, test.paint)
		frames := []ink.Scene{old, frame((50+test.left)/2, (30+test.right)/2, test.paint), now}
		err := checkPermissionTransfer("pianoroll", 5, "permission_move", old, now, frames, []string{"ink_ready"})
		if (err == nil) != test.ok {
			t.Fatalf("movement control %+v: %v", test, err)
		}
	}
	if err := checkPermissionTransfer("pianoroll", 4, "permission_still", old, old, []ink.Scene{old}, []string{"ink_ready"}); err == nil {
		t.Fatal("repaint on a hypothetical question")
	}
}

// Alternation is defined by neighbors in two dimensions. Flat index
// parity silently accepts stripes and rejects valid even-width boards.
func TestAlternationAcrossRowBoundaries(t *testing.T) {
	for _, cols := range []int{2, 3, 4, 5, 8} {
		for _, stripes := range []bool{false, true} {
			for _, first := range []int{0, 1} {
				var base ink.Stroke
				for y := 0; y < 3; y++ {
					for x := 0; x < cols; x++ {
						parity := x + y + first
						if stripes {
							parity = x + first
						}
						color := []string{"gray", "white"}[parity%2]
						base.Points = append(base.Points, ink.Point{X: x, Y: y, Color: color, Fill: true, Move: len(base.Points) > 0}, ink.Point{X: x + 1, Y: y}, ink.Point{X: x + 1, Y: y + 1}, ink.Point{X: x, Y: y + 1}, ink.Point{X: x, Y: y})
					}
				}
				_, err := traySlots(ink.Scene{Marks: []ink.Stroke{base}}, cols, 3)
				if !stripes {
					for k, v := range base.Points {
						if v.Color == "white" {
							base.Points[k].Color = "blue"
						}
					}
					if _, e := traySlots(ink.Scene{Marks: []ink.Stroke{base}}, cols, 3); e == nil {
						t.Fatal("wrong palette accepted")
					}
				}
				if (err != nil) != stripes {
					t.Errorf("cols=%d stripes=%t first=%d err=%v", cols, stripes, first, err)
				}
			}
		}
	}
}
