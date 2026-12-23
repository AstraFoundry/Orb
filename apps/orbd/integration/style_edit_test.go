//go:build darwin && cgo

package integration

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"orb.local/core/application"
	"orb.local/core/ink"
)

func installedPaintCases() []scenario {
	var cases []scenario
	for _, audio := range []bool{false, true} {
		name, goal := "palette_text", "现在两方的棋子不太好分辨，帮我换一组更好区分的配色。"
		if audio {
			name, goal = "palette_voice", "嗯，两边的棋子颜色看着太像了。帮我把两边的颜色分得更清楚些。呃，那个，外面呢。"
		}
		cases = append(cases, scenario{name, application.SimplifiedChinese, audio, []turn{
			{"请在桌面画一个标准的国际象棋棋盘，暂时空着。", "create"},
			{"按开局摆满黑白双方的棋子。", "opening"},
			{goal, "pieces_contrast"},
			{"刚才改了什么颜色？只说一下，不要再动。", "pieces_still"},
			{"棋盘别动，白方的棋子改成蓝色，黑方的改成橙色。", "pieces_explicit"},
			{"现在双方各是什么颜色？只回答。", "pieces_still"},
		}})
	}
	return append(cases, paintTransferCases()...)
}

func TestInstalledStyleEditing(t *testing.T) { installedTrials(t, installedPaintCases()) }

// Compare the displayed geometry independently of the planner. The host
// replaces a stroke under a fresh transport ID on a successful edit.
func pieceGeometry(mark ink.Stroke) ink.Stroke {
	mark.Points = slices.Clone(mark.Points)
	mark.ID = ""
	for i, p := range mark.Points {
		if p.Glyph != "" {
			mark.Points[i].Color = ""
		}
	}
	return mark
}

func sidePaint(scene ink.Scene) ([2]string, error) {
	var colors [2]string
	var counts [2]int
	for _, s := range symbols(scene) {
		r := []rune(s.kind)[0]
		side := 0
		if r >= '♚' && r <= '♟' {
			side = 1
		} else if r < '♔' || r > '♙' {
			return colors, errors.New("unexpected symbol")
		}
		if !slices.Contains(ink.Colors(), s.color) || counts[side] > 0 && colors[side] != s.color {
			return colors, errors.New("missing or inconsistent paint")
		}
		counts[side]++
		colors[side] = s.color
	}
	if counts != [2]int{16, 16} || colors[0] == colors[1] {
		return colors, errors.New("expected two distinct groups of sixteen")
	}
	return colors, nil
}

func checkPiecePaint(effect string, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	if effect == "pieces_still" {
		return assess("still", before, after, frames, ops)
	}
	if len(before.Marks) != 2 || len(after.Marks) != 2 || !reflect.DeepEqual(before.Marks[0], after.Marks[0]) || !reflect.DeepEqual(pieceGeometry(before.Marks[1]), pieceGeometry(after.Marks[1])) {
		return errors.New("changed layout or background")
	}
	if err := checkPosition("opening", 1, "opening", before, after); err != nil {
		return err
	}
	now, err := sidePaint(after)
	if err != nil {
		return err
	}
	prev, _ := sidePaint(before)
	switch effect {
	case "pieces_contrast":
		if prev == now || prev == [2]string{now[1], now[0]} {
			return errors.New("no new pair of paints")
		}
	case "pieces_explicit":
		if now != [2]string{"blue", "orange"} {
			return errors.New("incorrect group paint")
		}
		if prev == now && len(frames) == 0 {
			return assess("still", before, after, frames, ops)
		}
	default:
		return errors.New("unknown paint goal")
	}
	return assess("opening", before, after, frames, ops)
}

func TestPiecePaintEvidence(t *testing.T) {
	position := func(light, dark string) ink.Scene {
		var board, items ink.Stroke
		for i := 0; i <= 8; i++ {
			board.Points = append(board.Points, ink.Point{X: i * 10, Y: i * 10})
		}
		for _, row := range []struct {
			y           int
			kind, color string
		}{{0, "♜♞♝♛♚♝♞♜", dark}, {1, "♟♟♟♟♟♟♟♟", dark}, {6, "♙♙♙♙♙♙♙♙", light}, {7, "♖♘♗♕♔♗♘♖", light}} {
			for i, p := range []rune(row.kind) {
				items.Points = append(items.Points, ink.Point{X: i*10 + 1, Y: row.y*10 + 1, Color: row.color, Glyph: string(p)}, ink.Point{X: i*10 + 9, Y: row.y*10 + 9})
			}
		}
		return ink.Scene{Marks: []ink.Stroke{board, items}}
	}
	orig := position("gray", "white")
	moved := position("red", "green")
	moved.Marks[1].Points[0].X++
	for _, tc := range []struct {
		scene ink.Scene
		ok    bool
	}{{orig, false}, {moved, false}, {position("white", "gray"), false}, {position("teal", "teal"), false}, {position("purple", "green"), true}, {position("pink", "white"), true}} {
		err := checkPiecePaint("pieces_contrast", orig, tc.scene, []ink.Scene{tc.scene}, []string{"ink_ready"})
		if (err == nil) != tc.ok {
			t.Fatalf("want %v, got %v", tc.ok, err)
		}
	}
	if err := checkPiecePaint("pieces_still", orig, orig, []ink.Scene{orig}, []string{"ink_ready"}); err == nil {
		t.Fatal("silent repaint")
	}
}
