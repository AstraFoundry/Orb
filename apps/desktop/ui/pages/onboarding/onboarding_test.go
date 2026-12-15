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
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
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
			if s == Voice {
				for _, tab := range []struct {
					idx  int
					name string
				}{{0, "asr"}, {1, "tts"}, {2, "live"}} {
					p.voiceTab = tab.idx
					for i := 0; i < 4; i++ {
						store.Refresh()
						tt.Advance(200 * time.Millisecond)
						tt.Frame()
					}
					if dir != "" {
						savePNG(t, filepath.Join(dir, "onb-"+string(lang)+"-voice-"+tab.name+".png"), tt)
					}
				}
				// Verify provider connect subpage and Back returning to the list.
				p.voiceTab = 1
				p.tts.Provider = "dashscope"
				for i := 0; i < 4; i++ {
					store.Refresh()
					tt.Advance(200 * time.Millisecond)
					tt.Frame()
				}
				if dir != "" && lang == application.SimplifiedChinese {
					savePNG(t, filepath.Join(dir, "onb-"+string(lang)+"-voice-connect.png"), tt)
				}
				if err := tt.Click(store.Copy().Text("onb.back")); err != nil {
					t.Fatal(err)
				}
				if p.step != Voice || p.tts.Provider != "" {
					t.Fatalf("Back from speech provider left step=%d provider=%q", p.step, p.tts.Provider)
				}
				p.voiceTab = 0
			}
			for i := 0; i < 6; i++ {
				store.Refresh()
				tt.Advance(250 * time.Millisecond)
				tt.Frame()
			}
			if dir != "" && (lang == application.English || s == Welcome || s == Voice) {
				savePNG(t, filepath.Join(dir, "onb-"+string(lang)+"-"+itoa(int(s))+".png"), tt)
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

func savePNG(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, tt.Image())
	f.Close()
}

func TestKeyboardStartNeverEnablesMicrophone(t *testing.T) {
	for _, granted := range []bool{false, true} {
		o := preview.New(application.English, true)
		if granted {
			if err := o.RequestMicrophone(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if err := o.UseBrainSource("arion:deepseek"); err != nil {
			t.Fatal(err)
		}
		s := runtime.New(o)
		s.Dispatch = func(fn func()) { fn() }
		done := false
		p := New(s, func() { done = true })
		tt := ui.NewTesterWith(p.View, Width, Height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		for _, key := range []string{"onb.typing", "onb.back", "onb.typing", "onb.finish"} {
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if err := tt.Click(s.Copy().Text(copy.Key(key))); err != nil {
				t.Fatal(err)
			}
		}
		if !done || !o.Snapshot().Onboarded || o.Snapshot().Voice.Phase != domain.VoiceOff {
			t.Fatalf("typing changed microphone, granted=%v", granted)
		}
	}
}

type speechAttempt struct {
	application.Orb
	fail domain.ModelKind
	used []domain.ModelKind
}

func (o *speechAttempt) UseSpeechSource(kind domain.ModelKind, id string) error {
	o.used = append(o.used, kind)
	if o.fail == kind {
		return context.Canceled
	}
	return o.Orb.UseSpeechSource(kind, id)
}

func TestQuickVoiceConsentAndFailure(t *testing.T) {
	for _, failure := range []domain.ModelKind{"", domain.ModelKindASR, domain.ModelKindTTS} {
		o := &speechAttempt{Orb: preview.New(application.English, true), fail: failure}
		if err := o.UseBrainSource("arion:deepseek"); err != nil {
			t.Fatal(err)
		}
		s := runtime.New(o)
		queue := make(chan func(), 12)
		s.Dispatch = func(fn func()) { queue <- fn }
		p := New(s, nil)
		p.step = Thinking
		if _, ok := p.quickVoice(s); ok {
			t.Fatal("speech offered before permission")
		}
		if err := o.RequestMicrophone(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.Refresh()
		plan, ok := p.quickVoice(s)
		if !ok || plan.hear.ID != "shared:deepseek" || plan.read.ID != "local:macos-say" || o.Snapshot().Voice.Phase != domain.VoiceOff || len(o.used) > 0 {
			t.Fatal("wrong offer or early activation")
		}
		p.typing = true
		if _, ok := p.quickVoice(s); ok {
			t.Fatal("keyboard mode received a voice shortcut")
		}
		p.typing = false
		s.State.ASRSources = nil
		if _, ok := p.quickVoice(s); ok {
			t.Fatal("inferred speech from chat")
		}
		s.Refresh()
		p.startVoice(s, plan)
		p.startVoice(s, plan)
		for p.starting {
			select {
			case fn := <-queue:
				fn()
			case <-time.After(3 * time.Second):
				t.Fatal("voice setup never settled")
			}
		}
		st := o.Snapshot()
		want := 2
		if failure == domain.ModelKindTTS {
			want = 1
		}
		if len(o.used) != want || o.used[0] != domain.ModelKindTTS {
			t.Fatalf("selection order %v", o.used)
		}
		if failure != "" {
			if st.Onboarded || st.Voice.Phase != domain.VoiceOff || p.step != Voice || !p.setupFailed {
				t.Fatal("failed setup must return to the picker with the mic off")
			}
		} else if !st.Onboarded || st.Voice.Phase != domain.VoiceListening {
			t.Fatal("ready setup did not start listening")
		}
	}
}

func TestVoiceOfferPrefersInstalledRecognition(t *testing.T) {
	o := preview.New(application.English, false)
	s := runtime.New(o)
	p := New(s, nil)
	plan, ok := p.quickVoice(s)
	if !ok || plan.hear.Provider != "local" || plan.read.Provider != "local" {
		t.Fatal("expected on-device recognition and playback")
	}
	s.State.RealtimeSources = []domain.SpeechSource{{InUse: true, Provider: "cloud"}}
	if _, ok := p.quickVoice(s); ok {
		t.Fatal("live connection would bypass consent")
	}
	shared := domain.SpeechSource{ID: "shared:deepseek", Provider: "deepseek"}
	src := domain.SpeechSource{Provider: "deepseek", ID: "orb:deepseek", State: domain.SpeechModelReady, InUse: true}
	if !selected([]domain.SpeechSource{src}, shared) {
		t.Fatal("adopted speech source not recognized")
	}
	src.Provider = "other"
	if selected([]domain.SpeechSource{src}, shared) {
		t.Fatal("unexpected provider accepted")
	}
}
