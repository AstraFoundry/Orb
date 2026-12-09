package models

import (
	"testing"

	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: ORB_MODELS_DIR points at a complete on-device voice pack.
// Goal: Hearing and Kokoro resolve inside that directory.
// Flow:
// 1. Point ORB_MODELS_DIR at a complete voice pack.
// 2. Resolve hearing and Kokoro. Expected: both paths are inside that directory.
// Value: A configured models directory is the voice pack Orb loads.
func TestHearingAndKokoroFromModelsDir(t *testing.T) {
	catalog.Bind(t, "models.hearing-and-kokoro-from-models-dir")
	modelsDir := t.TempDir()

	qt.Step(t, "Point ORB_MODELS_DIR at a complete voice pack.")
	t.Setenv("ORB_MODELS_DIR", modelsDir)
	t.Setenv("ORB_DATA_DIR", t.TempDir())
	writeVoicePack(t, modelsDir)

	qt.Step(t, "Resolve hearing and Kokoro.")
	assertResolvedFrom(t, modelsDir)
}
