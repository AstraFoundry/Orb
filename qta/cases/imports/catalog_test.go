package imports

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/qta/catalog"
)

// TestCatalog fails when a case is missing a field, repeats an id, or uses a tag outside the closed set.
func TestCatalog(t *testing.T) {
	cases := catalog.All()
	if len(cases) == 0 {
		t.Fatal("no qta cases registered")
	}
	if err := catalog.Validate(cases); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("imports.go")
	if err != nil {
		t.Fatal(err)
	}
	if missing := unimportedSurfaces("..", string(src)); len(missing) != 0 {
		t.Fatalf("surfaces not imported: %v", missing)
	}
}

func TestUnimportedSurfaceIsReported(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"hearing", "widget", "imports"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := "package imports\n\nimport (\n\t_ \"orb.local/qta/cases/hearing\"\n)\n"
	got := unimportedSurfaces(root, src)
	if len(got) != 1 || got[0] != "widget" {
		t.Fatalf("unimported = %v, want [widget]", got)
	}
}

// unimportedSurfaces reports case directories whose package is not blank-imported.
// imports itself is the loader, not a surface.
func unimportedSurfaces(root, src string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return []string{root}
	}
	var missing []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || name == "imports" || strings.HasPrefix(name, ".") {
			continue
		}
		if !strings.Contains(src, `_ "orb.local/qta/cases/`+name+`"`) {
			missing = append(missing, name)
		}
	}
	return missing
}
