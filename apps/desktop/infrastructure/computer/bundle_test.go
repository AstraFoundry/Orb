package computer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBundleDriver(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Orb.app", "Contents")
	exe := filepath.Join(dir, "MacOS", "Orb")
	driver := filepath.Join(dir, "Resources", "auv")
	if err := os.MkdirAll(filepath.Dir(driver), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(driver))
	if err := os.WriteFile(driver, []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	if findDriver(exe) != "" {
		t.Fatal("accepted non-executable")
	}
	if err := os.Chmod(driver, 0755); err != nil {
		t.Fatal(err)
	}
	if findDriver(exe) != driver {
		t.Fatal("missing bundled driver")
	}
	if findDriver(filepath.Join(t.TempDir(), "Contents", "MacOS", "Orb")) != "" {
		t.Fatal("fell back to PATH in incomplete bundle")
	}
}
