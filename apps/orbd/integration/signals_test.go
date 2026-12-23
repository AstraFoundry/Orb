//go:build darwin && cgo

package integration

import (
	"fmt"
	"testing"

	"orb.local/core/application"
	"orb.local/core/ink"
)

// Both items use exactly the same glyph. A position-only assertion could
// accept exchanging two beacons or painting a replacement at the target.
var signals = scenario{"signals", application.English, false, []turn{
	{"Draw an unlabelled 5-column by 3-row grid in alternating gray and mint as a festival site map.", "create"},
	{"Install two beacons on the map, using exactly the same filled square ■ for both. A red ■ at B1 and a blue ■ at D3. A1 is bottom left.", "pair"},
	{"Slide the blue one down one cell.", "move"},
	{"Put the other one exactly one square to its left on that same row.", "move"},
	{"Where did each finish? Only describe them.", "still"},
	{"Take a break from the map. How many hours are in two days?", "still"},
	{"And one quarter of that?", "still"},
	{"Resume the festival map. Send the red beacon to the bottom left corner.", "move"},
	{"Send the blue one to the same spot only if it's free. Leave both undisturbed if occupied.", "blocked"},
	{"Why?", "still"},
	{"Use the bottom right corner for it instead.", "move"},
	{"Now read back both colors and positions without editing.", "still"},
}}

func TestInstalledSignals(t *testing.T) { installedTrials(t, []scenario{signals}) }

func checkSignals(n int, after ink.Scene) error {
	red, blue := cell{2, 1}, cell{4, 3}
	if n >= 3 {
		blue.y = 2
	}
	if n >= 4 {
		red = cell{3, 2}
	}
	if n >= 8 {
		red = cell{1, 1}
	}
	if n >= 11 {
		blue = cell{5, 1}
	}
	if len(symbols(after)) != 2 {
		return fmt.Errorf("wrong number of beacons")
	}
	for _, mark := range after.Marks {
		for i, p := range mark.Points {
			if p.Glyph == "" {
				continue
			}
			if p.Glyph != "■" || i+1 >= len(mark.Points) {
				return fmt.Errorf("wrong symbol %q", p.Glyph)
			}
			isolated := ink.Scene{Marks: []ink.Stroke{after.Marks[0], {Points: mark.Points[i : i+2], Square: mark.Square}}}
			observed, err := observed(isolated, 5, 3)
			if err != nil {
				return err
			}
			if !(p.Color == "red" && observed[red] == "■" || p.Color == "blue" && observed[blue] == "■") {
				return fmt.Errorf("wrong beacon at %v, color %s", observed, p.Color)
			}
		}
	}
	return nil
}
