package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/orbd/infrastructure/datapath"
	storedb "orb.local/orbd/infrastructure/store"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: ORB_DATA_DIR is an empty temp directory and HOME is another.
// Goal: An empty Open follows ORB_DATA_DIR and leaves the home directory empty.
// Flow:
// 1. Point ORB_DATA_DIR at an empty temp directory and open the store.
// 2. Save settings. Expected: orb.db is inside that directory and the home directory is untouched.
// Value: The store cannot write beside the user's real home.
func TestUsesDataDir(t *testing.T) {
	catalog.Bind(t, "store.uses-data-dir")
	data := t.TempDir()
	home := t.TempDir()

	qt.Step(t, "Point ORB_DATA_DIR at an empty temp directory and open the store.")
	t.Setenv("ORB_DATA_DIR", data)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ORB_IT", "")
	dir, err := datapath.Dir()
	qt.NoError(t, "datapath.Dir", err)
	qt.Equal(t, "ORB_DATA_DIR", dir, data)
	s, err := storedb.Open("")
	qt.NoError(t, "Open", err)
	t.Cleanup(func() {
		qt.NoError(t, "close store", s.Close())
	})
	qt.NoError(t, "context", t.Context().Err())

	qt.Step(t, "Save settings.")
	qt.NoError(t, "SaveSettings", s.SaveSettings(application.Settings{
		Language: application.English, Workspace: data, Voice: "af_sarah",
	}))
	db := filepath.Join(data, "orb.db")
	_, err = os.Stat(db)
	qt.NoError(t, "orb.db is inside that directory", err)
	for _, path := range filesUnder(t, data) {
		qt.True(t, "store file stays inside ORB_DATA_DIR", under(data, path))
	}
	_, err = os.Stat(db)
	qt.NoError(t, "orb.db is inside that directory", err)
	qt.Equal(t, "the home directory is untouched", len(filesUnder(t, home)), 0)
	defaultDir := filepath.Join(home, "Library", "Application Support", "Orb")
	_, err = os.Stat(defaultDir)
	qt.True(t, "the home directory is untouched", os.IsNotExist(err))
}

func filesUnder(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root || d.IsDir() {
			return nil
		}
		out = append(out, path)
		return nil
	})
	qt.NoError(t, "walk "+root, err)
	return out
}

func under(root, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
