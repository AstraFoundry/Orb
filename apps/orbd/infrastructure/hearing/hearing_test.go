package hearing

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/asr"
)

func TestCheckStates(t *testing.T) {
	missing := &Ear{ModelState: func() domain.SpeechModel {
		return domain.SpeechModel{State: domain.SpeechModelMissing}
	}}
	if got := missing.Check(context.Background()); got.State != application.NotReady || got.Detail != "" {
		t.Fatalf("%+v", got)
	}
	down := &Ear{ModelState: func() domain.SpeechModel {
		return domain.SpeechModel{State: domain.SpeechModelDownloading, Done: 1, Total: 4}
	}}
	if got := down.Check(context.Background()); got.State != application.Preparing || got.Progress < 0.24 || got.Progress > 0.26 {
		t.Fatalf("%+v", got)
	}
	ready := &Ear{
		ModelState: func() domain.SpeechModel { return domain.SpeechModel{State: domain.SpeechModelReady} },
		Locate:     func() string { return "" },
		CheckVAD:   func() error { return nil },
	}
	if got := ready.Check(context.Background()); got.State != application.NotReady || got.Detail != "" {
		t.Fatalf("%+v", got)
	}
	ready.Locate = func() string { return "/bin/echo" }
	if got := ready.Check(context.Background()); got.State != application.Ready || got.Detail != "Qwen3-ASR 1.7B · on device" {
		t.Fatalf("%+v", got)
	}
	ready.CheckVAD = func() error { return errors.New("missing") }
	if got := ready.Check(context.Background()); got.State != application.NotReady || got.Detail != "Silero VAD missing" {
		t.Fatalf("%+v", got)
	}
}

func TestPreviewsFinalAndHotwords(t *testing.T) {
	dec := &fakeDecoder{text: func(draft string) string {
		if draft == "" {
			return "preview"
		}
		return "final answer."
	}}
	var terms []string
	ear := &Ear{
		decoder:     dec,
		newActivity: func() activity { return &levelVAD{} },
		Terms: func() []string {
			return []string{"Cursor", "Orb", "agent", "Feed", "deepseek-flash"}
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := ear.Open(ctx, application.English)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	feed(st, sampleRate+sampleRate/5, 0.2)
	partial := waitKind(t, st, application.SpeechPartial)
	if partial != "preview" {
		t.Fatalf("partial %q", partial)
	}
	feed(st, sampleRate, 0)
	final := waitKind(t, st, application.SpeechFinal)
	if final != "final answer." {
		t.Fatalf("final %q", final)
	}
	dec.mu.Lock()
	defer dec.mu.Unlock()
	if len(dec.drafts) == 0 || dec.drafts[len(dec.drafts)-1] != "preview" {
		t.Fatalf("drafts %v", dec.drafts)
	}
	terms = dec.prompts[0]
	if len(terms) != 5 || terms[0] != "Cursor" || terms[4] != "deepseek-flash" {
		t.Fatalf("prompt %v", terms)
	}
}

func TestFixedHotwordsWhenNoneGiven(t *testing.T) {
	dec := &fakeDecoder{text: func(string) string { return "hello." }}
	ear := &Ear{decoder: dec, newActivity: func() activity { return &levelVAD{} }}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := ear.Open(ctx, application.English)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	feed(st, sampleRate+800, 0.2)
	feed(st, sampleRate, 0)
	if got := waitKind(t, st, application.SpeechFinal); got == "" {
		t.Fatal("no final")
	}
	dec.mu.Lock()
	defer dec.mu.Unlock()
	if len(dec.prompts) == 0 {
		t.Fatal("no decode")
	}
	got := dec.prompts[0]
	want := asr.Hotwords(nil, "")
	if len(got) != len(want) {
		t.Fatalf("prompt %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("prompt %v", got)
		}
	}
}

type levelVAD struct{ speech bool }

func (v *levelVAD) Accept(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	var energy float64
	for _, sample := range pcm {
		energy += float64(sample) * float64(sample)
	}
	v.speech = math.Sqrt(energy/float64(len(pcm))) >= 0.02
}
func (v *levelVAD) Speech() bool { return v.speech }
func (v *levelVAD) Reset()       { v.speech = false }
func (v *levelVAD) Close()       {}

type fakeDecoder struct {
	mu      sync.Mutex
	prompts [][]string
	drafts  []string
	text    func(draft string) string
}

func (f *fakeDecoder) Decode(_ context.Context, _ []float32, draft string, hotwords []string) (string, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, append([]string(nil), hotwords...))
	f.drafts = append(f.drafts, draft)
	text := f.text
	f.mu.Unlock()
	if text == nil {
		return "hello", nil
	}
	return text(draft), nil
}

func feed(st application.HearingStream, n int, amp float32) {
	buf := make([]float32, n)
	for i := range buf {
		buf[i] = amp
	}
	const frame = 320
	for off := 0; off < len(buf); off += frame {
		end := off + frame
		if end > len(buf) {
			end = len(buf)
		}
		st.Feed(buf[off:end])
	}
}

func waitKind(t *testing.T, st application.HearingStream, kind application.HearingEventKind) string {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-st.Events():
			if !ok {
				t.Fatal("stream closed")
			}
			if ev.Kind == kind {
				return ev.Text
			}
		case <-deadline:
			t.Fatalf("no %v", kind)
		}
	}
}

func TestForegroundBeforeDecode(t *testing.T) {
	vad := &forcedVAD{}
	s := &stream{vad: vad}
	frame := make([]float32, sampleRate/50)
	push := func(level float32, speech bool, count int) {
		t.Helper()
		vad.speech = speech
		for range count {
			for i := range frame {
				frame[i] = level
			}
			ev, job, done := s.consume(frame)
			if len(ev) > 0 || job != nil || done {
				t.Fatalf("unexpected activity: %v, preview=%t, finished=%t", ev, job != nil, done)
			}
		}
	}
	push(0.003, false, 250)
	push(0.004, true, 60)
	if len(s.tail) > sampleRate/2 {
		t.Fatal("unbounded idle audio")
	}
	push(0.04, true, 5)
	ev, _, _ := s.consume(frame)
	if !hasKind(ev, application.SpeechStarted) {
		t.Fatal("normal onset missed")
	}
	push(0.04, true, 20)
	s.turn = turnState{}
	s.tail = nil
	push(0, false, 50)
	push(0.003, true, 50)
	push(0, false, 1500)
	push(0.003, true, 5)
	ev, _, _ = s.consume(frame)
	if !hasKind(ev, application.SpeechStarted) {
		t.Fatal("quiet speaker locked out after a pause")
	}
}

type forcedVAD struct{ levelVAD }

func (*forcedVAD) Accept([]float32) {}
