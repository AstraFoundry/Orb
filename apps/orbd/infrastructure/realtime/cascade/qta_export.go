//go:build orbqta

package cascade

import (
	"context"

	"orb.local/core/application"
	"orb.local/core/llm"
)

// QTAProvider builds a cascade provider from the hearing and speech doubles a case supplies.
// Close does not release them.
func QTAProvider(model llm.Model, ear interface {
	Open(context.Context, application.Language) (application.HearingStream, error)
}, voice interface {
	Speak(context.Context, string, application.Language, string) (<-chan []float32, error)
}) *Provider {
	return NewCustom(model, ear, voice)
}
