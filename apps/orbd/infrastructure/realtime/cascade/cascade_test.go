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
	"orb.local/core/task"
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

func TestCascadeDoesNotPlayOutInterruptions(t *testing.T) {
	if caps := (&Provider{}).Capabilities(); caps.InterruptionPlaysOut {
		t.Fatal("cascade still declares that an interruption plays out")
	}
}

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

func TestSpeechStartedInterruptsWhenTheWindowEnds(t *testing.T) {
	window := realtime.DefaultArbitrationPolicy().Window()
	if window != 200*time.Millisecond {
		t.Fatalf("arbitration window = %s, want 200ms", window)
	}
	model := &blockingModel{started: make(chan struct{})}
	ear := &fakeEar{}
	session := openCascade(t, model, ear, holdSpeech{})
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseStarted)
	<-model.started
	ear.latest().events <- application.HearingEvent{Kind: application.SpeechStarted}
	started := time.Now()
	if sawInterrupt(t, session, window/2) {
		t.Fatal("speech onset interrupted before the 200ms window ended")
	}
	done := waitEvent(t, session, realtime.ResponseDone)
	if !done.Interrupted {
		t.Fatal("live reply was still playing after the window")
	}
	if elapsed := time.Since(started); elapsed > window+400*time.Millisecond {
		t.Fatalf("interrupt took %s after SpeechStarted, want the 200ms window", elapsed)
	}
}

func TestBackchannelDoesNotInterruptLiveReply(t *testing.T) {
	window := realtime.DefaultArbitrationPolicy().Window()
	model := &blockingModel{started: make(chan struct{})}
	ear := &fakeEar{}
	session := openCascade(t, model, ear, holdSpeech{})
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseStarted)
	<-model.started
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechPartial, Text: "uh-huh"}
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "uh-huh"}
	if sawInterrupt(t, session, window+80*time.Millisecond) {
		t.Fatal("backchannel interrupted the live reply")
	}
}

func sawInterrupt(t *testing.T, session realtime.Session, wait time.Duration) bool {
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
				return true
			}
		case <-timer.C:
			return false
		}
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
	if err := session.SendText("another topic"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseDone)
	if strings.Contains(model.requests()[1].Messages[0].Content, "secret fact") {
		t.Fatal("old context persisted across turns")
	}
}

func openCascade(t *testing.T, model llm.Model, ear *fakeEar, voice frontendSpeech) realtime.Session {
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

// oneResult is a task manager with a single unheard completion. It exercises
// the real notification lease the runtime uses for result announcements.
type oneResult struct {
	mu    sync.Mutex
	task  task.Task
	heard bool
}

func (m *oneResult) Submit(context.Context, string, task.Origin, task.SubmitOptions) (task.Task, error) {
	return task.Task{}, errors.New("not used")
}
func (m *oneResult) Get(id task.ID) (task.Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.task.ID != id {
		return task.Task{}, false
	}
	return m.task, true
}
func (m *oneResult) List() []task.Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	return []task.Task{m.task}
}
func (*oneResult) Update(context.Context, task.ID, string) error { return nil }
func (*oneResult) Cancel(context.Context, task.ID) error         { return nil }
func (*oneResult) RespondPermission(context.Context, task.ID, string, task.Grant) error {
	return nil
}
func (*oneResult) RespondInput(context.Context, task.ID, string, string) error { return nil }
func (m *oneResult) MarkHeard(task.ID) {
	m.mu.Lock()
	m.heard = true
	m.mu.Unlock()
}
func (*oneResult) Subscribe(func(task.Event)) func() { return func() {} }

func (m *oneResult) ClaimNotifications(task.ClaimOptions) []task.ClaimedNotification {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.heard {
		return nil
	}
	return []task.ClaimedNotification{{Task: m.task, Token: "lease"}}
}
func (*oneResult) RenewNotification(task.ID, string) bool { return true }
func (*oneResult) ReleaseNotification(task.ID, string)    {}
func (*oneResult) MarkNotified(task.ID, string) error     { return nil }
func (m *oneResult) AcknowledgeNotification(task.ID, string) error {
	m.mu.Lock()
	m.heard = true
	m.task.Heard = true
	m.mu.Unlock()
	return nil
}

func TestCascadeTextOnlyAnswersBeforeReplayingAResult(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{Text: "删除会真正移除。", Done: true}},
		{{Text: "旧结果只说一遍。", Done: true}},
	}}
	provider := &Provider{model: model, ear: &fakeEar{}, voice: fakeSpeech{}, close: func() {}}
	mgr := &oneResult{task: task.Task{
		ID: "t1", Owner: "owner", ConversationID: "c", State: task.Completed, Result: "仓库里没有天问",
	}}
	rt, err := realtime.OpenRuntime(t.Context(), provider, realtime.Config{TextOnly: true, Language: "zh-Hans"}, mgr, realtime.RuntimeOptions{
		Owner: "owner", ConversationID: "c", Profile: realtime.Profile{Language: "zh-Hans"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	var mu sync.Mutex
	var got []realtime.Event
	go func() {
		for ev := range rt.Events() {
			mu.Lock()
			got = append(got, ev)
			mu.Unlock()
		}
	}()
	if err := rt.SendText("删除是不是假的"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(model.requests()) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(1200 * time.Millisecond)
	requests := model.requests()
	if len(requests) != 2 {
		t.Fatalf("model calls = %d, want the typed reply and one announcement", len(requests))
	}
	if !strings.Contains(requests[0].Messages[len(requests[0].Messages)-1].Content, "删除是不是假的") || len(requests[0].Tools) == 0 {
		t.Fatalf("first call was not the typed turn: %#v", requests[0].Messages)
	}
	if len(requests[1].Tools) != 0 || !strings.Contains(requests[1].Messages[len(requests[1].Messages)-1].Content, "仓库里没有天问") {
		t.Fatalf("announcement call = %#v", requests[1])
	}
	mgr.mu.Lock()
	heard := mgr.heard
	mgr.mu.Unlock()
	if !heard {
		t.Fatal("text-only announcement was not confirmed")
	}
	mu.Lock()
	defer mu.Unlock()
	var texts []string
	for _, ev := range got {
		if ev.Kind == realtime.ResponseText {
			texts = append(texts, ev.Text)
		}
	}
	joined := strings.Join(texts, "")
	answer := strings.Index(joined, "删除会真正移除")
	replay := strings.Index(joined, "旧结果只说一遍")
	if answer < 0 || replay < 0 || answer > replay {
		t.Fatalf("stage order = %q", joined)
	}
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
