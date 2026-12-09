package models

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Hermetic QTA for voice-pack resolution. Fixtures live in t.TempDir and the
// search roots are overridden with t.Setenv, which restores the process
// environment when the test returns.

func TestQTAHearingAndKokoroFromModelsDir(t *testing.T) {
	modelsDir := t.TempDir()
	t.Setenv("ORB_MODELS_DIR", modelsDir)
	t.Setenv("ORB_DATA_DIR", t.TempDir())
	writeVoicePack(t, modelsDir)
	assertResolvedFrom(t, modelsDir)
}

func TestQTAHearingAndKokoroFromDataDir(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("ORB_MODELS_DIR", "")
	t.Setenv("ORB_DATA_DIR", dataDir)
	root := filepath.Join(dataDir, "models")
	writeVoicePack(t, root)
	assertResolvedFrom(t, root)
}

func TestQTAModelsDirWinsOverDataDir(t *testing.T) {
	modelsDir := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("ORB_MODELS_DIR", modelsDir)
	t.Setenv("ORB_DATA_DIR", dataDir)
	writeVoicePack(t, modelsDir)
	writeVoicePack(t, filepath.Join(dataDir, "models"))
	assertResolvedFrom(t, modelsDir)
}

func TestQTAKokoroMissingVoicesBin(t *testing.T) {
	modelsDir := t.TempDir()
	t.Setenv("ORB_MODELS_DIR", modelsDir)
	t.Setenv("ORB_DATA_DIR", t.TempDir())
	writeVoicePack(t, modelsDir, filepath.Join(kokoroDirName, "voices.bin"))

	got, err := Kokoro()
	if got != (KokoroPaths{}) {
		t.Fatalf("Kokoro() = %+v, want a zero path set", got)
	}
	if err == nil || err.Error() != "Speech synthesis models are not installed." {
		t.Fatalf("Kokoro() error = %v", err)
	}
}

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
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte{1}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func assertResolvedFrom(t *testing.T, root string) {
	t.Helper()
	hearing, err := Hearing()
	if err != nil {
		t.Fatal(err)
	}
	wantSilero := filepath.Join(root, "silero_vad.onnx")
	if hearing.Silero != wantSilero {
		t.Fatalf("Hearing().Silero = %q, want %q", hearing.Silero, wantSilero)
	}

	kokoro, err := Kokoro()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, kokoroDirName)
	want := KokoroPaths{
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
	if kokoro != want {
		t.Fatalf("Kokoro() = %+v, want %+v", kokoro, want)
	}
}
