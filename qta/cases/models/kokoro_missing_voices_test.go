package models

import (
	"path/filepath"
	"testing"

	voices "orb.local/orbd/infrastructure/models"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: The models directory has a Kokoro pack with voices.bin missing.
// Goal: Kokoro refuses the pack and returns no paths.
// Flow:
// 1. Write the pack without voices.bin.
// 2. Resolve Kokoro. Expected: a zero path set and "Speech synthesis models are not installed."
// Value: A partial pack is not treated as installed.
func TestKokoroMissingVoicesBin(t *testing.T) {
	catalog.Bind(t, "models.kokoro-missing-voices")
	modelsDir := t.TempDir()

	qt.Step(t, "Write the pack without voices.bin.")
	t.Setenv("ORB_MODELS_DIR", modelsDir)
	t.Setenv("ORB_DATA_DIR", t.TempDir())
	writeVoicePack(t, modelsDir, filepath.Join(kokoroDirName, "voices.bin"))

	qt.Step(t, "Resolve Kokoro.")
	got, err := voices.Kokoro()
	qt.Equal(t, "a zero path set", got, voices.KokoroPaths{})
	qt.True(t, "Speech synthesis models are not installed.", err != nil && err.Error() == "Speech synthesis models are not installed.")
}
