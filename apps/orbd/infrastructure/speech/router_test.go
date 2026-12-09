package speech

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"orb.local/core/application"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// countingSpeaker records fallback synthesis. It stands in for Kokoro so a
// test can see whether Router.Speak called it.
type countingSpeaker struct {
	speak  int
	system int
}

func (c *countingSpeaker) Speak(context.Context, string, application.Language, string) (<-chan []float32, error) {
	c.speak++
	out := make(chan []float32)
	close(out)
	return out, nil
}

func (c *countingSpeaker) SpeakSystem(context.Context, string, application.Language) (<-chan []float32, error) {
	c.system++
	out := make(chan []float32)
	close(out)
	return out, nil
}

func (c *countingSpeaker) Close() {}

func TestQTACancelledCloudTTSDoesNotFallBack(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{name: "canceled", err: context.Canceled},
		{name: "deadline", err: context.DeadlineExceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kokoro := &countingSpeaker{}
			router := &Router{
				Resolve: func(context.Context) Target {
					return Target{Provider: "deepseek", APIKey: "test-key", BaseURL: "http://127.0.0.1:1"}
				},
				Kokoro: kokoro,
				Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return nil, tc.err
				})},
			}
			_, err := router.Speak(context.Background(), "hello", application.English, "tide")
			if !errors.Is(err, tc.err) {
				t.Fatalf("Speak err = %v, want %v", err, tc.err)
			}
			if strings.Contains(err.Error(), "No speech model is installed.") {
				t.Fatalf("cancelled speak fell through to Kokoro: %v", err)
			}
			if kokoro.speak != 0 || kokoro.system != 0 {
				t.Fatalf("Kokoro calls = speak %d system %d", kokoro.speak, kokoro.system)
			}
		})
	}
}

func TestQTACloudProviderErrorStillFallsBack(t *testing.T) {
	kokoro := &countingSpeaker{}
	router := &Router{
		Resolve: func(context.Context) Target {
			return Target{Provider: "deepseek", APIKey: "test-key", BaseURL: "http://127.0.0.1:1"}
		},
		Kokoro: kokoro,
		Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("cloud tts unavailable")
		})},
	}
	if _, err := router.Speak(context.Background(), "hello", application.English, "tide"); err != nil {
		t.Fatalf("fallback Speak err = %v", err)
	}
	if kokoro.speak != 1 || kokoro.system != 0 {
		t.Fatalf("Kokoro calls = speak %d system %d", kokoro.speak, kokoro.system)
	}
}
