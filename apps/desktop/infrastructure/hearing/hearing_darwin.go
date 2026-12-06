//go:build darwin

package hearing

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"
	"orb.local/core/application"
	"orb.local/desktop/infrastructure/models"
)

// Ear is a Hearing backed by Silero and streaming Paraformer.
type Ear struct {
	mu  sync.Mutex
	rec *sherpa.OnlineRecognizer
	cfg sherpa.VadModelConfig
}

// New returns an ear that loads models on the first Open.
func New() *Ear { return &Ear{} }

// Check reports whether the recognizer files are on disk. It does not load them.
func (e *Ear) Check() application.Dependency {
	if _, err := models.Hearing(); err != nil {
		return application.Dependency{
			State:    application.Unavailable,
			Detail:   "Speech recognition models are not installed.",
			Progress: -1,
		}
	}
	return application.Dependency{
		State:    application.Ready,
		Detail:   "Paraformer zh-en · on device",
		Progress: -1,
	}
}

// Warm loads the recognizer so the first Open does not pay for model load.
func (e *Ear) Warm(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return e.ensure()
}

// Open starts one recognition stream. lang is accepted for the port; the
// bilingual Paraformer model does not take a language switch.
func (e *Ear) Open(ctx context.Context, lang application.Language) (application.HearingStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_ = lang
	if err := e.ensure(); err != nil {
		return nil, err
	}
	e.mu.Lock()
	vad := sherpa.NewVoiceActivityDetector(&e.cfg, 30)
	asr := sherpa.NewOnlineStream(e.rec)
	e.mu.Unlock()
	if vad == nil || asr == nil {
		if vad != nil {
			sherpa.DeleteVoiceActivityDetector(vad)
		}
		if asr != nil {
			sherpa.DeleteOnlineStream(asr)
		}
		return nil, errSentence("The speech recognizer could not be loaded.")
	}
	s := &stream{
		ear:    e,
		vad:    vad,
		asr:    asr,
		in:     make(chan []float32, 8),
		events: make(chan application.HearingEvent, 32),
		done:   make(chan struct{}),
	}
	go s.run()
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-s.done:
		}
	}()
	return s, nil
}

// Close releases the shared recognizer. Streams should be closed first.
func (e *Ear) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rec != nil {
		sherpa.DeleteOnlineRecognizer(e.rec)
		e.rec = nil
	}
}

func (e *Ear) ensure() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rec != nil {
		return nil
	}
	paths, err := models.Hearing()
	if err != nil {
		return err
	}
	cfg := sherpa.OnlineRecognizerConfig{
		FeatConfig: sherpa.FeatureConfig{SampleRate: turnRate, FeatureDim: 80},
		ModelConfig: sherpa.OnlineModelConfig{
			Paraformer: sherpa.OnlineParaformerModelConfig{
				Encoder: paths.Encoder,
				Decoder: paths.Decoder,
			},
			Tokens:     paths.Tokens,
			NumThreads: 2,
			Provider:   "cpu",
			ModelType:  "paraformer",
		},
		DecodingMethod: "greedy_search",
	}
	rec := sherpa.NewOnlineRecognizer(&cfg)
	if rec == nil {
		slog.Warn("hearing model failed to load")
		return errSentence("The speech recognizer could not be loaded.")
	}
	e.rec = rec
	e.cfg = sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              paths.Silero,
			Threshold:          0.5,
			MinSilenceDuration: 0.03,
			MinSpeechDuration:  0.03,
			WindowSize:         512,
			MaxSpeechDuration:  30,
		},
		SampleRate: turnRate,
		NumThreads: 1,
		Provider:   "cpu",
	}
	return nil
}

type sentenceErr string

func (e sentenceErr) Error() string { return string(e) }

func errSentence(s string) error { return sentenceErr(s) }

type stream struct {
	ear    *Ear
	vad    *sherpa.VoiceActivityDetector
	asr    *sherpa.OnlineStream
	turn   turnState
	mu     sync.Mutex
	once   sync.Once
	in     chan []float32
	events chan application.HearingEvent
	done   chan struct{}
}

func (s *stream) Feed(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	buf := make([]float32, len(pcm))
	copy(buf, pcm)
	select {
	case <-s.done:
	case s.in <- buf:
	}
}

func (s *stream) Events() <-chan application.HearingEvent { return s.events }

func (s *stream) Close() error {
	s.once.Do(func() {
		close(s.done)
	})
	return nil
}

func (s *stream) run() {
	defer close(s.events)
	defer s.release()
	for {
		select {
		case <-s.done:
			return
		case pcm := <-s.in:
			for _, ev := range s.consume(pcm) {
				select {
				case <-s.done:
					return
				case s.events <- ev:
				}
			}
		}
	}
}

func (s *stream) release() {
	s.ear.mu.Lock()
	defer s.ear.mu.Unlock()
	if s.asr != nil {
		sherpa.DeleteOnlineStream(s.asr)
		s.asr = nil
	}
	if s.vad != nil {
		sherpa.DeleteVoiceActivityDetector(s.vad)
		s.vad = nil
	}
}

func (s *stream) consume(pcm []float32) []application.HearingEvent {
	s.ear.mu.Lock()
	defer s.ear.mu.Unlock()
	if s.asr == nil || s.vad == nil || s.ear.rec == nil {
		return nil
	}
	s.asr.AcceptWaveform(turnRate, pcm)
	s.vad.AcceptWaveform(pcm)
	for !s.vad.IsEmpty() {
		s.vad.Pop()
	}
	text := s.decode()
	ev, finished := s.turn.advance(s.vad.IsSpeech(), len(pcm), text, time.Now())
	if !finished {
		return ev
	}
	if hasFinal(ev) {
		// Ask Paraformer to pad and commit the tail, then reset for the next turn.
		s.asr.SetOption("is_final", "1")
		if flushed := s.decode(); flushed != "" {
			for i := range ev {
				if ev[i].Kind == application.SpeechFinal {
					ev[i].Text = flushed
				}
			}
		}
	}
	s.ear.rec.Reset(s.asr)
	s.asr.SetOption("is_final", "0")
	s.vad.Reset()
	s.turn = turnState{}
	return ev
}

func (s *stream) decode() string {
	for i := 0; i < 32 && s.ear.rec.IsReady(s.asr); i++ {
		s.ear.rec.Decode(s.asr)
	}
	r := s.ear.rec.GetResult(s.asr)
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Text)
}

func hasFinal(ev []application.HearingEvent) bool {
	for _, e := range ev {
		if e.Kind == application.SpeechFinal {
			return true
		}
	}
	return false
}

var (
	_ application.Hearing = (*Ear)(nil)
	_ application.Warmer  = (*Ear)(nil)
)
