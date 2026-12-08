//go:build darwin

package macos

import (
	"bytes"
	"strings"
	"testing"
)

// TestResponsibleApp finds the app macOS asks consent for: run by go test
// from a terminal or editor, the first ancestor inside an .app.
func TestResponsibleApp(t *testing.T) {
	app := ResponsibleApp()
	t.Logf("responsible app: %q, microphone: %d", app, MicrophoneStatus())
	if app == "" {
		t.Skip("no .app among this process's ancestors")
	}
	if !strings.HasSuffix(app, ".app") {
		t.Fatalf("not an app: %q", app)
	}
	if png := AppIcon(app, 64); !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("icon of %s is not a PNG (%d bytes)", app, len(png))
	}
}
