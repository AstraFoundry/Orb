package speech

import (
	"context"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/qta/qt"
)

type fakeEar struct {
	mu      sync.Mutex
	current *fakeStream
}

func (e *fakeEar) Open(context.Context, application.Language) (application.HearingStream, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = &fakeStream{events: make(chan application.HearingEvent, 4)}
	return e.current, nil
}

func (e *fakeEar) latest() *fakeStream {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.current
}

type fakeStream struct {
	events chan application.HearingEvent
}

func (s *fakeStream) Feed([]float32)                          {}
func (s *fakeStream) Events() <-chan application.HearingEvent { return s.events }
func (s *fakeStream) Close() error                            { return nil }

type holdSpeech struct{}

func (holdSpeech) Speak(ctx context.Context, _ string, _ application.Language, _ string) (<-chan []float32, error) {
	out := make(chan []float32, 1)
	out <- []float32{0.25, -0.25}
	go func() {
		<-ctx.Done()
		close(out)
	}()
	return out, nil
}

type scriptModel struct {
	mu     sync.Mutex
	calls  []llm.Request
	script [][]llm.Delta
}

func (m *scriptModel) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	m.mu.Lock()
	m.calls = append(m.calls, req)
	var deltas []llm.Delta
	if len(m.script) > 0 {
		deltas, m.script = m.script[0], m.script[1:]
	}
	m.mu.Unlock()
	out := make(chan llm.Delta, len(deltas)+1)
	for _, delta := range deltas {
		out <- delta
	}
	close(out)
	return out, nil
}

func (m *scriptModel) requests() []llm.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]llm.Request(nil), m.calls...)
}

func openSpokenResponse(t *testing.T) (realtime.Session, *fakeEar, *scriptModel) {
	t.Helper()
	model := &scriptModel{script: [][]llm.Delta{
		{{Text: "Hello!", Done: true}},
		{{Text: "Okay.", Done: true}},
	}}
	ear := &fakeEar{}
	provider := cascade.QTAProvider(model, ear, holdSpeech{})
	session, err := provider.Open(t.Context(), realtime.Config{
		Language: "en",
		Tools:    []realtime.Tool{{Name: "get_current_time", Description: "Now", Parameters: map[string]any{"type": "object"}}},
	})
	qt.NoError(t, "open", err)
	t.Cleanup(func() { _ = session.Close() })
	qt.NoError(t, "SendText", session.SendText("hello"))
	waitEvent(t, session, realtime.ResponseAudio)
	qt.Equal(t, "one in-flight response", len(model.requests()), 1)
	return session, ear, model
}

func waitEvent(t *testing.T, session realtime.Session, kind realtime.EventKind) realtime.Event {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session event stream closed")
			}
			if ev.Kind == kind {
				return ev
			}
			if ev.Kind == realtime.Error {
				t.Fatal(ev.Text)
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", kind)
		}
	}
}

func rejectInterrupt(t *testing.T, session realtime.Session, wait time.Duration) {
	t.Helper()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session event stream closed")
			}
			if ev.Kind == realtime.Error {
				t.Fatal(ev.Text)
			}
			if ev.Kind == realtime.ResponseDone && ev.Interrupted {
				t.Fatalf("live response aborted: %+v", ev)
			}
		case <-timer.C:
			return
		}
	}
}

func requireWindow(t *testing.T) time.Duration {
	t.Helper()
	window := realtime.DefaultArbitrationPolicy().Window()
	qt.True(t, "arbitration window", window >= 100*time.Millisecond)
	return window
}
