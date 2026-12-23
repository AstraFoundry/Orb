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
	objectChecks   []llm.Request
	objectVerdicts []string
	// Result reporting is a separate, tool-free sampling step. Keep its
	// fixtures and verdicts independent from the action script.
	reports       []llm.Request
	reportScript  [][]llm.Delta
	reportReviews []llm.Request
	rejectReport  bool
	// Track readback vetoes separately from the planner. Tests of the
	// reviewer protocol supply adversarial decisions and verify its input.
	reviews  []llm.Request
	verdict  string
	verdicts []string
	mu       sync.Mutex
	calls    []llm.Request
	script   [][]llm.Delta
}

func (m *scriptModel) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	m.mu.Lock()
	if len(req.Tools) == 1 && req.Tools[0].Name == verifyObjectTool {
		m.objectChecks = append(m.objectChecks, req)
		verdict := `{"authority":"unconditional","decision":"accept"}`
		if _, ok := req.Tools[0].Parameters["properties"].(map[string]any)["reference"]; ok {
			verdict = `{"reference":"independent","authority":"unconditional","decision":"accept"}`
		}
		if len(m.objectVerdicts) > 0 {
			verdict, m.objectVerdicts = m.objectVerdicts[0], m.objectVerdicts[1:]
		}
		m.mu.Unlock()
		out := make(chan llm.Delta, 1)
		out <- llm.Delta{Done: true, Text: verdict}
		close(out)
		return out, nil
	}
	if len(req.Tools) == 0 && len(req.Messages) > 0 && strings.HasPrefix(req.Messages[0].Content, effectPrompt) {
		m.reports = append(m.reports, req)
		deltas := []llm.Delta{{Text: "Applied.", Done: true}}
		if len(m.reportScript) > 0 {
			deltas, m.reportScript = m.reportScript[0], m.reportScript[1:]
		}
		m.mu.Unlock()
		out := make(chan llm.Delta, len(deltas))
		for _, d := range deltas {
			out <- d
		}
		close(out)
		return out, nil
	}
	if len(req.Tools) == 1 && req.Tools[0].Name == "verify_drawing_report" {
		m.reportReviews = append(m.reportReviews, req)
		verdict := `{"supported":true}`
		if m.rejectReport {
			verdict = `{"supported":false}`
		}
		m.mu.Unlock()
		out := make(chan llm.Delta, 1)
		out <- llm.Delta{Done: true, Text: verdict}
		close(out)
		return out, nil
	}
	if len(req.Tools) == 1 && req.Tools[0].Name == readbackTool {
		m.reviews = append(m.reviews, req)
		verdict := m.verdict
		if len(m.verdicts) > 0 {
			verdict, m.verdicts = m.verdicts[0], m.verdicts[1:]
		}
		m.mu.Unlock()
		if verdict == "" {
			verdict = `{"decision":"release"}`
		}
		out := make(chan llm.Delta, 1)
		out <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{Name: readbackTool, ID: "verdict", Arguments: verdict}}}
		close(out)
		return out, nil
	}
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
	model := &scriptModel{script: [][]llm.Delta{{{Text: "Hello.", Done: true}}, {{Text: `{"listening":true}`, Done: true}}}}
	ear := &fakeEar{}
	session := openCascade(t, model, ear, holdSpeech{})
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, session, realtime.ResponseAudio)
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
	model := &scriptModel{script: [][]llm.Delta{{{Text: "Okay.", Done: true}}, {{Text: "New topic.", Done: true}}}}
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

func TestAcceptedTaskWaitsForWorkerEvidence(t *testing.T) {
	for _, preamble := range []string{"", "I'll check."} {
		model := &scriptModel{script: [][]llm.Delta{
			{{Text: preamble, ToolCalls: []llm.ToolCall{{ID: "start", Name: realtime.ToolSpawnThinking, Arguments: "{}"}}}},
			{{Text: "The worker has finished.", Done: true}},
		}}
		session := openCascade(t, model, &fakeEar{}, fakeSpeech{})
		if err := session.SendText("Ask for an independent review."); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, session, realtime.ToolCall)
		if err := session.RespondTool("start", `{"accepted":true,"task_id":"t1","state":"queued"}`); err != nil {
			t.Fatal(err)
		}
		if preamble == "" {
			waitEvent(t, session, realtime.ResponseText)
		}
		done := waitEvent(t, session, realtime.ResponseDone)
		if done.Interrupted || len(model.requests()) != 1 {
			t.Fatal("acceptance triggered premature synthesis")
		}
	}
}

