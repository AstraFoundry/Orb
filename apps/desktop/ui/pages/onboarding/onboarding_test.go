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
			if s == Thinking && lang == application.English {
				// Arion's DeepSeek is offered; Use thinks with it.
				tt.Frame()
				if err := tt.Click(store.Copy().Text("brain.use")); err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 4; i++ {
					tt.Advance(100 * time.Millisecond)
					tt.Frame()
				}
				if !thinking(&runtime.Store{State: store.Orb.Snapshot()}) {
					t.Fatalf("no model in use: %+v", store.Orb.Snapshot().BrainSources)
				}
				// A provider's page asks for its key.
				p.brain.Provider = "openai"
			}
			if s == Hearing && lang == application.English {
				// The download starts from the step; the preview reuses Arion's model.
				tt.Frame()
				if err := tt.Click(store.Copy().Format("onb.hear.download", bytesText(store.State.SpeechModel.SizeBytes))); err != nil {
					t.Fatal(err)
				}
				if m := store.Orb.Snapshot().SpeechModel; m.State != "ready" || m.From != "arion" {
					t.Fatalf("speech model after download: %+v", m)
				}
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
