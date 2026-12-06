package orb

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/theme"
)

func speech() application.Levels {
	var m application.Meter
	m.Level = 0.55
	for i := range m.Bands {
		m.Bands[i] = float32(0.6 * math.Abs(math.Sin(float64(i)*0.7)))
	}
	return application.Levels{Mic: m, Speaker: m}
}

// TestFigureSnapshots writes the Orb in its phases to ORB_SNAPSHOT when set.
func TestFigureSnapshots(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	if dir == "" {
		t.Skip("ORB_SNAPSHOT not set")
	}
	moons := []Moon{{Key: "a", Working: true}, {Key: "b", Waiting: true}, {Key: "c", Done: true}}
	for _, tc := range []struct {
		name  string
		phase domain.VoicePhase
		dark  bool
	}{{"off", domain.VoiceOff, false}, {"listening", domain.VoiceListening, false}, {"speaking", domain.VoiceSpeaking, false}, {"speaking-dark", domain.VoiceSpeaking, true}} {
		view := func(c *ui.Context) {
			tk := theme.Apply(c)
			ui.Column(c).Fill().Center().Background(tk.Canvas).Children(func() {
				Figure(c, tk, Props{Size: 180, Phase: tc.phase, Levels: speech, Moons: moons, Label: "Orb"})
			})
		}
		tt := ui.NewTesterWith(view, 480, 360, ui.TesterOptions{Dark: tc.dark})
		tt.SetScale(2)
		for i := 0; i < 30; i++ {
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
		f, err := os.Create(filepath.Join(dir, "orb-"+tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
