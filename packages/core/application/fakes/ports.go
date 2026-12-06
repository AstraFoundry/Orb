// Package fakes provides in-memory ports for application tests.
package fakes

import (
	"context"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

// Clock is a manual clock. Advance fires waiters whose deadline has passed.
// It does not hold its lock while delivering, so a waiter may call Now.
type Clock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

type waiter struct {
	at time.Time
	ch chan time.Time
}

// NewClock starts at the given instant.
func NewClock(now time.Time) *Clock {
	if now.IsZero() {
		now = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	}
	return &Clock{now: now}
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, waiter{at: c.now.Add(d), ch: ch})
	return ch
}

// Advance moves the clock forward and delivers due waiters.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	due := c.dueLocked(now)
	c.mu.Unlock()
	for _, w := range due {
		w.ch <- now
	}
}

func (c *Clock) dueLocked(now time.Time) []waiter {
	var due, keep []waiter
	for _, w := range c.waiters {
		if !w.at.After(now) {
			due = append(due, w)
		} else {
			keep = append(keep, w)
		}
	}
	c.waiters = keep
	return due
}

// Waiters is the number of pending timers.
func (c *Clock) Waiters() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

// WaitFor blocks until at least n timers are pending or the timeout passes.
func (c *Clock) WaitFor(n int, timeout time.Duration) bool {
	dead := time.Now().Add(timeout)
	for time.Now().Before(dead) {
		if c.Waiters() >= n {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return c.Waiters() >= n
}

// Audio is an AudioDuplex, a Checker, and a MicrophoneRequester.
type Audio struct {
	mu            sync.Mutex
	Started       int
	Stopped       int
	Flushes       int
	PlayedSamples int
	StartErr      error
	MicErr        error
	Level         application.Levels
	CheckFn       func(context.Context) application.Dependency
}

func (a *Audio) Start(ctx context.Context, onCapture func([]float32)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.StartErr != nil {
		return a.StartErr
	}
	a.Started++
	return nil
}

func (a *Audio) Play(pcm []float32) {
	a.mu.Lock()
	a.PlayedSamples += len(pcm)
	a.mu.Unlock()
}

func (a *Audio) Flush() {
	a.mu.Lock()
	a.Flushes++
	a.mu.Unlock()
}

func (a *Audio) FlushCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Flushes
}

func (a *Audio) Playing() bool { return false }

func (a *Audio) Stop() error {
	a.mu.Lock()
	a.Stopped++
	a.mu.Unlock()
	return nil
}

func (a *Audio) Levels() application.Levels {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Level
}

func (a *Audio) Check(ctx context.Context) application.Dependency {
	if a.CheckFn != nil {
		return a.CheckFn(ctx)
	}
	return application.Dependency{State: application.Ready, Detail: "Microphone", Progress: -1}
}

func (a *Audio) RequestMicrophone(ctx context.Context) error { return a.MicErr }

// Hearing is a Hearing port and a ReadyProbe. Emit delivers events to the open stream.
type Hearing struct {
	mu       sync.Mutex
	events   chan application.HearingEvent
	opened   bool
	Fed      int
	OpenErr  error
	ReadyErr error
	Lang     application.Language
}

func (h *Hearing) Open(ctx context.Context, lang application.Language) (application.HearingStream, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.OpenErr != nil {
		return nil, h.OpenErr
	}
	h.Lang = lang
	if h.events == nil {
		h.events = make(chan application.HearingEvent, 32)
	}
	h.opened = true
	return &hearStream{parent: h, events: h.events}, nil
}

func (h *Hearing) Ready(ctx context.Context) error { return h.ReadyErr }

// Emit sends an event to the open stream. It drops the event if nothing is open.
func (h *Hearing) Emit(ev application.HearingEvent) {
	h.mu.Lock()
	ch := h.events
	h.mu.Unlock()
	if ch == nil {
		return
	}
	ch <- ev
}

type hearStream struct {
	parent *Hearing
	events chan application.HearingEvent
}

func (s *hearStream) Feed(pcm []float32) {
	s.parent.mu.Lock()
	s.parent.Fed += len(pcm)
	s.parent.mu.Unlock()
}

func (s *hearStream) Events() <-chan application.HearingEvent { return s.events }

func (s *hearStream) Close() error { return nil }

// Speech is a Speech port and a ReadyProbe. Samples is the PCM length of each Speak.
type Speech struct {
	mu       sync.Mutex
	Texts    []string
	Voices   []string
	Samples  int
	Err      error
	ReadyErr error
}

func (s *Speech) Speak(ctx context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	s.mu.Lock()
	s.Texts = append(s.Texts, text)
	s.Voices = append(s.Voices, voice)
	n := s.Samples
	if n == 0 {
		n = 2400
	}
	err := s.Err
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	ch := make(chan []float32, 1)
	go func() {
		defer close(ch)
		select {
		case <-ctx.Done():
		case ch <- make([]float32, n):
		}
	}()
	return ch, nil
}

func (s *Speech) Ready(ctx context.Context) error { return s.ReadyErr }

func (s *Speech) Spoken() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.Texts...)
}

// Brain is a Brain. Handle builds the deltas for each Stream call.
// When Hold is set, the first call waits until Release or ctx is cancelled.
type Brain struct {
	mu       sync.Mutex
	Calls    int
	Messages [][]application.ChatMessage
	Tools    [][]application.ToolSpec
	Handle   func(call int, messages []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error)
	Hold     chan struct{}
	Warmed   int
	CheckDep application.Dependency
}

