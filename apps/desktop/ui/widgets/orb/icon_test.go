package orb

import (
	"image/png"
	"os"
	"testing"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/theme"
)

// TestAppIcon renders Orb's app icon to ORB_ICON when set: the awake Orb on
// the always-dark substrate, in a macOS squircle with its margin.
func TestAppIcon(t *testing.T) {
	out := os.Getenv("ORB_ICON")
	if out == "" {
		t.Skip("ORB_ICON not set")
	}
	view := func(c *ui.Context) {
		theme.Apply(c)
		ui.Column(c).Fill().Center().Background(ui.Transparent).Children(func() {
			tile := ui.Column(c).Size(824, 824).Radius(185).Center().Background(sunbeam.SubstrateSurface)
			tile.Shadow(0, 10, 24, 0, ui.RGBA(0, 0, 0, 0.35))
			tile.Children(func() {
				sunbeam.Scheme(c, true, func() {
					tk := theme.Resolve(c)
					Figure(c, tk, Props{Size: 500, Compact: true, Phase: domain.VoiceListening, Label: "Orb"})
				})
			})
		})
	}
	tt := ui.NewTester(view, 1024, 1024)
	tt.Frame()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
