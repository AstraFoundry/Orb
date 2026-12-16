package application

import (
	"context"
	"sync"
)

// A streaming provider can fail after Speak returns and some PCM has
// already played. Scope status to one clause, including through routers.
// The producer reports before closing the audio channel. Consumers check
// after draining. Never replay a prefix or cancel the user's entire turn.
type speechStatusKey struct{}
type speechStatus struct {
	mu  sync.Mutex
	err error
}

func WithSpeechStatus(ctx context.Context) context.Context {
	return context.WithValue(ctx, speechStatusKey{}, &speechStatus{})
}

func ReportSpeechError(ctx context.Context, err error) {
	s, _ := ctx.Value(speechStatusKey{}).(*speechStatus)
	if s == nil || err == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
}

func SpeechError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, _ := ctx.Value(speechStatusKey{}).(*speechStatus)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}
