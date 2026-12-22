package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/task"
)

type fakeVoice struct {
	Config
	Session *fakeSession
}

func (p *fakeVoice) ID() string       { return "fake" }
func (p *fakeVoice) Configured() bool { return true }
func (p *fakeVoice) Capabilities() Capabilities {
	return Capabilities{ContextOnlyItems: true, InputSampleRate: 16000, OutputSampleRate: 24000}
}
func (p *fakeVoice) Open(_ context.Context, config Config) (Session, error) {
	p.Config = config
	return p.Session, nil
}

type fakeSession struct {
	classify func(context.Context, string) bool
	updates  []string
	events   chan Event
	spoken   chan string
	reply    chan string
	sounds   chan []byte
	clears   int
	textErr  error
}

func newVoice() *fakeVoice {
	return &fakeVoice{Session: &fakeSession{
		events: make(chan Event, 64), spoken: make(chan string, 8),
		reply: make(chan string, 8), sounds: make(chan []byte, 8),
	}}
}

func (s *fakeSession) Events() <-chan Event     { return s.events }
func (*fakeSession) Close() error               { return nil }
func (s *fakeSession) SendAudio(b []byte) error { s.sounds <- b; return nil }
func (*fakeSession) SendImage([]byte) error     { return nil }
func (s *fakeSession) InjectContext(text string) error {
	s.updates = append(s.updates, text)
	return nil
}
func (s *fakeSession) SendText(string) error { return s.textErr }
func (s *fakeSession) Speak(_ context.Context, text string) (string, error) {
	s.spoken <- text
	return "announcement", nil
}
func (s *fakeSession) RespondTool(_ string, result string) error { s.reply <- result; return nil }
func (*fakeSession) Interrupt() error                            { return nil }
func (s *fakeSession) DiscardInput() error                       { s.clears++; return nil }

func openTest(t *testing.T, p *fakeVoice, manager task.Manager, options RuntimeOptions) *Runtime {
	t.Helper()
	return openConfigured(t, p, manager, Config{}, options)
}

func openConfigured(t *testing.T, p *fakeVoice, manager task.Manager, cfg Config, options RuntimeOptions) *Runtime {
	t.Helper()
	r, err := OpenRuntime(t.Context(), p, cfg, manager, options)
	requireOK(t, err)
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func eventWhere(t *testing.T, events <-chan Event, match func(Event) bool) Event {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("voice event stream closed")
			}
			if match(ev) {
				return ev
			}
		case <-timer.C:
			t.Fatal("timed out waiting for a voice event")
		}
	}
}

func kind(t *testing.T, r *Runtime, wanted EventKind) Event {
	t.Helper()
	return eventWhere(t, r.Events(), func(ev Event) bool { return ev.Kind == wanted })
}

func deliveryState(t *testing.T, r *Runtime, wanted DeliveryState) Event {
	t.Helper()
	return eventWhere(t, r.Events(), func(ev Event) bool {
		return ev.Kind == DeliveryChanged && ev.Delivery.State == wanted
	})
}

func readValue[T any](t *testing.T, values <-chan T) T {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for provider command")
		var zero T
		return zero
	}
}

func noValue[T any](t *testing.T, values <-chan T) {
	t.Helper()
	select {
	case value := <-values:
		t.Fatalf("unexpected provider command %v", value)
	case <-time.After(160 * time.Millisecond):
	}
}

