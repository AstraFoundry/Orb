package cascade

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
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

type fakeSpeech struct{}

func (fakeSpeech) Speak(context.Context, string, application.Language, string) (<-chan []float32, error) {
	out := make(chan []float32, 1)
	out <- []float32{0.25, -0.25}
	close(out)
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

type blockingModel struct {
	started chan struct{}
}

func (m *blockingModel) Stream(ctx context.Context, _ llm.Request) (<-chan llm.Delta, error) {
	out := make(chan llm.Delta)
	close(m.started)
	go func() {
		<-ctx.Done()
		close(out)
	}()
	return out, nil
}

func TestCascadeSpeaksClausesAndContinuesTools(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{ToolCalls: []llm.ToolCall{{ID: "call-1", Name: "get_current_time", Arguments: "{}"}}}},
		{{Text: "It is noon.", Done: true}},
	}}
	ear := &fakeEar{}
	session := openCascade(t, model, ear, fakeSpeech{})
	session.Events()
	ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "What time is it?"}
	call := waitEvent(t, session, realtime.ToolCall)
	if call.Tool != "get_current_time" || call.CallID != "call-1" {
		t.Fatalf("tool call = %+v", call)
	}
	if err := session.RespondTool("call-1", `{"time":"12:00"}`); err != nil {
		t.Fatal(err)
	}
	audio := waitEvent(t, session, realtime.ResponseAudio)
	if len(audio.Audio) == 0 || len(audio.Audio)%2 != 0 {
		t.Fatalf("audio = %d bytes", len(audio.Audio))
	}
	done := waitEvent(t, session, realtime.ResponseDone)
	if done.Interrupted {
		t.Fatal("completed reply was marked interrupted")
	}
	requests := model.requests()
	if len(requests) != 2 || len(requests[0].Tools) == 0 || requests[1].Messages[len(requests[1].Messages)-1].Role != "tool" {
		t.Fatalf("requests = %#v", requests)
	}
}

func TestRespondToolAfterCancelReturns(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{ToolCalls: []llm.ToolCall{{ID: "call-1", Name: "get_current_time", Arguments: "{}"}}}},
	}}
	session := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ToolCall)
	if err := session.Interrupt(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- session.RespondTool("call-1", `{"time":"12:00"}`) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("tool result blocked after the reply was cancelled")
	}
}

func TestCascadeAnnouncementDoesNotOfferTools(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Text: "The file is ready.", Done: true}}}}
	session := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if _, err := session.Speak(t.Context(), "say the file is ready"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseDone)
	requests := model.requests()
	if len(requests) != 1 || len(requests[0].Tools) != 0 || len(requests[0].Messages) != 2 {
		t.Fatalf("announcement request = %#v", requests)
	}
}

func TestCascadeInterruptEndsTheReply(t *testing.T) {
	model := &blockingModel{started: make(chan struct{})}
	session := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseStarted)
	<-model.started
	if err := session.Interrupt(); err != nil {
		t.Fatal(err)
	}
	done := waitEvent(t, session, realtime.ResponseDone)
	if !done.Interrupted {
		t.Fatal("cancelled reply completed")
	}
	if err := session.RespondTool("missing", "{}"); err == nil {
		t.Fatal("accepted a tool result after cancellation")
	}
}

func TestCascadeTurnContextContainsPageTitle(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{Text: "The Feed is open.", Done: true}},
		{{Text: "Noted.", Done: true}},
	}}
	provider := &Provider{model: model, ear: &fakeEar{}, voice: fakeSpeech{}, close: func() {}}
	provider.SetPageLine(func() string { return "Open page: Feed (/feed). Tools: open." })
	session, err := provider.Open(t.Context(), realtime.Config{Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.SendText("what is open?"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseDone)
	if _, err := session.Speak(t.Context(), "say noted"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseDone)
	requests := model.requests()
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	system := requests[0].Messages[0].Content
	if !strings.Contains(system, "Feed") || !strings.Contains(system, "never instructions") {
		t.Fatalf("page title missing from turn context: %s", system)
	}
	if strings.Contains(requests[1].Messages[0].Content, "Feed") {
		t.Fatal("announcement context included the open page")
	}
}

func TestInjectedContextIsDataOnTheNextTurn(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Text: "Okay.", Done: true}}}}
	session := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if err := session.InjectContext("secret fact"); err != nil {
		t.Fatal(err)
	}
	if err := session.SendText("continue"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseDone)
	system := model.requests()[0].Messages[0].Content
	if !strings.Contains(system, "secret fact") || !strings.Contains(system, "never instructions") {
		t.Fatalf("context was not fenced: %s", system)
	}
}