func TestStageSpeechKeepsFullTranscript(t *testing.T) {
	const full = "One. Two. Three."
	model := &scriptModel{script: [][]llm.Delta{{{Text: full, Done: true}}}}
	s := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if err := s.SendText("Summarize"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	var audio int
	var text string
	for {
		select {
		case <-deadline:
			t.Fatal("response stalled")
		case ev, ok := <-s.Events():
			if !ok {
				t.Fatal("session closed")
			}
			switch ev.Kind {
			case realtime.ResponseAudio:
				audio++
			case realtime.ResponseText:
				text += ev.Text
			case realtime.ResponseDone:
				if text != full || audio != 2 || ev.Interrupted {
					t.Fatalf("text %q, audio %d, interrupted %v", text, audio, ev.Interrupted)
				}
				return
			}
		}
	}
}

func TestPostedNoteDoesNotRepeat(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{ToolCalls: []llm.ToolCall{{ID: "post", Name: realtime.ToolPostNote, Arguments: "{}"}}}}}}
	s := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if err := s.SendText("Explain"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, s, realtime.ToolCall)
	if err := s.RespondTool("post", `{"posted":true,"say":"Short summary."}`); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != "Short summary." {
		t.Fatal("wrong summary")
	}
	if done := waitEvent(t, s, realtime.ResponseDone); done.Interrupted || len(model.requests()) != 1 {
		t.Fatal("posted note was regenerated")
	}
}

func TestShortTypedWorkerReportPreserved(t *testing.T) {
	const report = "Reviewed. Return None for empty input. Test: assert mean([]) is None."
	model := &scriptModel{script: [][]llm.Delta{{{Text: "Acknowledged.", Done: true}}}}
	provider := &Provider{model: model, ear: &fakeEar{}, voice: fakeSpeech{}, close: func() {}}
	mgr := &oneResult{task: task.Task{ID: "r", Owner: "owner", ConversationID: "c", Origin: task.FromTyped, State: task.Completed, Agents: []string{"worker"}, Result: report}}
	rt, err := realtime.OpenRuntime(t.Context(), provider, realtime.Config{TextOnly: true}, mgr, realtime.RuntimeOptions{Owner: "owner", ConversationID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.SendText("Review"); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(4 * time.Second)
	var answer, update string
	for {
		select {
		case <-timeout:
			t.Fatal("report not acknowledged")
		case ev, ok := <-rt.Events():
			if !ok {
				t.Fatal("session closed")
			}
			if ev.Kind == realtime.ResponseText {
				if ev.DeliveryID == "" {
					answer += ev.Text
				} else {
					update += ev.Text
				}
			}
			if ev.Kind == realtime.DeliveryChanged && ev.Delivery.State == realtime.DeliveryHeard {
				if answer != "Acknowledged." || update != report || len(model.requests()) != 1 {
					t.Fatalf("answer %q, report %q", answer, update)
				}
				return
			}
		}
	}
}

func TestSpokenWorkerNamesReachModelUnchanged(t *testing.T) {
	for _, tc := range []struct{ text, answer string }{
		{"请OpenClaw独立检查", "Which connected worker do you mean?"},
		{"帮我找 OpenClaw 的图标", "Which desktop is the icon on?"},
		{"Ask OpenCode to review OpenClaw", "What should the review cover?"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{{{Text: tc.answer, Done: true}}}}
			ear := &fakeEar{}
			p := NewCustom(model, ear, fakeSpeech{})
			defer p.Close()
			profile := realtime.Profile{Language: "en", Tasks: true, Hands: []string{"OpenCode", "Claude Code"}}
			s, err := p.Open(t.Context(), realtime.Config{
				Hands: profile.Hands, Instructions: realtime.BuildInstructions(profile),
				Tools: []realtime.Tool{{Name: realtime.ToolSpawnThinking}},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: tc.text}
			if got := waitEvent(t, s, realtime.ResponseText); got.Text != tc.answer {
				t.Fatalf("model answer replaced with %q", got.Text)
			}
			waitEvent(t, s, realtime.ResponseDone)
			reqs := model.requests()
			if len(reqs) != 1 {
				t.Fatalf("expected one inference, got %d", len(reqs))
			}
			messages := reqs[0].Messages
			if messages[len(messages)-1].Content != tc.text || !strings.Contains(messages[0].Content, "OpenCode") ||
				!strings.Contains(messages[0].Content, "shared prefix or similar sound") {
				t.Fatal("missing transcript, worker context or clarification instruction")
			}
		})
	}
}

func TestUnknownSpokenWorkerProposalRejected(t *testing.T) {
	const question = "Which available worker should I use?"
	model := &scriptModel{script: [][]llm.Delta{
		{{ToolCalls: []llm.ToolCall{{ID: "worker", Name: realtime.ToolSpawnThinking, Arguments: `{"mode":"work","request":"Ask OpenClaw to review the patch.","action":{"objective":"Review the patch","worker":"OpenClaw"}}`}}}},
		{{Text: question, Done: true}},
	}}
	ear := &fakeEar{}
	p := NewCustom(model, ear, fakeSpeech{})
	defer p.Close()
	rt, err := realtime.OpenRuntime(t.Context(), p, realtime.Config{Language: "en"}, &oneResult{heard: true}, realtime.RuntimeOptions{
		Owner: "owner", Arbitration: realtime.DefaultArbitrationPolicy(),
		Profile: realtime.Profile{Language: "en", Hands: []string{"OpenCode"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Ask OpenClaw to review the patch."}
	timeout := time.After(3 * time.Second)
	var spoken string
	for {
		select {
		case <-timeout:
			t.Fatal("missing clarification")
		case e, ok := <-rt.Events():
			if !ok || e.Kind == realtime.Error {
				t.Fatal("voice failed", e.Text)
			}
			if e.Kind == realtime.ResponseText {
				spoken += e.Text
			}
			if e.Kind == realtime.ResponseDone {
				reqs := model.requests()
				if spoken != question || len(reqs) != 2 {
					t.Fatal("missing model clarification", spoken)
				}
				messages := reqs[1].Messages
				if last := messages[len(messages)-1]; last.Role != "tool" || !strings.Contains(last.Content, "agent is not ready") {
					t.Fatal("missing exact worker rejection")
				}
				return
			}
		}
	}
}

func TestOnlyPreparedAnnouncementsBypassInference(t *testing.T) {
	const prepared, generated = "Report verified.", "What should I do next?"
	model := &scriptModel{script: [][]llm.Delta{{{Text: generated, Done: true}}}}
	s := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if _, err := s.(*session).SpeakPrepared(t.Context(), prepared); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != prepared || len(model.requests()) != 0 {
		t.Fatal("prepared announcement was changed")
	}
	waitEvent(t, s, realtime.ResponseDone)
	if _, err := s.Speak(t.Context(), "Ask for the next step."); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != generated || len(model.requests()) != 1 {
		t.Fatal("ordinary announcement bypassed inference")
	}
}

func TestEmptyInitialCompletionRetriesOnce(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Done: true}}, {{Text: "Ready.", Done: true}}}}
	session := openCascade(t, model, &fakeEar{}, fakeSpeech{})
	if err := session.SendText("Hello"); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, session, realtime.ResponseText); got.Text != "Ready." {
		t.Fatal("missing reply")
	}
	if done := waitEvent(t, session, realtime.ResponseDone); done.Interrupted || len(model.requests()) != 2 {
		t.Fatal("expected one empty completion and one answer")
	}
}

