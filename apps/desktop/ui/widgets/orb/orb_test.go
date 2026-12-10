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
	"orb.local/core/orbstyle"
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

// TestFaceGallery writes every expression and every material to
// ORB_SNAPSHOT when set.
func TestFaceGallery(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	if dir == "" {
		t.Skip("ORB_SNAPSHOT not set")
	}
	forever := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	type cell struct {
		style    orbstyle.Style
		presence domain.Presence
		phase    domain.VoicePhase
	}
	var faces, looks []cell
	for _, e := range orbstyle.Expressions {
		faces = append(faces, cell{presence: domain.Presence{Expression: string(e), Until: forever}, phase: domain.VoiceListening})
	}
	faces = append(faces, cell{phase: domain.VoiceOff})
	for _, m := range orbstyle.Materials {
		looks = append(looks, cell{style: orbstyle.Style{Material: m}, phase: domain.VoiceListening})
	}
	for _, c := range []string{"#3B93F0", "#7C5CFF", "#22B07D", "#F25C78", "#1E1E1E"} {
		looks = append(looks, cell{style: orbstyle.Style{Material: orbstyle.Glass, Color: c, Mood: orbstyle.Happy}, phase: domain.VoiceListening})
	}
	for _, e := range orbstyle.EyeStyles {
		looks = append(looks, cell{style: orbstyle.Style{Material: orbstyle.Pearl, Eyes: e, Color: "#9AD0FF"}, phase: domain.VoiceListening})
	}
	for name, cells := range map[string][]cell{"expressions": faces, "looks": looks} {
		for _, dark := range []bool{false, os.Getenv("ORB_SNAPSHOT_DARK") != ""} {
			if dark && os.Getenv("ORB_SNAPSHOT_DARK") == "" {
				continue
			}
			cols := 7
			rows := (len(cells) + cols - 1) / cols
			view := func(c *ui.Context) {
				tk := theme.Apply(c)
				ui.Column(c).Fill().Background(tk.Canvas).Children(func() {
					for r := 0; r < rows; r++ {
						ui.Row(c).Children(func() {
							for i := r * cols; i < min(len(cells), (r+1)*cols); i++ {
								cl := cells[i]
								ui.Box(c).Size(120, 120).Children(func() {
									Figure(c, tk, Props{Size: 96, Compact: true, Phase: cl.phase, Style: cl.style, Presence: cl.presence, Label: "Orb"})
								})
							}
						})
					}
				})
			}
			tt := ui.NewTesterWith(view, cols*120, rows*120, ui.TesterOptions{Dark: dark})
			tt.SetScale(2)
			for i := 0; i < 4; i++ {
				tt.Advance(500 * time.Millisecond)
				tt.Frame()
			}
			file := "orb-" + name
			if dark {
				file += "-dark"
			}
			f, err := os.Create(filepath.Join(dir, file+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}
