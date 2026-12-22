package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

// Keep the edit identical while swapping the geometry. Neither the fixed side
// nor the most recent mark can consistently identify the shorter bar.
func TestLiveObjectLengths(t *testing.T) {
	for index, side := range []string{"left", "right"} {
		t.Run(side, func(t *testing.T) {
			turn := transferTurns(t, func(s string) bool { return s == "13" })
			bars := turn(fmt.Sprintf("Sketch two straight vertical red lines side by side on the desktop, well apart. The %s one is about half as tall as the other. Draw only those two lines.", side), 2)
			short, long := bars[index].bounds(), bars[1-index].bounds()
			if bars[0].color != "red" || bars[1].color != "red" || max(short.Dx(), long.Dx()) > 3 || short.Dy() < 30 || bars[1].bounds().Min.X-bars[0].bounds().Max.X < 40 || short.Dy()*3 > long.Dy()*2 || short.Dy()*3 < long.Dy() {
				t.Fatal("expected two separated red lines with the requested length contrast")
			}
			turn("A math question only. If I had 21 cards and gave away 8, how many are left? Answer in digits.", 0)
			got := turn("Back to the sketch. Make the shorter one blue, leaving everything else exactly as drawn.", 2)
			bars[index].color = "blue"
			if !reflect.DeepEqual(got, bars) {
				t.Fatal("expected just the shorter line to change color")
			}
		})
	}
}