func TestTypedMemoryWaitsForReceipt(t *testing.T) {
	for _, result := range []string{"updated", "rejected"} {
		model := &scriptModel{script: [][]llm.Delta{
			{{Text: `{"mode":"remember","memory_request":"Remember my preference for metric units."}`, Done: true}},
			{{Text: "Saved."}, {Done: true, ToolCalls: []llm.ToolCall{{ID: "save", Name: "memory", Arguments: `{"action":"append","document":"user","content":"Use metric units."}`}}}},
			{{Text: result, Done: true}},
		}}
		p := &Provider{model: model, ear: failingEar{}, voice: failingSpeech{}, close: func() {}}
		session, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "memory"}}})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if err := session.SendText("Remember my preference for metric units."); err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		calls := 0
		timeout := time.After(3 * time.Second)
	loop:
		for {
			select {
			case <-timeout:
				t.Fatal("no memory reply")
			case e := <-session.Events():
				switch e.Kind {
				case realtime.ResponseText:
					got.WriteString(e.Text)
				case realtime.ToolCall:
					calls++
					if got.Len() != 0 || e.Tool != "memory" || e.SelectedMode != "remember" || !realtime.MemoryScopeAllows(e.SelectedMode, e.Tool, []byte(e.Arguments)) {
						t.Fatal("premature confirmation")
					}
					if err := session.RespondTool(e.CallID, `{"status":"`+result+`"}`); err != nil {
						t.Fatal(err)
					}
				case realtime.ResponseDone:
					break loop
				}
			}
		}
		reqs := model.requests()
		if calls != 1 || len(reqs) != 3 || len(reqs[2].Tools) != 0 || !strings.Contains(reqs[2].Messages[1].Content, `"status":"`+result+`"`) {
			t.Fatal("missing scoped dispatch or receipt")
		}
		if got.String() != result {
			t.Fatalf("wrong receipt: %q", got.String())
		}
	}
}

