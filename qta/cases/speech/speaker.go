package speech

import (
	"context"

	"orb.local/core/application"
)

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
