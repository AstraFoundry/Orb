//go:build darwin

package hearing

import (
	"context"
	"errors"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/models"
)

func (e *Ear) ensureVADOnly() error {
	paths, err := models.Hearing()
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.silero = paths.Silero
	e.mu.Unlock()
	return nil
}

func (e *Ear) ensure(ctx context.Context) error {
	st := e.store()
	m := st.Detect(ctx)
	if m.State != domain.SpeechModelReady {
		if m.Problem != "" {
			return errors.New(m.Problem)
		}
		return errors.New("Download the speech model in Models")
	}
	model := st.File()
	if model == "" {
		return errors.New("Download the speech model in Models")
	}
	e.mu.Lock()
	if e.engine != nil && e.engineFile == model {
		e.mu.Unlock()
		return nil
	}
	old := e.engine
	e.engine = nil
	e.engineFile = ""
	if old != nil && e.decoder == old {
		e.decoder = nil
	}
	e.mu.Unlock()
	if old != nil {
		old.Close()
	}
	worker := e.workerPath()
	if worker == "" {
		return errors.New("The speech recognition worker is not installed.")
	}
	paths, err := models.Hearing()
	if err != nil {
		return err
	}
	eng, err := asr.Start(ctx, worker, model)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.engine != nil {
		eng.Close()
		if e.closed {
			return errors.New("The speech recognizer is not available.")
		}
		return nil
	}
	e.engine = eng
	e.engineFile = model
	e.decoder = eng
	e.silero = paths.Silero
	return nil
}

func (e *Ear) platformVAD() (activity, error) {
	e.mu.Lock()
	path := e.silero
	e.mu.Unlock()
	if path == "" {
		return nil, errors.New("Speech recognition models are not installed.")
	}
	cfg := sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              path,
			Threshold:          0.5,
			MinSilenceDuration: 0.03,
			MinSpeechDuration:  0.03,
			WindowSize:         512,
			MaxSpeechDuration:  30,
		},
		SampleRate: sampleRate,
		NumThreads: 1,
		Provider:   "cpu",
	}
	vad := sherpa.NewVoiceActivityDetector(&cfg, 30)
	if vad == nil {
		return nil, errors.New("The speech recognizer could not be loaded.")
	}
	return &silero{vad: vad}, nil
}

type silero struct{ vad *sherpa.VoiceActivityDetector }

func (s *silero) Accept(pcm []float32) {
	if s.vad == nil || len(pcm) == 0 {
		return
	}
	s.vad.AcceptWaveform(pcm)
	for !s.vad.IsEmpty() {
		s.vad.Pop()
	}
}

func (s *silero) Speech() bool {
	if s.vad == nil {
		return false
	}
	return s.vad.IsSpeech()
}

func (s *silero) Reset() {
	if s.vad != nil {
		s.vad.Reset()
	}
}

func (s *silero) Close() {
	if s.vad != nil {
		sherpa.DeleteVoiceActivityDetector(s.vad)
		s.vad = nil
	}
}
