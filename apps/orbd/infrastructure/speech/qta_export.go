//go:build orbqta

package speech

import (
	"context"
	"net/http"

	"orb.local/core/application"
)

// QTASpeaker is the on-device fallback a speech case supplies.
// *Speaker implements the same methods.
type QTASpeaker interface {
	Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error)
	SpeakSystem(ctx context.Context, text string, lang application.Language) (<-chan []float32, error)
	Close()
}

// QTARouter builds a router whose cloud client and fallback the case owns.
func QTARouter(resolve func(context.Context) Target, speaker QTASpeaker, client *http.Client) *Router {
	return &Router{Resolve: resolve, Kokoro: speaker, Client: client}
}

// QTAKokoroText shares the on-device preprocessing with Linux speech trials.
func QTAKokoroText(text string, lang application.Language) string {
	return kokoroText(text, lang)
}
