package bootstrap

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"orb.local/desktop/ui/pages/feed/shell"
	"orb.local/desktop/ui/shared/runtime"
)

// TestFeedBridgeBinds checks every bridge method can cross to JavaScript:
// Bind panics on a type JSON cannot carry.
func TestFeedBridgeBinds(t *testing.T) {
	mygo.Bind(&FeedBridge{})
}

func TestShellErrorsAreCodes(t *testing.T) {
	b := &FeedBridge{app: &App{opts: Options{Log: slog.New(slog.DiscardHandler)}}}
	if err := b.shellError("comment", runtime.ErrNotDelivered); err.Error() != "not-delivered" {
		t.Errorf("not delivered: %v", err)
	}
	if err := b.shellError("comment", errors.New("GET /surface/posts: 500")); err.Error() != "failed" {
		t.Errorf("failed: %v", err)
	}
	if err := b.OpenURL("file:///etc/passwd"); err == nil {
		t.Error("a file URL opened")
	}
	if _, err := shell.Frontend().Open("index.html"); err != nil {
		t.Error(err)
	}
}

func TestShellRootServesWithoutRedirect(t *testing.T) {
	handler := mygo.FileServer(shell.Frontend())
	for _, path := range []string{"/", "/style.css", "/app.js", "/render.js", "/i18n.js", "/icons.js", "/fonts/IBMPlexSans-Regular.ttf"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("GET %s = %d (%d bytes)", path, rec.Code, rec.Body.Len())
		}
		if path == "/" && !strings.Contains(rec.Body.String(), "<script src=\"app.js\">") {
			t.Fatalf("GET / did not serve shell HTML")
		}
	}
}
