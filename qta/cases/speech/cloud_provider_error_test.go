package speech

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"orb.local/core/application"
	cloud "orb.local/orbd/infrastructure/speech"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: The selected cloud speech provider fails for a reason other than cancellation.
// Goal: The router still falls back to Kokoro.
// Flow:
// 1. Speak through a cloud route whose client returns a provider error. Expected: Speak succeeds and Kokoro speaks once.
// Value: A broken cloud voice does not leave Orb silent when Kokoro is installed.
func TestCloudProviderErrorStillFallsBack(t *testing.T) {
	catalog.Bind(t, "speech.cloud-provider-error-still-falls-back")
	kokoro := &countingSpeaker{}
	router := cloud.QTARouter(func(context.Context) cloud.Target {
		return cloud.Target{Provider: "deepseek", APIKey: "test-key", BaseURL: "http://127.0.0.1:1"}
	}, kokoro, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("cloud tts unavailable")
	})})

	qt.Step(t, "Speak through a cloud route whose client returns a provider error.")
	_, err := router.Speak(context.Background(), "hello", application.English, "tide")
	qt.NoError(t, "Speak succeeds and Kokoro speaks once", err)
	qt.Equal(t, "Speak succeeds and Kokoro speaks once", kokoro.speak, 1)
	qt.Equal(t, "Speak succeeds and Kokoro speaks once", kokoro.system, 0)
}
