package hud

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
)

type listener struct {
	application.Orb
	calls int
	on    bool
}

func (l *listener) Listen(on bool) { l.calls++; l.on = on }

func TestBottomVoiceSnapshot(t *testing.T) {
	typography.Register()
	probe := &listener{Orb: preview.New(application.SimplifiedChinese, false)}
	s := runtime.New(probe)
	s.State.Voice = domain.Voice{Phase: domain.VoiceHearing, Partial: "Show the changes"}
	opened := 0
	p := Page{Store: s, Open: func() { opened++ }}
	tt := ui.NewTester(p.View, Width, Height)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "hud-hearing.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click(s.Copy().Text(copy.ControlMute)); err != nil || opened != 0 || probe.calls != 1 || probe.on {
		t.Fatalf("Orb click: %v open=%d calls=%d", err, opened, probe.calls)
	}
	if err := tt.Click(s.Copy().Text(copy.MenuOpen)); err != nil || opened != 1 || probe.calls != 1 {
		t.Fatalf("caption click: %v open=%d calls=%d", err, opened, probe.calls)
	}
}
