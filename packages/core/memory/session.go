package memory

import (
	"context"
	"strings"
	"sync"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Session records final user turns for one library. A host reconnect or
// library switch starts a new observer with a new pinned library.
type Session struct {
	Library string

	mu         sync.Mutex
	turns      []llm.Message
	responseID string
	response   string
	closed     bool
}

func (s Service) OpenSession(ctx context.Context) (*Session, error) {
	library, err := s.resolve(ctx, "")
	if err != nil {
		return nil, err
	}
	return &Session{Library: library}, nil
}

func (s *Session) Observe(event realtime.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	switch event.Kind {
	case realtime.TranscriptFinal:
		s.add("user", event.Text)
	case realtime.ResponseStarted:
		s.responseID, s.response = event.ResponseID, ""
	case realtime.ResponseText:
		if event.DeliveryID == "" && event.ResponseID == s.responseID {
			s.response = limit(s.response+event.Text, 1000)
		}
	case realtime.ResponseDone:
		if event.ResponseID == s.responseID {
			if event.DeliveryID == "" && !event.Interrupted {
				s.add("assistant", s.response)
			}
			s.responseID, s.response = "", ""
		}
	}
}

// Typed records accepted typed input when the provider does not emit an ASR event.
func (s *Session) Typed(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.add("user", text)
	}
}

func (s *Session) add(role, text string) {
	// A shortened user quote can lose a qualification or a negation.
	if text = strings.TrimSpace(text); text == "" || role == "user" && len([]rune(text)) > 1000 {
		return
	}
	if len(s.turns) == 48 {
		copy(s.turns, s.turns[1:])
		s.turns = s.turns[:47]
	}
	s.turns = append(s.turns, llm.Message{Role: role, Content: limit(text, 1000)})
}

// Close consolidates new dialogue once. Call with the daemon lifetime context
// from a worker after realtime has drained, since the connection has closed.
func (s *Session) Close(ctx context.Context, extractor *Extractor) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	turns := s.turns
	s.turns, s.response = nil, ""
	s.mu.Unlock()
	if extractor == nil {
		return nil
	}
	return extractor.Consolidate(ctx, s.Library, turns)
}
