package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/orbd/infrastructure/datapath"
)

// TestQTAStoreUsesDataDir checks that an empty Open follows ORB_DATA_DIR
// and that the database stays inside the test temp directory.
func TestQTAStoreUsesDataDir(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	home := t.TempDir()
	t.Setenv("ORB_DATA_DIR", data)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ORB_IT", "")

	dir, err := datapath.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != data {
		t.Fatalf("datapath.Dir() = %q, want ORB_DATA_DIR %q", dir, data)
	}
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	if err := ctx.Err(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(application.Settings{
		Language: application.English, Workspace: data, Voice: "af_sarah",
	}); err != nil {
		t.Fatal(err)
	}

	db := filepath.Join(data, "orb.db")
	if _, err := os.Stat(db); err != nil {
		t.Fatal(err)
	}
	for _, path := range filesUnder(t, data) {
		if !under(data, path) {
			t.Fatalf("store file %s is outside %s", path, data)
		}
	}
	if _, err := os.Stat(db); err != nil {
		t.Fatalf("orb.db missing from ORB_DATA_DIR: %v", err)
	}
	if homeFiles := filesUnder(t, home); len(homeFiles) != 0 {
		t.Fatalf("store wrote into the home directory: %v", homeFiles)
	}
	defaultDir := filepath.Join(home, "Library", "Application Support", "Orb")
	if _, err := os.Stat(defaultDir); !os.IsNotExist(err) {
		t.Fatalf("default data dir %s err=%v", defaultDir, err)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func under(root, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