func TestDeliveryWaitsForForegroundAudioAndMatchingReceipt(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	s := p.Session
	requireOK(t, r.SendText("hello"))
	requireOK(t, r.Enqueue(Delivery{ID: "notice", Text: "a notification", Urgent: true}))
	s.events <- Event{Kind: ResponseStarted, ResponseID: "foreground"}
	s.events <- Event{Kind: ResponseAudio, ResponseID: "foreground", Audio: []byte{1, 2}}
	s.events <- Event{Kind: ResponseDone, ResponseID: "foreground"}
	kind(t, r, ResponseDone)
	noValue(t, s.spoken)
	requireOK(t, r.PlaybackCompleted("foreground")) // No start receipt yet.
	requireOK(t, r.PlaybackStarted("foreground"))
	requireOK(t, r.PlaybackCompleted("wrong"))
	noValue(t, s.spoken)
	requireOK(t, r.PlaybackCompleted("foreground"))

	ev := deliveryState(t, r, DeliveryAccepted)
	if ev.DeliveryID != "notice" || ev.ResponseID != "announcement" {
		t.Fatalf("wrong delivery correlation: %+v", ev)
	}
	if !strings.Contains(readValue(t, s.spoken), "a notification") {
		t.Fatal("announcement dropped its source")
	}
	s.events <- Event{Kind: ResponseAudio, ResponseID: ev.ResponseID, Audio: []byte{1, 2}}
	kind(t, r, ResponseAudio)
	requireOK(t, r.PlaybackStarted(ev.ResponseID))
	deliveryState(t, r, DeliveryStarted)
	requireOK(t, r.PlaybackCompleted(ev.ResponseID))
	s.events <- Event{Kind: ResponseDone, ResponseID: ev.ResponseID}
	deliveryState(t, r, DeliveryCompleted)
	deliveryState(t, r, DeliveryHeard)
}

func TestBargeInFlushesAndNeverReplaysStartedDelivery(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	s := p.Session
	requireOK(t, r.Enqueue(Delivery{ID: "notice", Text: "a notification", Urgent: true}))
	deliveryState(t, r, DeliveryAccepted)
	readValue(t, s.spoken)
	s.events <- Event{Kind: ResponseAudio, ResponseID: "announcement", Audio: []byte{1, 2}}
	kind(t, r, ResponseAudio)
	requireOK(t, r.PlaybackStarted("announcement"))
	s.events <- Event{Kind: SpeechStarted}
	ev := kind(t, r, PlaybackFlush)
	if ev.DeliveryID != "notice" || ev.ResponseID != "announcement" {
		t.Fatalf("wrong barge-in response: %+v", ev)
	}
	deliveryState(t, r, DeliveryDropped)
	kind(t, r, SpeechStarted)
	if err := r.SendText("busy"); !errors.Is(err, ErrInputBusy) {
		t.Fatalf("typed input during live speech: %v", err)
	}
	s.events <- Event{Kind: ResponseAudio, ResponseID: "announcement", Audio: []byte{1, 2}}
	s.events <- Event{Kind: SpeechStopped, Abandoned: true}
	kind(t, r, SpeechStopped)
	requireOK(t, r.PlaybackCompleted("announcement"))
	noValue(t, s.spoken)
}

func TestInputSuspensionComposesAndExpires(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	requireOK(t, r.SuspendInput("dictation", time.Minute))
	requireOK(t, r.SuspendInput("dictation", time.Minute))
	requireOK(t, r.SuspendInput("meeting", 100*time.Millisecond))
	requireOK(t, r.ResumeInput("dictation"))
	requireOK(t, r.SendAudio([]byte{1, 2}))
	noValue(t, p.Session.sounds)
	requireOK(t, r.SendAudio([]byte{3, 4}))
	if got := readValue(t, p.Session.sounds); got[0] != 3 || p.Session.clears != 1 {
		t.Fatalf("PCM %v, discards %d", got, p.Session.clears)
	}
}

type managerFake struct {
	task.Manager
	mu          sync.Mutex
	tasks       []task.Task
	permissions chan string
}

func (m *managerFake) List() []task.Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]task.Task(nil), m.tasks...)
}

func (m *managerFake) Get(id task.ID) (task.Task, bool) {
	for _, item := range m.List() {
		if item.ID == id {
			return item, true
		}
	}
	return task.Task{}, false
}

func (*managerFake) Subscribe(func(task.Event)) func() { return func() {} }

func (m *managerFake) RespondPermission(_ context.Context, _ task.ID, id string, _ task.Grant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tasks {
		if p := m.tasks[i].Permission; p != nil && p.ID == id {
			m.tasks[i].Permission = nil
		}
	}
	m.permissions <- id
	return nil
}

func requestPermission(s *fakeSession, response, call, args string) {
	s.events <- Event{Kind: ToolCall, ResponseID: response, CallID: call, Tool: ToolRespondPermission, Arguments: args}
}

