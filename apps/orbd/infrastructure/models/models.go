// Package models finds the on-device voice files.
//
// Search order: ORB_MODELS_DIR, <data>/models, the repo's
// .workspace/experiments/voice/models, ~/code/orb/.workspace/experiments/voice/models,
// then Arion's model directory.
package models

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"orb.local/desktop/infrastructure/datapath"
)

const (
	paraformerDir = "sherpa-onnx-streaming-paraformer-bilingual-zh-en"
	sileroName    = "silero_vad.onnx"
	kokoroDir     = "kokoro-int8-multi-lang-v1_1"
)

// HearingPaths are the streaming Paraformer and Silero files.
type HearingPaths struct {
	Encoder string
	Decoder string
	Tokens  string
	Silero  string
}

// KokoroPaths is the sherpa multi-lang Kokoro v1.1 int8 pack.
// One pack speaks both Chinese and English. af_sarah is not in this pack;
// the American female voice is af_maple (speaker 0).
type KokoroPaths struct {
	Dir      string
	Model    string
	Voices   string
	Tokens   string
	Lexicon  string
	DataDir  string
	RuleFsts string
}

// Hearing resolves the recognizer files.
func Hearing() (HearingPaths, error) {
	enc, ok1 := find(filepath.Join(paraformerDir, "encoder.int8.onnx"))
	dec, ok2 := find(filepath.Join(paraformerDir, "decoder.int8.onnx"))
	tok, ok3 := find(filepath.Join(paraformerDir, "tokens.txt"))
	vad, ok4 := find(sileroName)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return HearingPaths{}, errors.New("Speech recognition models are not installed.")
	}
	return HearingPaths{Encoder: enc, Decoder: dec, Tokens: tok, Silero: vad}, nil
}

// Kokoro resolves the multi-lang text-to-speech pack.
func Kokoro() (KokoroPaths, error) {
	model, ok := find(filepath.Join(kokoroDir, "model.int8.onnx"))
	if !ok {
		return KokoroPaths{}, errors.New("Speech synthesis models are not installed.")
	}
	dir := filepath.Dir(model)
	need := []string{
		"voices.bin", "tokens.txt", "lexicon-us-en.txt", "lexicon-zh.txt",
		"phone-zh.fst", "date-zh.fst", "number-zh.fst",
		filepath.Join("espeak-ng-data", "phontab"),
	}
	for _, name := range need {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return KokoroPaths{}, errors.New("Speech synthesis models are not installed.")
		}
	}
	lex := strings.Join([]string{
		filepath.Join(dir, "lexicon-us-en.txt"),
		filepath.Join(dir, "lexicon-zh.txt"),
	}, ",")
	fst := strings.Join([]string{
		filepath.Join(dir, "phone-zh.fst"),
		filepath.Join(dir, "date-zh.fst"),
		filepath.Join(dir, "number-zh.fst"),
	}, ",")
	return KokoroPaths{
		Dir:      dir,
		Model:    model,
		Voices:   filepath.Join(dir, "voices.bin"),
		Tokens:   filepath.Join(dir, "tokens.txt"),
		Lexicon:  lex,
		DataDir:  filepath.Join(dir, "espeak-ng-data"),
		RuleFsts: fst,
	}, nil
}

func find(rel string) (string, bool) {
	for _, root := range roots() {
		p := filepath.Join(root, rel)
		st, err := os.Stat(p)
		if err == nil && !st.IsDir() && st.Size() > 0 {
			return p, true
		}
	}
	return "", false
}

func roots() []string {
	var out []string
	if d := os.Getenv("ORB_MODELS_DIR"); d != "" {
		out = append(out, d)
	}
	if data, err := datapath.Dir(); err == nil {
		out = append(out, filepath.Join(data, "models"))
	}
	if dir := walkWorkspace(); dir != "" {
		out = append(out, dir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, "code", "orb", ".workspace", "experiments", "voice", "models"))
		out = append(out, filepath.Join(home, "Library", "Application Support", "Arion", "models"))
	}
	return out
}

func walkWorkspace() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for range 8 {
		cand := filepath.Join(dir, ".workspace", "experiments", "voice", "models")
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}
