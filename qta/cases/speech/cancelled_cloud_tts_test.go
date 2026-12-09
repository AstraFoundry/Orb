package speech

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"orb.local/core/application"
	cloud "orb.local/orbd/infrastructure/speech"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: Cloud speech is cancelled or hits its deadline while Kokoro is the fallback.
// Goal: Cancellation does not fall through to Kokoro.
// Flow:
// 1. Speak through a cloud route whose client returns context.Canceled. Expected: the error is context.Canceled and Kokoro is not called.
// 2. Speak through a cloud route whose client returns context.DeadlineExceeded. Expected: the error is context.DeadlineExceeded and Kokoro is not called.
// Value: Stopping playback is not a broken provider.
func TestCancelledCloudTTSDoesNotFallBack(t *testing.T) {
	cases := []struct {
		name string
		step string
		what string
		err  error
	}{
		{
			name: "canceled",
			step: "Speak through a cloud route whose client returns context.Canceled.",
			what: "the error is context.Canceled and Kokoro is not called",
			err:  context.Canceled,
		},
		{
			name: "deadline",
			step: "Speak through a cloud route whose client returns context.DeadlineExceeded.",
			what: "the error is context.DeadlineExceeded and Kokoro is not called",
			err:  context.DeadlineExceeded,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog.Bind(t, "speech.cancelled-cloud-tts-does-not-fall-back")
			kokoro := &countingSpeaker{}
			router := cloud.QTARouter(func(context.Context) cloud.Target {
				return cloud.Target{Provider: "deepseek", APIKey: "test-key", BaseURL: "http://127.0.0.1:1"}
			}, kokoro, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, tc.err
			})})
			qt.Step(t, tc.step)
			_, err := router.Speak(context.Background(), "hello", application.English, "tide")
			qt.ErrorIs(t, tc.what, err, tc.err)
			qt.True(t, tc.what, err == nil || !strings.Contains(err.Error(), "No speech model is installed."))
			qt.Equal(t, tc.what, kokoro.speak, 0)
			qt.Equal(t, tc.what, kokoro.system, 0)
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