func TestPermissionWaitsForRealTranscriptAndReusesReceipt(t *testing.T) {
	m := &managerFake{permissions: make(chan string, 3), tasks: []task.Task{
		{ID: "first", Owner: "owner", ConversationID: "c", State: task.Running, Permission: &task.Permission{ID: "op-1", Title: "First operation"}},
		{ID: "second", Owner: "owner", ConversationID: "c", State: task.Running, Permission: &task.Permission{ID: "op-2", Title: "Second operation"}},
	}}
	p := newVoice()
	r := openTest(t, p, m, RuntimeOptions{Owner: "owner", ConversationID: "c"})
	requireOK(t, r.SuspendInput("setup", time.Minute))
	requireOK(t, r.ResumeInput("setup"))
	s := p.Session
	s.events <- Event{Kind: SpeechStarted}
	s.events <- Event{Kind: SpeechStopped}
	s.events <- Event{Kind: ResponseStarted, ResponseID: "voice"}
	requestPermission(s, "voice", "a", `{"decision":"task","permission_id":"op-1"}`)
	requestPermission(s, "voice", "b", `{"decision":"task"}`)
	requestPermission(s, "voice", "c", `{"decision":"always","permission_id":"op-2"}`)
	s.events <- Event{Kind: ResponseDone, ResponseID: "voice", AwaitingToolResponse: true}
	kind(t, r, ResponseDone)
	noValue(t, m.permissions)
	s.events <- Event{Kind: TranscriptFinal, Text: "Yes, allow the first operation for this task."}
	first, again, other := readValue(t, s.reply), readValue(t, s.reply), readValue(t, s.reply)
	if first != again || !strings.Contains(first, "op-1") || !strings.Contains(other, "another") {
		t.Fatalf("permission receipts: %s / %s / %s", first, again, other)
	}
	if id := readValue(t, m.permissions); id != "op-1" {
		t.Fatalf("resolved unexpected permission: %s", id)
	}
	noValue(t, m.permissions)
}

func TestSpawnThinkingSubmitsTheObjectiveAndDialogue(t *testing.T) {
	box := &taskBox{}
	p := newVoice()
	r := openTest(t, p, box, RuntimeOptions{Owner: "owner", ConversationID: "c", Cwd: "/work"})
	s := p.Session
	s.events <- Event{Kind: SpeechStarted}
	s.events <- Event{Kind: TranscriptFinal, Text: "Rename the settings file."}
	kind(t, r, TranscriptFinal)
	s.events <- Event{Kind: ResponseStarted, ResponseID: "voice"}
	kind(t, r, ResponseStarted)
	s.events <- Event{Kind: ToolCall, ResponseID: "voice", CallID: "spawn", Tool: ToolSpawnThinking, Arguments: `{"mode":"work","request":"Rename the settings file.","action":{"objective":"Rename settings.go to preferences.go"}}`}
	reply := readValue(t, s.reply)
	if !strings.Contains(reply, "task-1") {
		t.Fatalf("receipt = %s", reply)
	}
	if box.objective != "Rename settings.go to preferences.go" || !strings.Contains(box.conversation, "Rename the settings file.") || box.cwd != "/work" {
		t.Fatalf("submitted objective %q conversation %q cwd %q", box.objective, box.conversation, box.cwd)
	}
}

func TestResultIsHeardOnlyAfterTheMatchingPlaybackReceipt(t *testing.T) {
	box := &taskBox{tasks: []task.Task{{
		ID: "t1", Owner: "owner", ConversationID: "c", State: task.Completed, Result: "the file was renamed",
	}}}
	p := newVoice()
	r := openTest(t, p, box, RuntimeOptions{Owner: "owner", ConversationID: "c"})
	ev := deliveryState(t, r, DeliveryAccepted)
	spoken := readValue(t, p.Session.spoken)
	if !strings.Contains(spoken, "the file was renamed") || !strings.Contains(spoken, "finished task result") {
		t.Fatal("result announcement lost its instructions or text")
	}
	if len(p.Session.updates) != 0 {
		t.Fatal("unheard result entered user context")
	}
	p.Session.events <- Event{Kind: ResponseText, ResponseID: ev.ResponseID, Text: "Rename complete."}
	p.Session.events <- Event{Kind: ResponseAudio, ResponseID: ev.ResponseID, Audio: []byte{1, 2}}
	kind(t, r, ResponseAudio)
	requireOK(t, r.PlaybackStarted(ev.ResponseID))
	if !box.notified {
		t.Fatal("playback start did not checkpoint delivery")
	}
	requireOK(t, r.PlaybackCompleted(ev.ResponseID))
	p.Session.events <- Event{Kind: ResponseDone, ResponseID: ev.ResponseID}
	deliveryState(t, r, DeliveryHeard)
	if !box.heard {
		t.Fatal("playback completion did not confirm the result")
	}
	if got := p.Session.updates; len(got) != 1 || got[0] != "Background task update: Rename complete." {
		t.Fatalf("follow-up context: %v", got)
	}
}

