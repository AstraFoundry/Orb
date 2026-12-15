package shell

import (
	"strings"
	"testing"

	"orb.local/core/project"
	"orb.local/desktop/ui/shared/icons"
)

// TestGlyphLibraryDrawsEverywhere keeps the superagent's glyph library, the
// native icon set and the shell's ICONS in step: a glyph it may pick must
// draw in both windows.
func TestGlyphLibraryDrawsEverywhere(t *testing.T) {
	js, err := Assets.ReadFile("icons.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range project.Glyphs {
		if _, ok := icons.Named(name); !ok {
			t.Errorf("glyph %q has no native icon", name)
		}
		if !strings.Contains(string(js), `"`+name+`":`) && !strings.Contains(string(js), "\n  "+name+":") {
			t.Errorf("glyph %q is missing from icons.js", name)
		}
	}
}