func (b *Brain) Stream(ctx context.Context, messages []application.ChatMessage, tools []application.ToolSpec) (<-chan application.BrainDelta, error) {
	b.mu.Lock()
	b.Calls++
	call := b.Calls
	b.Messages = append(b.Messages, append([]application.ChatMessage(nil), messages...))
	b.Tools = append(b.Tools, append([]application.ToolSpec(nil), tools...))
	hold := b.Hold
	handle := b.Handle
	b.mu.Unlock()

	if hold != nil && call == 1 {
		select {
		case <-ctx.Done():
			ch := make(chan application.BrainDelta, 1)
			ch <- application.BrainDelta{Err: ctx.Err(), Done: true}
			close(ch)
			return ch, nil
		case <-hold:
		}
	}
	var deltas []application.BrainDelta
	var err error
	if handle != nil {
		deltas, err = handle(call, messages, tools)
	}
	if err != nil {
		return nil, err
	}
	if deltas == nil {
		deltas = []application.BrainDelta{{Text: "OK.", Done: true}}
	}
	ch := make(chan application.BrainDelta, len(deltas)+1)
	go func() {
		defer close(ch)
		for _, d := range deltas {
			select {
			case <-ctx.Done():
				ch <- application.BrainDelta{Err: ctx.Err(), Done: true}
				return
			case ch <- d:
			}
		}
	}()
	return ch, nil
}

func (b *Brain) Warm(ctx context.Context) error {
	b.mu.Lock()
	b.Warmed++
	b.mu.Unlock()
	return nil
}

func (b *Brain) Check(ctx context.Context) application.Dependency {
	if b.CheckDep.State == "" {
		return application.Dependency{State: application.Ready, Detail: "DeepSeek · deepseek-flash", Progress: -1}
	}
	return b.CheckDep
}

func (b *Brain) CallCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Calls
}

// Record copies the messages and tools of one Stream call.
func (b *Brain) Record(i int) (msgs []application.ChatMessage, tools []application.ToolSpec, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i < 0 || i >= len(b.Messages) {
		return nil, nil, false
	}
	return append([]application.ChatMessage(nil), b.Messages[i]...), append([]application.ToolSpec(nil), b.Tools[i]...), true
}

// Agents is an Agents port.
type Agents struct {
	mu        sync.Mutex
	Catalog   []domain.Agent
	EventsCh  chan application.AgentEvent
	ProbeFn   func(domain.Agent) domain.Agent
	StartErr  error
	PromptErr error
	Starts    []StartCall
	Prompts   []PromptCall
	Cancels   []domain.SessionID
	Closes    []domain.SessionID
	Answers   []AnswerCall
}

type StartCall struct {
	Agent    domain.AgentID
	ID       domain.SessionID
	Cwd      string
	RemoteID string
}

type PromptCall struct {
	ID   domain.SessionID
	Text string
}

type AnswerCall struct {
	ID              domain.SessionID
	Request, Option string
}

func NewAgents(catalog ...domain.Agent) *Agents {
	return &Agents{
		Catalog:  append([]domain.Agent(nil), catalog...),
		EventsCh: make(chan application.AgentEvent, 64),
	}
}

func (a *Agents) Known() []domain.Agent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]domain.Agent(nil), a.Catalog...)
}

func (a *Agents) Probe(ctx context.Context, agent domain.Agent) domain.Agent {
	if a.ProbeFn != nil {
		return a.ProbeFn(agent)
	}
	agent.Availability = domain.AgentReady
	agent.Version = "1"
	return agent
}

func (a *Agents) Start(ctx context.Context, agent domain.Agent, id domain.SessionID, cwd, remoteID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Starts = append(a.Starts, StartCall{agent.ID, id, cwd, remoteID})
	if a.StartErr != nil {
		return "", a.StartErr
	}
	if remoteID != "" {
		return remoteID, nil
	}
	return "remote-" + string(id), nil
}

func (a *Agents) Prompt(ctx context.Context, id domain.SessionID, text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Prompts = append(a.Prompts, PromptCall{id, text})
	return a.PromptErr
}

func (a *Agents) Cancel(id domain.SessionID) error {
	a.mu.Lock()
	a.Cancels = append(a.Cancels, id)
	a.mu.Unlock()
	return nil
}

func (a *Agents) Answer(id domain.SessionID, requestID, optionID string) error {
	a.mu.Lock()
	a.Answers = append(a.Answers, AnswerCall{id, requestID, optionID})
	a.mu.Unlock()
	return nil
}

func (a *Agents) Close(id domain.SessionID) error {
	a.mu.Lock()
	a.Closes = append(a.Closes, id)
	a.mu.Unlock()
	return nil
}

func (a *Agents) Events() <-chan application.AgentEvent { return a.EventsCh }

func (a *Agents) Emit(ev application.AgentEvent) { a.EventsCh <- ev }

func (a *Agents) PromptCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Prompts)
}

func (a *Agents) AnswerCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Answers)
}

func (a *Agents) CancelCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Cancels)
}

func (a *Agents) StartCalls() []StartCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]StartCall(nil), a.Starts...)
}

func (a *Agents) AnswerCalls() []AnswerCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]AnswerCall(nil), a.Answers...)
}