// TestChineseTaskAnnouncementDoesNotAskForBothLanguages reproduces the
// bilingual repeat: a Simplified Chinese user hands off work, then hears the
// same result in English and Chinese. The spoken prompt was an English
// "finished task result" wrapper around "Completed task result:", and
// spawn_thinking listed English and Chinese preamble samples together, so
// the model read both.
func TestChineseTaskAnnouncementDoesNotAskForBothLanguages(t *testing.T) {
	box := &taskBox{tasks: []task.Task{{
		ID: "t1", Owner: "owner", ConversationID: "c", State: task.Completed, Result: "文件已经改好了",
	}}}
	p := newVoice()
	r := openTest(t, p, box, RuntimeOptions{
		Owner: "owner", ConversationID: "c",
		Profile: Profile{Language: "zh-Hans"},
	})
	deliveryState(t, r, DeliveryAccepted)
	spoken := readValue(t, p.Session.spoken)
	for _, english := range []string{"Completed task result", "finished task result", "This is a finished"} {
		if strings.Contains(spoken, english) {
			t.Errorf("Chinese result was wrapped in English %q:\n%s", english, spoken)
		}
	}
	if !strings.Contains(spoken, "文件已经改好了") {
		t.Fatalf("result missing from announcement: %s", spoken)
	}
	if !strings.Contains(spoken, "简体中文") || !strings.Contains(spoken, "不要翻译成英语") || !strings.Contains(spoken, "不要用两种语言各说一遍") {
		t.Fatalf("announcement does not lock a single Chinese telling: %s", spoken)
	}
	var spawn string
	for _, tool := range p.Tools {
		if tool.Name == ToolSpawnThinking {
			spawn = tool.Description
		}
	}
	if spawn == "" || strings.Contains(spawn, "我这就去办") || strings.Contains(spawn, "I'll get on that now") {
		t.Fatalf("preamble samples still invite both languages: %s", spawn)
	}
	if !strings.Contains(p.Instructions, "Speak only Simplified Chinese") || !strings.Contains(p.Instructions, "Do not follow it with the same point in another language") {
		t.Fatalf("system prompt does not forbid a second language: %s", p.Instructions)
	}
	_ = r
}

func TestTextOnlyResultWaitsForTheTypedReplyAndIsHeardOnce(t *testing.T) {
	p := newVoice()
	box := &taskBox{tasks: []task.Task{{
		ID: "t1", Owner: "owner", ConversationID: "c", State: task.Completed, Result: "旧结果：天问不存在",
	}}}
	r := openConfigured(t, p, box, Config{TextOnly: true}, RuntimeOptions{Owner: "owner", ConversationID: "c"})
	s := p.Session
	noValue(t, s.spoken)

	requireOK(t, r.SendText("删除是不是假的"))
	s.events <- Event{Kind: ResponseStarted, ResponseID: "user-turn"}
	s.events <- Event{Kind: ResponseText, ResponseID: "user-turn", Text: "我先看删除有没有落盘。"}
	s.events <- Event{Kind: ResponseDone, ResponseID: "user-turn"}
	kind(t, r, ResponseDone)
	spoken := readValue(t, s.spoken)
	if !strings.Contains(spoken, "旧结果：天问不存在") {
		t.Fatalf("result was not announced after the typed reply: %s", spoken)
	}
	s.events <- Event{Kind: ResponseStarted, ResponseID: "announcement"}
	s.events <- Event{Kind: ResponseText, ResponseID: "announcement", Text: "旧结果：天问不存在"}
	s.events <- Event{Kind: ResponseDone, ResponseID: "announcement"}
	deliveryState(t, r, DeliveryHeard)
	if !box.heard {
		t.Fatal("text-only completion did not mark the result heard")
	}
	select {
	case extra := <-s.spoken:
		t.Fatalf("announcement replayed: %s", extra)
	case <-time.After(1200 * time.Millisecond):
	}
}

