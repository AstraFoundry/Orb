package icons

import (
	"image/png"
	"os"
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMarksRender draws every agent mark; with ORB_SNAPSHOT set it writes a sheet.
func TestMarksRender(t *testing.T) {
	var ids []string
	for id := range marks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	view := func(c *ui.Context) {
		ui.Row(c).Fill().Gap(16).Padding(16).Background(ui.RGB(250, 248, 245)).Children(func() {
			for _, id := range ids {
				m := marks[id]
				ui.Box(c.Key(id)).Size(48, 48).Radius(24).Center().Background(ui.RGB(255, 255, 255)).Children(func() {
					m.Element(c, 26, ui.RGB(20, 17, 15))
				})
			}
		})
	}
	tt := ui.NewTester(view, 16+64*len(ids), 80)
	tt.SetScale(2)
	tt.Frame()
	if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
		f, _ := os.Create(dir + "/agent-marks.png")
		_ = png.Encode(f, tt.Image())
		f.Close()
	}
}
