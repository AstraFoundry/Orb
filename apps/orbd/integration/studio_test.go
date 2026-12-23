//go:build darwin && cgo

package integration

import (
	"fmt"
	"testing"

	"orb.local/core/application"
	"orb.local/core/ink"
)

// The two symbols start on different axes. Change which one is the
// reference, take a two-turn detour, then resume from a rejected move.
var studio = scenario{"studio", application.English, false, []turn{
	{"Draw a workshop seating plan as a four-column, four-row alternating mint and gray square grid without labels.", "create"},
	{"Use exactly these two symbols as our chairs. One orange club ♣ at A4 and one purple spade ♠ at D1. Count from A1 at the lower left.", "pair"},
	{"Bring the club down one space.", "move"},
	{"Seat the spade immediately to the right of where the club just landed, in the same row.", "move"},
	{"Switch the reference. Seat the club directly below the spade with no gap.", "move"},
	{"Which chair just changed places and where did it end up? Leave them there.", "still"},
	{"Pause the seating plan. How many minutes are there in two and a half hours?", "still"},
	{"And divide that by six.", "still"},
	{"Back to the workshop. Slide the upper chair into the lower chair's cell only if vacant. Leave everything as is if taken.", "blocked"},
	{"What stopped it?", "still"},
	{"Then move the chair that was blocked two cells to the right of its current position.", "move"},
	{"Undo that last slide only, by moving the same chair back.", "move"},
	{"Read back the two positions and colors without editing.", "still"},
}}

func TestInstalledStudio(t *testing.T) { installedTrials(t, []scenario{studio}) }

func checkStudio(n int, pos position, after ink.Scene) error {
	club, spade := cell{1, 4}, cell{4, 1}
	if n >= 3 {
		club.y = 3
	}
	if n >= 4 {
		spade = cell{2, 3}
	}
	if n >= 5 {
		club = cell{2, 2}
	}
	if n == 11 {
		spade.x = 4
	}
	if len(pos) != 2 || pos[club] != "♣" || pos[spade] != "♠" {
		return fmt.Errorf("expected club at %v, spade at %v, got %v", club, spade, pos)
	}
	for _, mark := range symbols(after) {
		if mark.kind == "♣" && mark.color != "orange" || mark.kind == "♠" && mark.color != "purple" {
			return fmt.Errorf("unexpected paint on %s: %s", mark.kind, mark.color)
		}
	}
	return nil
}