func TestProviderErrorDoesNotStartBacklogOverATypedTurn(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	s := p.Session
	requireOK(t, r.SendText("hello"))
	requireOK(t, r.Enqueue(Delivery{ID: "notice", Text: "a notification"}))
	s.events <- Event{Kind: Error, Text: "provider failed"}
	kind(t, r, Error)
	noValue(t, s.spoken)
}

func TestFailedTypedSendKeepsTextOnlyBacklogHeld(t *testing.T) {
	p := newVoice()
	p.Session.textErr = errors.New("not delivered")
	box := &taskBox{tasks: []task.Task{{
		ID: "t1", Owner: "owner", ConversationID: "c", State: task.Completed, Result: "旧结果",
	}}}
	r := openConfigured(t, p, box, Config{TextOnly: true}, RuntimeOptions{Owner: "owner", ConversationID: "c"})
	if err := r.SendText("删除是不是假的"); err == nil || err.Error() != "not delivered" {
		t.Fatalf("send = %v", err)
	}
	noValue(t, p.Session.spoken)
	if box.heard {
		t.Fatal("failed send marked the result heard")
	}
}

func TestInterruptHoldsUnheardResults(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	s := p.Session
	requireOK(t, r.Enqueue(Delivery{ID: "notice", Text: "a notification"}))
	deliveryState(t, r, DeliveryAccepted)
	readValue(t, s.spoken)
	requireOK(t, r.Interrupt())
	select {
	case extra := <-s.spoken:
		t.Fatalf("stopped announcement continued: %s", extra)
	case <-time.After(1200 * time.Millisecond):
	}
}

func TestNonUrgentDeliveryWaitsForTheQuietWindow(t *testing.T) {
	p := newVoice()
	r := openTest(t, p, nil, RuntimeOptions{})
	s := p.Session
	requireOK(t, r.SendText("hello"))
	s.events <- Event{Kind: ResponseStarted, ResponseID: "foreground"}
	s.events <- Event{Kind: ResponseAudio, ResponseID: "foreground", Audio: []byte{1, 2}}
	s.events <- Event{Kind: ResponseDone, ResponseID: "foreground"}
	kind(t, r, ResponseDone)
	requireOK(t, r.PlaybackStarted("foreground"))
	requireOK(t, r.PlaybackCompleted("foreground"))
	requireOK(t, r.Enqueue(Delivery{ID: "later", Text: "a later note"}))
	noValue(t, s.spoken)
	if ev := deliveryState(t, r, DeliveryAccepted); ev.DeliveryID != "later" {
		t.Fatalf("delivery = %+v", ev)
	}
}

type taskBox struct {
	mu           sync.Mutex
	tasks        []task.Task
	objective    string
	conversation string
	cwd          string
	notified     bool
	heard        bool
}

func (m *taskBox) Submit(_ context.Context, objective string, _ task.Origin, opts task.SubmitOptions) (task.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objective, m.conversation, m.cwd = objective, opts.Conversation, opts.Cwd
	item := task.Task{ID: "task-1", Owner: opts.Owner, ConversationID: opts.ConversationID, State: task.Running, Objective: objective}
	m.tasks = append(m.tasks, item)
	return item, nil
}

func (m *taskBox) List() []task.Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]task.Task(nil), m.tasks...)
}

func (m *taskBox) Get(id task.ID) (task.Task, bool) {
	for _, item := range m.List() {
		if item.ID == id {
			return item, true
		}
	}
	return task.Task{}, false
}

func (*taskBox) Update(context.Context, task.ID, string) error { return nil }
func (*taskBox) Cancel(context.Context, task.ID) error         { return nil }
func (*taskBox) RespondPermission(context.Context, task.ID, string, task.Grant) error {
	return nil
}
func (*taskBox) RespondInput(context.Context, task.ID, string, string) error { return nil }
func (*taskBox) MarkHeard(task.ID)                                           {}
func (*taskBox) Subscribe(func(task.Event)) func()                           { return func() {} }

