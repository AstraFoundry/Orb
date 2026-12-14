package voiceguard

import (
	"errors"
	"path/filepath"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-macos/v2"
)

type native struct {
	vad     *sherpa.VoiceActivityDetector
	speaker *sherpa.SpeakerEmbeddingExtractor
	kws     *sherpa.KeywordSpotter
}

func openEngine(dir string, restricted, wake bool) (engine, error) {
	n := &native{}
	// Reuse Orb hearing's Silero setup, with a slightly longer end hangover.
	n.vad = sherpa.NewVoiceActivityDetector(&sherpa.VadModelConfig{
		SileroVad:  sherpa.SileroVadModelConfig{Model: filepath.Join(dir, silero), Threshold: 0.5, MinSilenceDuration: 0.12, MinSpeechDuration: 0.06, WindowSize: 512, MaxSpeechDuration: 30},
		SampleRate: rate, NumThreads: 1, Provider: "cpu",
	}, 30)
	if n.vad == nil {
		return nil, errors.New("load speech detector")
	}
	if restricted {
		n.speaker = sherpa.NewSpeakerEmbeddingExtractor(&sherpa.SpeakerEmbeddingExtractorConfig{Model: filepath.Join(dir, speaker), NumThreads: 1, Provider: "cpu"})
		if n.speaker == nil || n.speaker.Dim() != dimension {
			n.close()
			return nil, errors.New("load speaker model")
		}
	}
	if wake {
		// Zipformer zh-en phones from the release's en.phone and tokens.txt.
		const words = "n ǐ h ǎo x iǎo ōu @orb-zh\nHH EY1 AO1 R B AH0 T @orbit\nHH EY1 AO1 R B IH0 T @orbit2\n"
		n.kws = sherpa.NewKeywordSpotter(&sherpa.KeywordSpotterConfig{
			FeatConfig: sherpa.FeatureConfig{SampleRate: rate, FeatureDim: 80},
			ModelConfig: sherpa.OnlineModelConfig{
				Transducer: sherpa.OnlineTransducerModelConfig{Encoder: filepath.Join(dir, encoder), Decoder: filepath.Join(dir, decoder), Joiner: filepath.Join(dir, joiner)},
				Tokens:     filepath.Join(dir, tokens), NumThreads: 1, Provider: "cpu",
			}, MaxActivePaths: 4, KeywordsScore: 2, KeywordsThreshold: 0.2, KeywordsBuf: words, KeywordsBufSize: len(words),
		})
		if n.kws == nil {
			n.close()
			return nil, errors.New("load wake model")
		}
	}
	return n, nil
}

func (n *native) close() {
	if n.vad != nil {
		sherpa.DeleteVoiceActivityDetector(n.vad)
	}
	if n.speaker != nil {
		sherpa.DeleteSpeakerEmbeddingExtractor(n.speaker)
	}
	if n.kws != nil {
		sherpa.DeleteKeywordSpotter(n.kws)
	}
}

func (n *native) speech(pcm []float32) bool {
	n.vad.AcceptWaveform(pcm)
	for !n.vad.IsEmpty() {
		n.vad.Pop()
	}
	return n.vad.IsSpeech()
}

func (n *native) embed(pcm []float32) []float32 {
	s := n.speaker.CreateStream()
	defer sherpa.DeleteOnlineStream(s)
	s.AcceptWaveform(rate, pcm)
	s.InputFinished()
	if !n.speaker.IsReady(s) {
		return nil
	}
	return n.speaker.Compute(s)
}

func (n *native) keyword(pcm []float32) int {
	s := sherpa.NewKeywordStream(n.kws)
	defer sherpa.DeleteOnlineStream(s)
	for i := 0; i < len(pcm)+rate/2; i += frame {
		chunk := quiet[:]
		if i < len(pcm) {
			chunk = pcm[i:min(i+frame, len(pcm))]
		}
		s.AcceptWaveform(rate, chunk)
		for n.kws.IsReady(s) {
			n.kws.Decode(s)
			if n.kws.GetResult(s).Keyword != "" {
				n.kws.Reset(s)
				return i + frame
			}
		}
	}
	return 0
}
