package models

import (
	"path/filepath"
	"testing"

	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: Both ORB_MODELS_DIR and ORB_DATA_DIR contain a complete voice pack.
// Goal: Hearing and Kokoro use the models directory.
// Flow:
// 1. Point both directories at complete voice packs.
// 2. Resolve hearing and Kokoro. Expected: both paths are inside ORB_MODELS_DIR.
// Value: An explicit models directory beats the data directory.
func TestModelsDirWinsOverDataDir(t *testing.T) {
	catalog.Bind(t, "models.models-dir-wins")
	modelsDir := t.TempDir()
	dataDir := t.TempDir()

	qt.Step(t, "Point both directories at complete voice packs.")
	t.Setenv("ORB_MODELS_DIR", modelsDir)
	t.Setenv("ORB_DATA_DIR", dataDir)
	writeVoicePack(t, modelsDir)
	writeVoicePack(t, filepath.Join(dataDir, "models"))

	qt.Step(t, "Resolve hearing and Kokoro.")
	assertResolvedFrom(t, modelsDir)
}
