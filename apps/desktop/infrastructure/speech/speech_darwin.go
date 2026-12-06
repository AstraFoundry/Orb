//go:build darwin

package speech

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"
	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
	"orb.local/desktop/infrastructure/models"
)

// Speaker synthesizes speech. One Kokoro instance is kept per language and
// loaded on the first call for that language.
type Speaker struct {
	mu       sync.Mutex
	en       engine
	zh       engine
	fallback sync.Once
}

type engine struct {
	once sync.Once
	mu   sync.Mutex
	tts  *sherpa.OfflineTts
	err  error
}

// New returns a speaker. Models load on the first Speak for each language.
func New() *Speaker { return &Speaker{} }

// Check reports whether Kokoro is on disk, or macOS say can be used instead.
func (s *Speaker) Check() application.Dependency {
	if _, err := models.Kokoro(); err == nil {
		return application.Dependency{State: application.Ready, Detail: "Kokoro multi-lang · on device", Progress: -1}
	}
	if _, err := exec.LookPath("say"); err == nil {
		return application.Dependency{State: application.Ready, Detail: "macOS say", Progress: -1}
	}
	return application.Dependency{State: application.Unavailable, Detail: "No speech model is installed.", Progress: -1}
}

// Warm loads the English and Chinese Kokoro instances so the first Speak
// does not pay for model load.
func (s *Speaker) Warm(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.en.get(loadKokoro); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := s.zh.get(loadKokoro)
	return err
}

// Speak synthesizes text into 24 kHz mono float32 chunks of about 100 ms.
// The language is taken from the text when it contains Han characters.
func (s *Speaker) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("There is nothing to say.")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lang = DetectLanguage(text, lang)
	ch := make(chan []float32, 4)
	go func() {
		defer close(ch)
		samples, err := s.synthesize(ctx, text, lang, voice)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.fallback.Do(func() {
				slog.Warn("kokoro unavailable, using say")
			})
			var sayErr error
			samples, sayErr = renderSay(ctx, text, lang)
			if sayErr != nil {
				slog.Warn("say failed", "err", sayErr.Error())
				return
			}
		}
		emitChunks(ctx, samples, ch)
	}()
	return ch, nil
}

// Close releases cached synthesizers.
func (s *Speaker) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.en.close()
	s.zh.close()
}

func (s *Speaker) synthesize(ctx context.Context, text string, lang application.Language, voice string) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	eng := &s.en
	if lang == application.SimplifiedChinese {
		eng = &s.zh
	}
	tts, err := eng.get(loadKokoro)
	if err != nil {
		return nil, err
	}
	sid := speakerID(voice, lang)
	eng.mu.Lock()
	audioOut := tts.Generate(text, sid, 1)
	rate := 0
	if audioOut != nil {
		rate = audioOut.SampleRate
	}
	eng.mu.Unlock()
	if audioOut == nil || len(audioOut.Samples) == 0 || rate <= 0 {
		return nil, errors.New("Speech synthesis failed.")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return audio.Resample(audioOut.Samples, rate, playbackRate), nil
}

func (e *engine) get(load func() (*sherpa.OfflineTts, error)) (*sherpa.OfflineTts, error) {
	e.once.Do(func() {
		tts, err := load()
		e.mu.Lock()
		e.tts, e.err = tts, err
		e.mu.Unlock()
	})
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tts, e.err
}

func (e *engine) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.tts != nil {
		sherpa.DeleteOfflineTts(e.tts)
		e.tts = nil
	}
}

func loadKokoro() (*sherpa.OfflineTts, error) {
	paths, err := models.Kokoro()
	if err != nil {
		return nil, err
	}
	cfg := sherpa.OfflineTtsConfig{
		Model: sherpa.OfflineTtsModelConfig{
			Kokoro: sherpa.OfflineTtsKokoroModelConfig{
				Model:       paths.Model,
				Voices:      paths.Voices,
				Tokens:      paths.Tokens,
				Lexicon:     paths.Lexicon,
				DataDir:     paths.DataDir,
				LengthScale: 1,
			},
			NumThreads: 2,
			Provider:   "cpu",
		},
		RuleFsts:        paths.RuleFsts,
		MaxNumSentences: 1,
		SilenceScale:    1,
	}
	tts := sherpa.NewOfflineTts(&cfg)
	if tts == nil {
		return nil, errors.New("Speech synthesis models are not installed.")
	}
	return tts, nil
}

func renderSay(ctx context.Context, text string, lang application.Language) ([]float32, error) {
	voice := "Samantha"
	if lang == application.SimplifiedChinese {
		voice = "Tingting"
	}
	f, err := os.CreateTemp("", "orb-say-*.aiff")
	if err != nil {
		return nil, fmt.Errorf("say: %w", err)
	}
	path := f.Name()
	_ = f.Close()
	defer os.Remove(path)
	cmd := exec.CommandContext(ctx, "say", "-v", voice, "-o", path, text)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return nil, fmt.Errorf("say: %w", err)
		}
		return nil, fmt.Errorf("say: %s", msg)
	}
	samples, rate, err := audio.Decode(path)
	if err != nil {
		return nil, err
	}
	return audio.Resample(samples, rate, playbackRate), nil
}

var (
	_ application.Speech = (*Speaker)(nil)
	_ application.Warmer = (*Speaker)(nil)
)
