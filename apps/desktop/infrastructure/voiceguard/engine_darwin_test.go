package voiceguard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
)

// Exercise real Silero, CAM++ and bilingual KWS without opening a microphone.
func TestLocalVoiceProtection(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 for model downloads and macOS say")
	}
	dir := t.TempDir()
	var input []float32
	g := New(dir, func() application.AudioDuplex { return &clipMic{pcm: input} })
	defer g.Close()
	clip := func(voice, text string) []float32 {
		file := filepath.Join(t.TempDir(), "sample.aiff")
		if err := exec.Command("say", "-v", voice, "-o", file, text).Run(); err != nil {
			t.Fatal(err)
		}
		pcm, r, err := audio.Decode(file)
		if err != nil {
			t.Fatal(err)
		}
		return audio.Resample(pcm, r, rate)
	}
	input = clip("Samantha", "My everyday speaking voice sounds like this. Let us work together on something exciting today. I would like to plan the next few weeks.")
	g.Record()
	waitSaved(t, g)
	if st := g.Status(); len(st.Profiles) != 1 || !st.Restricted {
		t.Fatalf("enrollment: %+v", st)
	}
	// Cancelling an empty recording must leave the trusted list intact.
	input = nil
	changed := make(chan struct{}, 1)
	g.OnChange(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	g.Record()
	deadline := time.After(time.Minute)
	for !g.Status().Recording {
		select {
		case <-changed:
			if st := g.Status(); st.Problem != "" {
				t.Fatalf("enrollment failed before cancellation: %+v", st)
			}
		case <-deadline:
			t.Fatalf("recording did not start: %+v", g.Status())
		}
	}
	g.OnChange(nil)
	if _, err := g.Open(nil); err == nil {
		t.Fatal("conversation captured enrollment audio")
	}
	g.Cancel()
	waitSaved(t, g)
	if len(g.Status().Profiles) != 1 {
		t.Fatal("cancel saved a voiceprint")
	}

	input = clip("Daniel", "Every day I try to learn something new. Tomorrow I will read a book about the history of the city where I live.")
	g.Record()
	waitSaved(t, g)
	if len(g.Status().Profiles) != 2 {
		t.Fatal("second recording replaced the first")
	}
	g.Trust(2, false)
	g.RequireWake(true)
	waitSaved(t, g)
	g.Close()
	g = New(dir, nil)
	defer g.Close()
	waitSaved(t, g)
	if st := g.Status(); !st.Wake || !st.Restricted || len(st.Profiles) != 2 || st.Profiles[1].Trusted {
		t.Fatalf("restored %+v", st)
	}
	heard := false
	s, err := g.Open(func(p []float32) {
		for _, x := range p {
			if x != 0 {
				heard = true
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Finish()
	for _, tc := range []struct {
		voice, text string
		want, armed bool
	}{
		{"Daniel", "Hey Orbit, what time is it now?", false, false},
		{"Samantha", "My everyday speaking voice sounds like this.", false, false},
		{"Samantha", "Hey Orbit, what time is it now?", true, false},
		{"Samantha", "Hey Orbit", false, true},
		{"Samantha", "My everyday speaking voice sounds like this.", true, false},
		{"Tingting", "你好小欧，请告诉我今天下午的天气怎么样。", true, false},
	} {
		if tc.voice == "Tingting" {
			g.RequireTrusted(false)
			waitSaved(t, g)
		}
		heard = false
		pcm := append(make([]float32, rate/2), clip(tc.voice, tc.text)...)
		pcm = append(pcm, make([]float32, 3*rate)...)
		for len(pcm) >= frame {
			s.Feed(pcm[:frame])
			pcm = pcm[frame:]
		}
		if heard != tc.want || g.Status().Awakened != tc.armed {
			t.Errorf("%s want heard=%t armed=%t, got heard=%t status=%+v", tc.voice, tc.want, tc.armed, heard, g.Status())
		}
	}
}

type clipMic struct {
	application.AudioDuplex
	pcm []float32
}

func (m *clipMic) Start(ctx context.Context, feed func([]float32)) error {
	go func() {
		for len(m.pcm) >= frame && ctx.Err() == nil {
			feed(m.pcm[:frame])
			m.pcm = m.pcm[frame:]
		}
	}()
	return nil
}

func (m *clipMic) Stop() error { return nil }
