//go:build darwin && cgo

package integration

import (
	"fmt"
	"orb.local/core/application"
	"orb.local/core/ink"
	"testing"
)

// Fresh transfer cases after the actor was built. Reverse the second
// direction and vary whether paint or glyph distinguishes the actors.
func counterMotionCases() []scenario {
	var cases []scenario
	for _, v := range []struct{ name, symbol string }{{"tidal", "●"}, {"twin", "▲"}} {
		cases = append(cases, scenario{v.name, application.English, false, []turn{
			{"Draw a blank four by four checkerboard in gray and white. No labels.", "create"},
			{"Set two tide gauges on it. A red ▲ at A1 and a blue " + v.symbol + " at D4. A1 is the lower left. Only those two.", "pair"},
			{"One tick for red moves it one column right. One tick for blue moves it one column left. Give red one tick now.", "move"},
			{"Read the last tick back to me without moving anything.", "still"},
			{"Advance that same gauge one more tick.", "move"},
			{"Pause. How many hours in two days? Only the number.", "still"},
			{"Resume with one tick for blue.", "move"},
			{"Give the same one another tick.", "move"},
			{"Do not move either. Describe their current locations.", "still"},
			{"Move the red one to the square immediately below the blue one, in the same column.", "move"},
			{"Move blue onto red only if the target is vacant. Keep both gauges.", "blocked"},
			{"Why didn't that happen?", "still"},
		}})
	}
	return cases
}

func TestInstalledCounterMotion(t *testing.T) { installedTrials(t, counterMotionCases()) }

func checkGauge(name string, n int, after ink.Scene) error {
	red, blue := cell{1, 1}, cell{4, 4}
	if n >= 3 {
		red.x++
	}
	if n >= 5 {
		red.x++
	}
	if n >= 7 {
		blue.x--
	}
	if n >= 8 {
		blue.x--
	}
	if n >= 10 {
		red = cell{2, 3}
	}
	sym := "●"
	if name == "twin" {
		sym = "▲"
	}
	pos, err := observed(after, 4, 4)
	if err != nil {
		return err
	}
	if len(pos) != 2 || pos[red] != "▲" || pos[blue] != sym {
		return fmt.Errorf("want %v and %v, got %v", red, blue, pos)
	}

	return verifyMarkPaint(after, 4, 4, red, blue, "red", "blue")
}