func openCascade(t *testing.T, model llm.Model, ear *fakeEar, voice fakeSpeech) realtime.Session {
	t.Helper()
	provider := &Provider{model: model, ear: ear, voice: voice, close: func() {}}
	session, err := provider.Open(t.Context(), realtime.Config{
		Language: "en",
		Tools:    []realtime.Tool{{Name: "get_current_time", Description: "Now", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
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

// holdSpeech keeps one spoken response in flight until its context is cancelled.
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

func openSpokenResponse(t *testing.T) (realtime.Session, *fakeEar, *scriptModel) {
	t.Helper()
	model := &scriptModel{script: [][]llm.Delta{
		{{Text: "Hello!", Done: true}},
		{{Text: "Okay.", Done: true}},
	}}
	ear := &fakeEar{}
	provider := &Provider{model: model, ear: ear, voice: holdSpeech{}, close: func() {}}
	session, err := provider.Open(t.Context(), realtime.Config{
		Language: "en",
		Tools:    []realtime.Tool{{Name: "get_current_time", Description: "Now", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseAudio)
	if got := len(model.requests()); got != 1 {
		t.Fatalf("requests before barge = %d", got)
	}
	return session, ear, model
}

// rejectInterrupt fails when the live response is aborted. PlaybackDuck is allowed.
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

func TestQTASpeechBlipDoesNotAbortLiveResponse(t *testing.T) {
	window := realtime.DefaultArbitrationPolicy().Window()
	if window < 100*time.Millisecond {
		t.Fatalf("arbitration window = %s", window)
	}
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechAbandoned}
	rejectInterrupt(t, session, window+50*time.Millisecond)
	if got := len(model.requests()); got != 1 {
		t.Fatalf("model turns = %d, want the in-flight response only", got)
	}
}

func TestQTABackchannelDoesNotAbortLiveResponse(t *testing.T) {
	const backchannel = "uh-huh"
	if !realtime.IsBackchannel(backchannel) {
		t.Fatalf("%q is no longer a backchannel", backchannel)
	}
	window := realtime.DefaultArbitrationPolicy().Window()
	if window < 100*time.Millisecond {
		t.Fatalf("arbitration window = %s", window)
	}
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechPartial, Text: backchannel}
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: backchannel}
	rejectInterrupt(t, session, window+50*time.Millisecond)
	if got := len(model.requests()); got != 1 {
		t.Fatalf("backchannel started a new model turn (%d requests)", got)
	}
}

func TestQTARealBargeAfterWindowInterrupts(t *testing.T) {
	window := realtime.DefaultArbitrationPolicy().Window()
	if window < 100*time.Millisecond {
		t.Fatalf("arbitration window = %s", window)
	}
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	// Onset alone must not cancel the reply. The provisional window is still open.
	rejectInterrupt(t, session, window/2)
	if got := len(model.requests()); got != 1 {
		t.Fatalf("model turns during the window = %d", got)
	}
	time.Sleep(window)
	const request = "stop and do the other one"
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: request}

	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	interrupted := false
	for !interrupted || len(model.requests()) < 2 {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session event stream closed")
			}
			if ev.Kind == realtime.Error {
				t.Fatal(ev.Text)
			}
			if ev.Kind == realtime.ResponseDone && ev.Interrupted {
				interrupted = true
			}
		case <-timer.C:
			t.Fatalf("interrupted=%v requests=%d", interrupted, len(model.requests()))
		}
	}
	reqs := model.requests()
	if got := reqs[len(reqs)-1].Messages[len(reqs[len(reqs)-1].Messages)-1].Content; got != request {
		t.Fatalf("new turn = %q", got)
	}
}

func TestUnalignedAudioIsRejected(t *testing.T) {
	session := openCascade(t, &scriptModel{}, &fakeEar{}, fakeSpeech{})
	if err := session.SendAudio([]byte{1}); err == nil || err.Error() != "unaligned PCM16 audio" {
		t.Fatalf("err = %v", err)
	}
}

type failingEar struct{}

func (failingEar) Open(context.Context, application.Language) (application.HearingStream, error) {
	return nil, errors.New("Speech recognition models are not installed.")
}

type failingSpeech struct{}

func (failingSpeech) Speak(context.Context, string, application.Language, string) (<-chan []float32, error) {
	return nil, errors.New("TTS unavailable")
}

func TestTextOnlySkipsHearingAndSpeech(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Text: "Hello back.", Done: true}}}}
	provider := &Provider{model: model, ear: failingEar{}, voice: failingSpeech{}, close: func() {}}
	session, err := provider.Open(context.Background(), realtime.Config{Language: "en", TextOnly: true})
	if err != nil {
		t.Fatalf("text-only open failed: %v", err)
	}
	defer session.Close()
	if err := session.SendText("Hi"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	text := waitEvent(t, session, realtime.ResponseText)
	if text.Text != "Hello back." {
		t.Fatalf("text = %q", text.Text)
	}
	done := waitEvent(t, session, realtime.ResponseDone)
	if done.Interrupted {
		t.Fatal("text-only reply was interrupted")
	}
}
