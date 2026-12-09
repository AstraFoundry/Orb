package models

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	voices "orb.local/orbd/infrastructure/models"
	"orb.local/qta/qt"
)

const kokoroDirName = "kokoro-int8-multi-lang-v1_1"

func writeVoicePack(t *testing.T, root string, omit ...string) {
	t.Helper()
	skip := map[string]bool{}
	for _, name := range omit {
		skip[name] = true
	}
	files := []string{
		"silero_vad.onnx",
		filepath.Join(kokoroDirName, "model.int8.onnx"),
		filepath.Join(kokoroDirName, "voices.bin"),
		filepath.Join(kokoroDirName, "tokens.txt"),
		filepath.Join(kokoroDirName, "lexicon-us-en.txt"),
		filepath.Join(kokoroDirName, "lexicon-zh.txt"),
		filepath.Join(kokoroDirName, "phone-zh.fst"),
		filepath.Join(kokoroDirName, "date-zh.fst"),
		filepath.Join(kokoroDirName, "number-zh.fst"),
		filepath.Join(kokoroDirName, "espeak-ng-data", "phontab"),
	}
	for _, rel := range files {
		if skip[rel] {
			continue
		}
		path := filepath.Join(root, rel)
		qt.NoError(t, "write "+rel, os.MkdirAll(filepath.Dir(path), 0o755))
		qt.NoError(t, "write "+rel, os.WriteFile(path, []byte{1}, 0o644))
	}
}

func assertResolvedFrom(t *testing.T, root string) {
	t.Helper()
	hearing, err := voices.Hearing()
	qt.NoError(t, "Hearing()", err)
	qt.Equal(t, "Hearing().Silero", hearing.Silero, filepath.Join(root, "silero_vad.onnx"))

	kokoro, err := voices.Kokoro()
	qt.NoError(t, "Kokoro()", err)
	dir := filepath.Join(root, kokoroDirName)
	want := voices.KokoroPaths{
		Dir:    dir,
		Model:  filepath.Join(dir, "model.int8.onnx"),
		Voices: filepath.Join(dir, "voices.bin"),
		Tokens: filepath.Join(dir, "tokens.txt"),
		Lexicon: strings.Join([]string{
			filepath.Join(dir, "lexicon-us-en.txt"),
			filepath.Join(dir, "lexicon-zh.txt"),
		}, ","),
		DataDir: filepath.Join(dir, "espeak-ng-data"),
		RuleFsts: strings.Join([]string{
			filepath.Join(dir, "phone-zh.fst"),
			filepath.Join(dir, "date-zh.fst"),
			filepath.Join(dir, "number-zh.fst"),
		}, ","),
	}
	qt.Equal(t, "Kokoro()", kokoro, want)
}