func (m *taskBox) ClaimNotifications(task.ClaimOptions) []task.ClaimedNotification {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.heard || len(m.tasks) == 0 {
		return nil
	}
	return []task.ClaimedNotification{{Task: m.tasks[0], Token: "lease"}}
}

func (*taskBox) RenewNotification(task.ID, string) bool { return true }
func (*taskBox) ReleaseNotification(task.ID, string)    {}

func (m *taskBox) MarkNotified(task.ID, string) error {
	m.mu.Lock()
	m.notified = true
	m.mu.Unlock()
	return nil
}

func (m *taskBox) AcknowledgeNotification(task.ID, string) error {
	m.mu.Lock()
	m.heard = true
	m.mu.Unlock()
	return nil
}

func TestResultsSinceKeepsOldWorkInFeed(t *testing.T) {
	now := time.Now()
	box := &taskBox{}
	for _, id := range []task.ID{"old", "fresh", "alarm", "joined", "legacy"} {
		item := task.Task{ID: id, Owner: "owner", ConversationID: "previous", State: task.Completed, Result: "done", UpdatedAt: now.Add(-time.Hour)}
		switch id {
		case "fresh":
			item.UpdatedAt = now
		case "alarm":
			item.Origin = task.FromTrigger
		case "joined":
			item.Audiences = []string{"here"}
		case "legacy":
			item.ConversationID = ""
		}
		box.tasks = append(box.tasks, item)
	}
	c := conversation{Runtime: &Runtime{tasks: box, options: RuntimeOptions{Owner: "owner", ConversationID: "here", RecoverOlder: true, ResultsSince: now}}, deliveries: map[string]*announcement{}}
	c.syncTasks()
	if len(c.queue) != 3 || c.deliveries["result:old"] != nil || c.deliveries["result:legacy"] != nil {
		t.Fatalf("queued results: %v", c.deliveries)
	}
}

func TestInkDiscardAtTurnBoundary(t *testing.T) {
	for _, end := range []string{"normal", "interrupted", "close"} {
		t.Run(end, func(t *testing.T) {
			p := newVoice()
			discards := make(chan struct{}, 8)
			r := openTest(t, p, nil, RuntimeOptions{OptionalTools: map[string]ToolHandler{
				"computer_step": {
					Tool:           Tool{Name: "computer_step"},
					Run:            func(context.Context, json.RawMessage) (any, error) { return nil, nil },
					DiscardPreview: func() { discards <- struct{}{} },
				},
			}})
			events := p.Session.events
			events <- Event{Kind: ResponseStarted, ResponseID: "part"}
			events <- Event{Kind: ResponseDone, ResponseID: "part", AwaitingToolResponse: true}
			kind(t, r, ResponseDone)
			if len(discards) != 0 {
				t.Fatal("preview removed between tool packets")
			}
			if end == "close" {
				requireOK(t, r.Close())
			} else {
				events <- Event{Kind: ResponseStarted, ResponseID: "last"}
				events <- Event{Kind: ResponseDone, ResponseID: "last", Interrupted: end == "interrupted"}
				kind(t, r, ResponseDone)
			}
			readValue(t, discards)
		})
	}
}

func TestToolCallIdentityBelongsToOneResponse(t *testing.T) {
	// Keep delivery queued to examine ownership independently of the tool.
	c := conversation{Runtime: &Runtime{}, ignored: make(map[string]bool), toolRunning: true}
	admit := func(id string) {
		c.onResponse(Event{Kind: ResponseStarted, ResponseID: id})
		for range 2 {
			c.onResponse(Event{Kind: ToolCall, ResponseID: id, CallID: "1", Tool: "computer_step"})
		}
	}
	admit("first")
	if len(c.waiting) != 1 {
		t.Fatal("duplicate accepted", len(c.waiting))
	}
	c.waiting = nil
	c.onResponse(Event{Kind: ResponseDone, ResponseID: "first"})
	admit("second")
	c.onResponse(Event{Kind: ToolCall, ResponseID: "first", CallID: "2", Tool: "computer_step"})
	if len(c.waiting) != 1 || c.waiting[0].ResponseID != "second" {
		t.Fatal("new response starved or late event accepted", len(c.waiting))
	}
}