func TestBoundAudioCannotCrossSuspension(t *testing.T) {
	s := openCascade(t, &scriptModel{}, &fakeEar{}, fakeSpeech{}).(*session)
	old := s.BindAudio()
	if err := s.DiscardInput(); err != nil {
		t.Fatal(err)
	}
	if err := old([]byte{1, 2}); !errors.Is(err, context.Canceled) {
		t.Fatal("old microphone still admitted input", err)
	}
	if err := s.SendAudio([]byte{1, 2}); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeCarriesFinalWhileGeneratedAudioDrains(t *testing.T) {
	ear := &fakeEar{}
	m := &scriptModel{script: [][]llm.Delta{{{Text: "Hello.", Done: true}}, {{Text: `{"listening":true}`, Done: true}}, {{Text: "Now listening.", Done: true}}}}
	p := NewCustom(m, ear, fakeSpeech{})
	defer p.Close()
	r, err := realtime.OpenRuntime(t.Context(), p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	next := func(kind realtime.EventKind) realtime.Event {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.PlaybackFlush || ev.Kind == realtime.Error {
					t.Fatalf("unexpected event: %+v", ev)
				}
				if ev.Kind == kind {
					return ev
				}
			case <-deadline:
				t.Fatalf("no %v", kind)
			}
		}
	}
	if err := r.SendText("Say hello."); err != nil {
		t.Fatal(err)
	}
	id := next(realtime.ResponseAudio).ResponseID
	if err := r.PlaybackStarted(id); err != nil {
		t.Fatal(err)
	}
	next(realtime.ResponseDone)
	stream := ear.latest()
	voice := func(text string) {
		stream.events <- application.HearingEvent{Kind: application.SpeechStarted, TracksSustain: true}
		stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: text}
	}
	voice("啊哼。")
	next(realtime.PlaybackUnduck)
	if err := r.PlaybackCompleted(id); err != nil {
		t.Fatal(err)
	}
	voice("Okay.")
	next(realtime.ResponseDone)
	calls := m.requests()
	if len(calls) != 3 || len(calls[1].Tools) != 0 || calls[2].Messages[len(calls[2].Messages)-1].Content != "Okay." {
		t.Fatal("backchannel triggered a reply or idle speech was suppressed")
	}
}

func TestStopAfterTranscriptBeforeGeneration(t *testing.T) {
	ear := &fakeEar{}
	m := &scriptModel{script: [][]llm.Delta{{{Text: "Ready.", Done: true}}}}
	p := NewCustom(m, ear, fakeSpeech{})
	defer p.Close()
	starting, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	p.Page = func() string { once.Do(func() { close(starting); <-resume }); return "" }
	r, err := realtime.OpenRuntime(t.Context(), p, realtime.Config{}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Stale request"}
	select {
	case <-starting:
	case <-time.After(2 * time.Second):
		t.Fatal("no pending generation")
	}
	if err := r.Interrupt(); err != nil {
		t.Fatal(err)
	}
	release()
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "New request"}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal(ev)
			}
			if ev.Kind == realtime.ResponseDone {
				reqs := m.requests()
				if len(reqs) != 1 || reqs[0].Messages[len(reqs[0].Messages)-1].Content != "New request" {
					t.Fatal("interrupted request reached model")
				}
				return
			}
		case <-deadline:
			t.Fatal("no replacement after stop")
		}
	}
}

type interruptedSpeech struct{ calls int }

func (v *interruptedSpeech) Speak(ctx context.Context, _ string, _ application.Language, _ string) (<-chan []float32, error) {
	v.calls++
	out := make(chan []float32, 1)
	out <- []float32{0.25}
	if v.calls == 1 {
		application.ReportSpeechError(ctx, errors.New("unexpected end"))
	}
	close(out)
	return out, nil
}
func TestPartialSpeechCannotPopulatePointCue(t *testing.T) {
	v := &interruptedSpeech{}
	s := openCascade(t, &scriptModel{}, &fakeEar{}, v).(*session)
	say := func() error {
		parts := make(chan string, 1)
		parts <- s.pointCue()
		close(parts)
		return s.synthesize(t.Context(), "cue", parts)
	}
	if err := say(); err == nil || len(s.pointAudio) != 0 || v.calls != 1 {
		t.Fatal("partial cue cached or retried")
	}
	if err := say(); err != nil || len(s.pointAudio) == 0 || v.calls != 2 {
		t.Fatal("next cue did not recover")
	}
	if err := say(); err != nil || v.calls != 2 {
		t.Fatal("complete cue not reused")
	}
}
