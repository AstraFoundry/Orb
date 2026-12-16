//go:build linux && orbqta && orbbench

package runtime

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/speech"
	"orb.local/orbd/infrastructure/speechmodel"
)

// Feed synthesized PCM to the recognizer without prompts. This gives a
// reproducible diagnostic for missing words, not a human listening score.
func TestLocalVoiceReadback(t *testing.T) {
	ctx := t.Context()
	model := os.Getenv("ORB_ASR_GGUF")
	if model == "" {
		t.Skip("set ORB_ASR_GGUF")
	}
	verifyBenchWeights(t, model, "ASR", speechmodel.IDQwenASR06B, speechmodel.IDQwenASR17B)
	ear, err := asr.Start(ctx, os.Getenv("ORB_SPEECH_WORKER"), model)
	if err != nil {
		t.Fatal(err)
	}
	defer ear.Close()
	l := lane{tts: helper(ctx, "audio.py", "speak")}
	defer l.tts.close()
	output, err := os.OpenFile(filepath.Join(os.Getenv("ORB_RESULTS"), "readback.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	for _, phrase := range []string{
		"I couldn’t complete that step.",
		"I can’t read the active window.",
		"The price is $1884.",
		"The date is 12/11/2016.",
	} {
		for _, text := range []string{phrase, speech.QTAKokoroText(phrase, application.English)} {
			pcm, err := l.sound(text, 0)
			if err != nil {
				t.Fatal(err)
			}
			heard, err := ear.Decode(ctx, audio.Resample(pcm, 24000, 16000), "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.NewEncoder(output).Encode(object{"phrase": phrase, "input": text, "heard": heard, "audio_ms": len(pcm) / 24}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// This direct readback excludes VAD, turn boundaries and desktop actions.
func TestDeepSeekVoiceReadback(t *testing.T) {
	ctx := t.Context()
	key, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	key = strings.TrimSpace(key)
	if key == "" {
		t.Fatal("DeepSeek test key required")
	}
	output, err := os.OpenFile(filepath.Join(os.Getenv("ORB_RESULTS"), "readback.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	target := hearing.CloudTarget{Provider: "deepseek", Model: hearing.DefaultDeepSeekASRModel, APIKey: key}
	speaker := speech.DeepSeekTTS{APIKey: key}
	for _, text := range []string{"Here.", "I cannot verify the result.", "No, just point to the new tab button.", "这里。", "我无法确认结果。", "不要点击，只圈出这个按钮。"} {
		for _, voice := range []string{"stella", "tide"} {
			start := time.Now()
			stream := application.WithSpeechStatus(ctx)
			chunks, err := speaker.Speak(stream, text, application.English, voice)
			if err != nil {
				t.Fatal(err)
			}
			var samples []float32
			var first time.Duration
			for c := range chunks {
				if len(samples) == 0 {
					first = time.Since(start)
				}
				samples = append(samples, c...)
			}
			if err := application.SpeechError(stream); err != nil {
				t.Fatal(err)
			}
			if len(samples) == 0 {
				t.Fatal("missing PCM")
			}
			tts := time.Since(start)
			now := time.Now()
			heard, err := hearing.QTATranscribe(ctx, target, audio.Resample(samples, 24000, 16000))
			if err != nil {
				t.Fatal(err)
			}
			row := object{"text": text, "voice": voice, "heard": heard, "first_pcm_ms": first.Milliseconds(), "tts_ms": tts.Milliseconds(), "asr_ms": time.Since(now).Milliseconds(), "audio_ms": len(samples) / 24, "speaker": "deepseek-tts", "recognizer": "deepseek-asr"}
			if err := json.NewEncoder(output).Encode(row); err != nil {
				t.Fatal(err)
			}
		}
	}
}
