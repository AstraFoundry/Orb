package models

import (
	"path/filepath"
	"testing"

	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: ORB_MODELS_DIR is empty and the voice pack lives under ORB_DATA_DIR/models.
// Goal: Hearing and Kokoro resolve inside that data directory.
// Flow:
// 1. Point ORB_DATA_DIR at a directory whose models folder is a complete voice pack.
// 2. Resolve hearing and Kokoro. Expected: both paths are inside that models folder.
// Value: The data directory is the voice pack when no models directory is set.
func TestHearingAndKokoroFromDataDir(t *testing.T) {
	catalog.Bind(t, "models.hearing-and-kokoro-from-data-dir")
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "models")

	qt.Step(t, "Point ORB_DATA_DIR at a directory whose models folder is a complete voice pack.")
	t.Setenv("ORB_MODELS_DIR", "")
	t.Setenv("ORB_DATA_DIR", dataDir)
	writeVoicePack(t, root)

	qt.Step(t, "Resolve hearing and Kokoro.")
	assertResolvedFrom(t, root)
}
