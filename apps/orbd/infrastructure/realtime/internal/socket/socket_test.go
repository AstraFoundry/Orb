package socket

import (
	"testing"
)

func TestOpenRejectsNonLocalAndCredentialedURLs(t *testing.T) {
	for _, endpoint := range []string{
		"https://api.openai.com/v1/realtime",
		"ws://example.com/realtime",
		"://missing",
	} {
		if _, err := Open(t.Context(), endpoint, nil, map[string]any{}, func([]byte) (bool, bool) { return true, false }); err == nil {
			t.Fatalf("accepted %s", endpoint)
		}
	}
}
