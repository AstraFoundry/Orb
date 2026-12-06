package onboarding

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
)

// TestFlow walks the steps; with ORB_SNAPSHOT set it writes each one.
func init() { typography.Register() }

func TestFlow(t *testing.T) {
	dir := os.Getenv("ORB_SNAPSHOT")
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		orb := preview.New(lang, true)
		orb.Static = true
		store := runtime.New(orb)
		store.Dispatch = func(fn func()) {}
		done := false
		p := New(store, func() { done = true })
		tt := ui.NewTester(p.View, Width, Height)
		if os.Getenv("ORB_SNAPSHOT_2X") == "1" {
			tt.SetScale(2)
		}
		for s := Welcome; s < steps; s++ {
			p.step = s
			if s == Microphone {
				_ = orb.RequestMicrophone(context.Background())
			}
			for i := 0; i < 6; i++ {
				store.Refresh()
				tt.Advance(250 * time.Millisecond)
				tt.Frame()
			}
			if dir != "" && (lang == application.English || s == Welcome) {
				name := filepath.Join(dir, "onb-"+string(lang)+"-"+itoa(int(s))+".png")
				f, err := os.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				_ = png.Encode(f, tt.Image())
				f.Close()
			}
		}
		if err := tt.Click(store.Copy().Text("onb.finish")); err != nil {
			t.Fatal(err)
		}
		if !done || !store.Orb.Snapshot().Onboarded {
			t.Fatal("finishing did not complete onboarding")
		}
	}
}
