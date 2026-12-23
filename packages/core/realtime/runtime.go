package realtime

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"orb.local/core/inputgate"
	"orb.local/core/task"
)

// RuntimeOptions holds trusted host state for one live conversation.
type RuntimeOptions struct {
	Owner          string
	ConversationID string
	// RecoverOlder allows this connection to present earlier results for its owner.
	RecoverOlder bool
	// ResultsSince keeps older completions in Home history. Scheduled wakeups
	// and explicit requests in this conversation remain eligible.
	ResultsSince  time.Time
	Cwd           string
	OptionalTools map[string]ToolHandler
	// Profile is what the voice prompt states about this Orb: its model,
	// its hands, whether it sees the screen and its own window.
	Profile Profile
	// Arbitration is the full-duplex barge-in policy. The zero value flushes
	// playback on SpeechStarted immediately.
	Arbitration ArbitrationPolicy
	// OnBargeIn receives telemetry when a provisional hold resolves. It runs
	// on the conversation goroutine and must not call Runtime methods.
	OnBargeIn func(BargeInMetric)
	// OnPresence reports that the voice model asked to wake (true) or rest
	// (false). It runs on the tool goroutine and must not call Runtime methods.
	OnPresence func(awake bool)
	// OnNote posts a long answer to Home history. say is the short stage line.
	// It runs on the tool goroutine and must not call Runtime methods.
	OnNote func(ctx context.Context, say, body string) error
	// OnTool observes a finished tool call. The summary is not instructions.
	// It runs on the tool goroutine and must not call Runtime methods.
	OnTool func(name, args, summary string, success bool)
	// QuietHours yields non-urgent announcements. Urgent deliveries still
	// speak when the user is not talking and input is not suspended.
	QuietHours bool
	// ShouldYield reports a host-side quiet period. A nil func does not yield.
	// It runs on the conversation goroutine and must not call Runtime methods.
	ShouldYield func() bool
}

// Runtime owns the foreground turn and delivery window for one host connection.
// Consume Events until Close. Provider commands and host receipts are serialized.
type Runtime struct {
	audioMu  sync.Mutex // preserve frame order outside the conversation loop
	cancel   context.CancelFunc
	done     chan struct{}
	commands chan command
	output   chan Event
	session  Session
	caps     Capabilities
	tasks    task.Manager
	options  RuntimeOptions
	claimant string
	// textOnly sessions never synthesize or play audio. Announcements are
	// confirmed from the completed response, not from a playback receipt.
	textOnly        bool
	contextSelector bool
}

type command struct {
	run    func(*conversation) error
	result chan error
}

var (
	ErrClosed    = errors.New("voice conversation is closed")
	ErrInputBusy = errors.New("voice input is busy")
)

const (
	turnTimeout     = 30 * time.Second
	playbackTimeout = 120 * time.Second
)

// OpenRuntime opens the provider and connects its tools and deliveries to tasks.
func OpenRuntime(ctx context.Context, provider Provider, cfg Config, tasks task.Manager, options RuntimeOptions) (*Runtime, error) {
	if provider == nil || !provider.Configured() {
		return nil, errors.New("voice provider is not configured")
	}
	if tasks != nil && strings.TrimSpace(options.Owner) == "" {
		return nil, errors.New("voice task owner is required")
	}
	if options.ConversationID == "" {
		options.ConversationID = rand.Text()
		options.RecoverOlder = true
	}
	personalization := strings.TrimSpace(cfg.Instructions)
	profile := options.Profile
	profile.Tasks = tasks != nil
	if profile.Tasks {
		cfg.Hands = slices.Clone(profile.Hands)
	}
	profile.NoNotes = options.OnNote == nil
	cfg.Instructions = BuildInstructions(profile)
	if personalization != "" {
		cfg.Instructions += "\n\nUser personalization:\n" + personalization
	}
	cfg.Tools = frontendTools(tasks != nil)
	if profile.NoNotes {
		cfg.Tools = slices.DeleteFunc(cfg.Tools, func(t Tool) bool { return t.Name == ToolPostNote })
	}
	handlers := make(map[string]ToolHandler, len(options.OptionalTools))
	names := make([]string, 0, len(options.OptionalTools))
	for name := range options.OptionalTools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		h := options.OptionalTools[name]
		if name == "" || h.Tool.Name != name || h.Run == nil || isCoreTool(name) {
			return nil, fmt.Errorf("invalid optional voice tool %q", name)
		}
		handlers[name] = h
		cfg.Tools = append(cfg.Tools, h.Tool)
	}
	options.OptionalTools = handlers
	_, computerEnabled := handlers["computer_step"]
	_, canNavigate := handlers["use_page"]
	cfg.ScreenOff = profile.Screen == "off" && canNavigate && !computerEnabled
	selector := provider.ID() == "cascade" && cfg.SelectsContext()
	if !selector {
		if computerEnabled {
			cfg.Instructions += nativeScopeInstructions
		}
		for i, tool := range cfg.Tools {
			cfg.Tools[i] = nativeTool(tool)
		}
	}
	cfg.PrimeDesktop = computerEnabled && profile.Screen == "live"
	cfg.PauseDesktop = nil
	if selector && computerEnabled {
		cfg.PauseDesktop = handlers["computer_step"].PauseDesktop
	}
	cfg.WindowPreview = nil
	if cfg.PrimeDesktop && provider.ID() == "cascade" {
		cfg.WindowPreview = handlers["computer_step"].WindowPreview
	}
	cfg.RuntimeArbitration = options.Arbitration.BackchannelGuard
	ctx, cancel := context.WithCancel(ctx)
	s, err := provider.Open(ctx, cfg)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open voice provider: %w", err)
	}
	r := &Runtime{cancel: cancel, done: make(chan struct{}), commands: make(chan command), output: make(chan Event, 128), session: s, caps: provider.Capabilities(), tasks: tasks, options: options, claimant: rand.Text(), textOnly: cfg.TextOnly}
	r.contextSelector = selector
	go r.run(ctx)
	return r, nil
}

func isCoreTool(name string) bool {
	switch name {
	case ToolSpawnThinking, ToolUpdateTask, ToolTaskStatus, ToolCancelTask, ToolRespondPermission, ToolCurrentTime, ToolRest, ToolWake, ToolPostNote:
		return true
	}
	return false
}

func (r *Runtime) Capabilities() Capabilities { return r.caps }
func (r *Runtime) Events() <-chan Event       { return r.output }
func (r *Runtime) Close() error               { r.cancel(); <-r.done; return nil }

func (r *Runtime) invoke(run func(*conversation) error) error {
	cmd := command{run: run, result: make(chan error, 1)}
	select {
	case r.commands <- cmd:
	case <-r.done:
		return ErrClosed
	}
	return <-cmd.result
}

// SendAudio takes host PCM16 at 16 kHz. Suspended input is discarded.
func (r *Runtime) SendAudio(pcm []byte) error {
	if len(pcm)%2 != 0 {
		return errors.New("unaligned PCM16 audio")
	}
	r.audioMu.Lock()
	defer r.audioMu.Unlock()
	var feed func([]byte) error
	err := r.invoke(func(c *conversation) error {
		if c.inputSuspended(time.Now()) {
			return nil
		}
		if r.caps.InputSampleRate == 24000 {
			pcm = c.resampler.convert(pcm)
		}
		if mic, ok := r.session.(interface{ BindAudio() func([]byte) error }); ok {
			// Bind to this microphone generation before releasing the
			// conversation loop. A blocked recognizer must not prevent
			// stop, suspension, or resolution of its own pending final.
			feed = mic.BindAudio()
			return nil
		}
		return r.session.SendAudio(pcm)
	})
	if err != nil || feed == nil {
		return err
	}
	return feed(pcm)
}

func (r *Runtime) sendPicture(jpeg []byte) error {
	if !r.caps.Images {
		return errors.New("voice provider does not accept images")
	}
	return r.session.SendImage(jpeg)
}

func (r *Runtime) SendImage(jpeg []byte) error {
	return r.invoke(func(*conversation) error { return r.sendPicture(jpeg) })
}

// SendLiveImage accepts an expiring host observation only while the
// conversation lane is idle. Never enqueue a picture behind execution,
// a review or an input transition. The sampler can offer a newer one.
func (r *Runtime) SendLiveImage(ctx context.Context, jpeg []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := command{result: make(chan error, 1), run: func(*conversation) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return r.sendPicture(jpeg)
	}}
	select {
	case r.commands <- cmd:
		return <-cmd.result
	case <-r.done:
		return ErrClosed
	default:
		return ErrInputBusy
	}
}

func (r *Runtime) SendText(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return r.invoke(func(c *conversation) error {
		if c.speaking || c.inputSuspended(time.Now()) {
			return ErrInputBusy
		}
		// Cancel local tools and flush playback first. A provider with
		// atomic text replacement needs its active reference until SendText.
		if err := c.interrupt(!r.caps.TextReplacesResponse); err != nil {
			return err
		}
		c.beginInput(task.FromTyped)
		if err := r.session.SendText(text); err != nil {
			c.pendingUntil = time.Time{}
			c.origin = ""
			// The turn was not accepted. Keep a text-only backlog held so
			// the failure does not start the unheard results.
			if c.textOnly {
				c.deferAnnouncements = true
			}
			return err
		}
		c.addUserText(text)
		return nil
	})
}

func (r *Runtime) InjectContext(text string) error {
	return r.invoke(func(*conversation) error {
		if !r.caps.ContextOnlyItems {
			return errors.New("voice provider does not accept silent context")
		}
		return r.session.InjectContext(text)
	})
}

func (r *Runtime) Interrupt() error {
	return r.invoke(func(c *conversation) error {
		// The stop control holds every non-urgent result. Clearing the
		// current utterance alone let the queue speak the next one at once.
		c.deferAnnouncements = true
		c.speaking = false
		return c.interrupt(true)
	})
}

// SuspendInput is an expiring, idempotent microphone lease per holder, following
// qwen-audio-agent's voice/input-arbitration.mjs.
func (r *Runtime) SuspendInput(holder string, ttl time.Duration) error {
	holder = strings.TrimSpace(holder)
	if holder == "" {
		return errors.New("input suspension holder is required")
	}
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	ttl = min(ttl, 5*time.Minute)
	return r.invoke(func(c *conversation) error {
		now := time.Now()
		first := !c.inputSuspended(now)
		c.holds[holder] = now.Add(ttl)
		if first {
			c.resampler = pcmResampler{}
			c.speaking = false
			err := c.interrupt(true)
			if input, ok := r.session.(interface{ DiscardInput() error }); ok {
				return errors.Join(err, input.DiscardInput())
			}
			return err
		}
		return nil
	})
}

func (r *Runtime) ResumeInput(holder string) error {
	return r.invoke(func(c *conversation) error { delete(c.holds, strings.TrimSpace(holder)); return nil })
}

// PlaybackStarted and PlaybackCompleted accept a response ID or a delivery ID
// on its first attempt. Use response IDs to distinguish retries.
func (r *Runtime) PlaybackStarted(id string) error {
	return r.invoke(func(c *conversation) error { c.receipt(id, false); return nil })
}

func (r *Runtime) PlaybackCompleted(id string) error {
	return r.invoke(func(c *conversation) error { c.receipt(id, true); return nil })
}

// PlaybackCancelled reports a host-side discard without confirming any audio.
func (r *Runtime) PlaybackCancelled(id string) error {
	return r.invoke(func(c *conversation) error {
		if c.current.matches(id) {
			return c.interrupt(true)
		}
		return nil
	})
}

// Enqueue adds a proactive or caller-owned announcement. IDs deduplicate within
// the connection. Task results and pending questions are added by the runtime.
func (r *Runtime) Enqueue(d Delivery) error {
	if d.ID == "" || strings.TrimSpace(d.Text) == "" {
		return errors.New("delivery ID and text are required")
	}
	return r.invoke(func(c *conversation) error { c.enqueue(d); return nil })
}

type toolResult struct {
	toolRequest
	output string
	turn   uint64
}

type conversation struct {
	*Runtime
	ctx             context.Context
	holds           map[string]time.Time
	speaking        bool
	pendingUntil    time.Time
	turn            uint64
	origin          task.Origin
	userInput       bool
	currentWords    string
	clarificationID string
	scope           turnScope
	permissions     map[string]bool
	consent         *permissionReceipt
	dialogue        string
	current         *utterance
	ignored         map[string]bool
	waiting         []toolRequest
	toolResults     chan toolResult
	toolRunning     bool
	cancelTool      context.CancelFunc
	resumeInput     chan struct{}
	quietUntil      time.Time
	// deferAnnouncements holds non-urgent deliveries. A text-only session
	// starts held so opening it cannot speak a backlog before the typed
	// turn. Interrupt holds again until the next user turn.
	deferAnnouncements bool
	resampler          pcmResampler
	pending            []Event
	opening            *opening
	offered            bool
	queue              []*announcement
	deliveries         map[string]*announcement
	arbitrator         TurnArbitrator
	bargeTimer         *time.Timer
	pendingOutcome     string
	spoke              bool
}

func (r *Runtime) run(ctx context.Context) {
	defer close(r.done)
	defer close(r.output)
	defer r.session.Close()
	defer r.cancel()
	defer r.discardPreview()
	c := &conversation{Runtime: r, ctx: ctx, holds: map[string]time.Time{}, ignored: map[string]bool{}, deliveries: map[string]*announcement{}, toolResults: make(chan toolResult, 1), arbitrator: TurnArbitrator{Policy: r.options.Arbitration}, deferAnnouncements: r.textOnly}
	defer func() {
		if c.bargeTimer != nil {
			c.bargeTimer.Stop()
		}
	}()
	defer func() {
		if c.current != nil && c.current.delivery != nil {
			c.release(c.current.delivery)
		}
	}()
	wake := make(chan struct{}, 1)
	if r.tasks != nil {
		defer r.tasks.Subscribe(func(task.Event) {
			select {
			case wake <- struct{}{}:
			default:
			}
		})()
		c.syncTasks()
	}
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	claims := time.NewTicker(time.Second)
	defer claims.Stop()
	events := r.session.Events()
	for {
		if events == nil && len(c.pending) == 0 {
			return
		}
		var next Event
		var out chan Event
		input := events
		if len(c.pending) > 0 {
			next, out = c.pending[0], c.output
		}
		if len(c.pending) >= 256 {
			input = nil // Keep control and receipt commands responsive under audio backpressure.
		}
		var passive <-chan bool
		if h := c.arbitrator.hold; h != nil && h.decision != nil {
			passive = h.decision.passive
		}
		var bargeWait <-chan time.Time
		if c.bargeTimer != nil && c.arbitrator.holding() {
			bargeWait = c.bargeTimer.C
		}
		select {
		case <-ctx.Done():
			return
		case cmd := <-r.commands:
			cmd.result <- cmd.run(c)
		case out <- next:
			c.pending[0] = Event{}
			c.pending = c.pending[1:]
			if len(c.pending) == 0 {
				c.pending = nil
			}
		case ev, ok := <-input:
			if !ok {
				events = nil
				if c.current != nil {
					_ = c.interrupt(false)
				}
				continue
			}
			c.onEvent(ev)
		case <-wake:
			c.syncTasks()
		case result := <-c.toolResults:
			c.toolReturned(result)
		case now := <-tick.C:
			c.expire(now)
			c.nextTool()
		case listener := <-passive:
			c.resolveOverlap(listener)
		case now := <-bargeWait:
			c.expireBarge(now)
		case <-claims.C:
			c.checkClaim()
		}
		if events != nil {
			c.deliver()
		}
	}
}

func (c *conversation) emit(event Event) {
	if event.At.IsZero() {
		event.At = time.Now()
	}
	c.pending = append(c.pending, event)
}

func (c *conversation) inputSuspended(now time.Time) bool {
	for holder, end := range c.holds {
		if !now.Before(end) {
			delete(c.holds, holder)
		}
	}
	return len(c.holds) > 0
}

func (c *conversation) beginInput(origin task.Origin) {
	c.turn++
	c.clarificationID = ""
	c.origin = origin
	c.userInput = false
	c.currentWords = ""
	c.scope = turnScope{}
	c.deferAnnouncements = false
	c.pendingUntil = time.Now().Add(turnTimeout)
	c.spoke = false
	c.permissions = map[string]bool{}
	c.consent = &permissionReceipt{}
	if c.tasks != nil {
		for _, t := range c.tasks.List() {
			if c.ownsRequest(t) && t.Permission != nil && !t.State.Terminal() {
				c.permissions[t.Permission.ID] = true
			}
		}
	}
}

func (c *conversation) addUserText(text string) {
	if strings.TrimSpace(text) != "" {
		c.userInput = true
		c.currentWords = text
		c.appendDialogue("User", text)
	}
}

func (c *conversation) appendDialogue(role, text string) {
	runes := []rune(c.dialogue + "\n" + role + ": " + bound(text, 2000))
	c.dialogue = string(runes[max(0, len(runes)-2000):])
}

func (c *conversation) onEvent(ev Event) {
	switch ev.Kind {
	case SpeechStarted:
		if c.inputSuspended(time.Now()) {
			return
		}
		// A configured hold ducks in-flight playback instead of flushing on
		// the speech onset. The zero policy still interrupts immediately.
		if c.guardedPlayback() {
			c.armBargeHold(ev.TracksSustain)
		} else {
			c.interruptSpeech(ev.ResponseID)
			c.beginInput(task.FromVoice)
		}
		c.speaking = true
	case SpeechSustained:
		h := c.arbitrator.hold
		if h != nil && h.tracksSustain && (ev.ResponseID == "" || ev.ResponseID == h.responseID) {
			// Sustained speech bypasses ASR grace, even when a provisional
			// transcript has not yet been finalized.
			h.grace = 0
			now := time.Now()
			c.expireBarge(now)
			if c.arbitrator.holding() {
				c.resetBargeTimer(c.arbitrator.Policy.Window() - now.Sub(h.at))
			}
		}
		return
	case SpeechStopped:
		if c.inputSuspended(time.Now()) {
			return
		}
		if h := c.arbitrator.hold; h != nil && h.tracksSustain && ev.Abandoned {
			// A failed final cannot validate a partial acknowledgement.
			c.applyBarge(c.arbitrator.commit(time.Now()), true)
		}
		if effect, commit, ok := c.arbitrator.observeStop(time.Now()); ok {
			c.applyBarge(effect, commit)
			if !commit {
				c.quietUntil = time.Now().Add(c.quietFor())
				ev.Outcome = effect.metric.Outcome
				c.emit(ev)
				return
			}
		}
		c.speaking = false
		c.quietUntil = time.Now().Add(c.quietFor())
		if ev.Abandoned {
			c.pendingUntil = time.Time{}
			c.origin = ""
		} else {
			c.pendingUntil = time.Now().Add(turnTimeout)
		}
	case TranscriptPartial, TranscriptFinal:
		if ev.accept != nil {
			if c.inputSuspended(time.Now()) || !c.speaking {
				ev.accept <- false
				return
			}
			if !c.classifyOverlap(ev) {
				c.resolveTranscript(ev)
			}
			return
		}
		c.opening = nil
		if c.inputSuspended(time.Now()) {
			return
		}
		if ev.Kind == TranscriptFinal {
			if h := c.arbitrator.hold; h != nil && HasSpeechText(ev.Text) && !h.backchannel {
				c.applyBarge(c.arbitrator.commit(time.Now()), true)
			}
			if c.arbitrator.holding() {
				ev.Outcome = OutcomeCarriedLive
			} else if c.origin == task.FromVoice {
				c.speaking = false
				c.addUserText(ev.Text)
				c.nextTool()
			}
		}
	case ResponseStarted, ResponseAudio, ResponseProgress, ResponseText, ResponseDone, ToolCall:
		c.onResponse(ev)
		return
	case Error:
		// A typed or spoken turn still owns the window until its response
		// ends. Clearing it here let a stray provider error start the
		// backlog of unheard results over the user's question.
		if c.current == nil && c.origin == "" {
			c.pendingUntil = time.Time{}
		}
	}
	c.emit(ev)
}

// Only an overlapping final outside an active decision is eligible.
// The model runs off the event loop. The same hold must still own this
// final when the answer arrives. A stale result cannot release new input.
func (c *conversation) classifyOverlap(ev Event) bool {
	h := c.arbitrator.hold
	provider, ok := c.session.(overlapClassifier)
	if !ok || h == nil || h.decision != nil || !c.arbitrator.Policy.BackchannelGuard ||
		c.clarificationID == h.responseID || !HasSpeechText(ev.Text) || c.toolRunning || len(c.waiting) > 0 ||
		strings.HasPrefix(h.deliveryID, "permission:") || strings.HasPrefix(h.deliveryID, "input:") {
		return false
	}
	ctx, cancel := context.WithTimeout(c.ctx, time.Second)
	deadline, _ := ctx.Deadline()
	passive := make(chan bool, 1)
	h.decision = &overlapDecision{final: ev, deadline: deadline, cancel: cancel, passive: passive}
	c.resetBargeTimer(time.Until(deadline))
	go func() { passive <- provider.ClassifyOverlap(ctx, ev.Text) && ctx.Err() == nil }()
	return true
}

func (c *conversation) resolveOverlap(listener bool) {
	h := c.arbitrator.hold
	decision := h.decision
	h.decision = nil
	decision.cancel()
	h.backchannel = listener && time.Now().Before(decision.deadline) && c.clarificationID != h.responseID && !c.toolRunning && len(c.waiting) == 0
	c.resolveTranscript(decision.final)
}

func (c *conversation) resolveTranscript(ev Event) {
	accept := ev.accept
	ev.accept = nil
	c.onEvent(ev)
	reply := c.origin == task.FromVoice && !c.arbitrator.holding() && HasSpeechText(ev.Text)
	c.onEvent(Event{Kind: SpeechStopped, At: ev.At, Abandoned: !reply && !c.arbitrator.holding()})
	accept <- reply
}

// A local recognizer may already have started the next reply by the time
// we process speech onset. Cancel only the response that was live then.
// Always clear pending tools and playback, including for a late transcript.
func (c *conversation) interruptSpeech(id string) {
	notify := !c.caps.InterruptionPlaysOut
	if scoped, ok := c.session.(interface{ InterruptResponse(string) }); ok && notify {
		scoped.InterruptResponse(id)
		notify = false
	}
	_ = c.interrupt(notify)
}

// A provider can end a turn midway through drawing, including on loss
// of the session. The handler atomically takes only an unfinished preview.
func (r *Runtime) discardPreview() {
	if discard := r.options.OptionalTools["computer_step"].DiscardPreview; discard != nil {
		discard()
	}
}

func (c *conversation) interrupt(notifyProvider bool) error {
	c.opening = nil
	c.clarificationID = ""
	c.arbitrator.disarm()
	c.stopBargeTimer()
	c.turn++
	c.origin = ""
	c.userInput = false
	c.currentWords = ""
	c.scope = turnScope{}
	c.waiting = nil
	if c.cancelTool != nil {
		c.cancelTool()
	}
	c.discardPreview()
	c.releaseInput()
	c.pendingUntil = time.Time{}
	if u := c.current; u != nil {
		c.ignore(u.id)
		ev := Event{Kind: PlaybackFlush, ResponseID: u.id, Interrupted: true, Outcome: c.pendingOutcome}
		c.pendingOutcome = ""
		if u.delivery != nil {
			ev.DeliveryID = u.delivery.ID
		}
		c.emit(ev)
		// An interrupted permission remains actionable on its goal. Never
		// rephrase it repeatedly over the user's next utterance.
		permission := u.delivery != nil && strings.HasPrefix(u.delivery.ID, "permission:")
		c.abandon(u, u.started || permission || c.dropsTextDelivery(u))
	} else {
		c.pendingOutcome = ""
	}
	if notifyProvider {
		return c.session.Interrupt()
	}
	return nil
}

func (c *conversation) quietFor() time.Duration {
	return c.arbitrator.Policy.QuietAfter()
}

func (c *conversation) guardedPlayback() bool {
	u := c.current
	return c.arbitrator.Policy.Enabled() && u != nil && u.audio && u.started && (u.delivery == nil || !u.delivery.opening)
}

func (c *conversation) armBargeHold(tracksSustain bool) {
	if c.current == nil || !c.arbitrator.begin(time.Now(), c.current.id, deliveryID(c.current)) {
		return
	}
	c.resumeInput = make(chan struct{})
	c.emit(Event{Kind: PlaybackDuck, ResponseID: c.current.id, DeliveryID: deliveryID(c.current)})
	h := c.arbitrator.hold
	if c.arbitrator.Policy.BackchannelGuard {
		h.grace = c.caps.PartialGrace
		if tracksSustain {
			// Short, unresolved audio gets time for endpointing and cloud
			// recognition. Sustained speech bypasses this grace period.
			h.tracksSustain = true
			h.grace = 3 * time.Second
		}
	}
	c.resetBargeTimer(max(c.arbitrator.Policy.Window(), h.grace))
}

func deliveryID(u *utterance) string {
	if u == nil || u.delivery == nil {
		return ""
	}
	return u.delivery.ID
}

func (c *conversation) applyBarge(effect bargeEffect, commit bool) {
	c.stopBargeTimer()
	c.reportBarge(effect.metric)
	if !commit {
		c.releaseInput()
		c.speaking = false
		c.nextTool()
		c.emit(Event{
			Kind: PlaybackUnduck, ResponseID: effect.responseID, DeliveryID: effect.deliveryID,
			Outcome: effect.metric.Outcome,
		})
		return
	}
	c.pendingOutcome = effect.metric.Outcome
	c.interruptSpeech(effect.responseID)
	c.beginInput(task.FromVoice)
	c.speaking = true
}

func (c *conversation) reportBarge(metric BargeInMetric) {
	if c.options.OnBargeIn != nil && metric.Outcome != "" {
		c.options.OnBargeIn(metric)
	}
}

func (c *conversation) expireBarge(now time.Time) {
	h := c.arbitrator.hold
	if h != nil && h.decision != nil {
		if !now.Before(h.decision.deadline) {
			c.resolveOverlap(false)
		}
		return
	}
	if h == nil || now.Sub(h.at) < max(h.grace, c.arbitrator.Policy.Window()) {
		return
	}
	if h.tracksSustain {
		// Never release a pending input based on silence or a draft alone.
		c.applyBarge(c.arbitrator.commit(now), true)
		return
	}
	if effect, ok := c.arbitrator.observeDeadline(now); ok {
		c.applyBarge(effect, true)
	}
}

func (c *conversation) resetBargeTimer(wait time.Duration) {
	if wait <= 0 {
		return
	}
	if c.bargeTimer == nil {
		c.bargeTimer = time.NewTimer(wait)
		return
	}
	c.stopBargeTimer()
	c.bargeTimer.Reset(wait)
}

func (c *conversation) stopBargeTimer() {
	if c.bargeTimer == nil {
		return
	}
	if !c.bargeTimer.Stop() {
		select {
		case <-c.bargeTimer.C:
		default:
		}
	}
}

func (c *conversation) ignore(id string) {
	if len(c.ignored) >= 256 {
		clear(c.ignored)
	}
	c.ignored[id] = true
}

func (c *conversation) startTool(ev Event) {
	// A provider may number calls from one again in a new response.
	// onResponse has already rejected retired and unrelated responses.
	// Keep the consumed set with its owner until that response retires.
	u := c.current
	if ev.CallID == "" || u.calls[ev.CallID] {
		return
	}
	if len(c.waiting) >= 32 || len(u.calls) >= 1024 {
		_ = c.interrupt(true)
		return
	}
	if u.calls == nil {
		u.calls = make(map[string]bool)
	}
	u.calls[ev.CallID] = true
	c.waiting = append(c.waiting, toolRequest{Event: ev, origin: c.origin, permissions: c.permissions, consent: c.consent, turnID: c.turn, queuedAt: time.Now()})
	c.nextTool()
}

func (c *conversation) releaseInput() {
	if c.resumeInput != nil {
		close(c.resumeInput)
		c.resumeInput = nil
	}
}

// A queued tool is already held at speech onset. A review that was open
// before onset needs a second check at the point of physical input.
func (r *Runtime) dispatchCheck(turn uint64) inputgate.Check {
	return func(ctx context.Context) (bool, error) {
		var hold <-chan struct{}
		if err := r.invoke(func(c *conversation) error {
			if turn != c.turn {
				return context.Canceled
			}
			hold = c.resumeInput
			return ctx.Err()
		}); err != nil {
			return false, err
		}
		if hold == nil {
			return false, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-hold:
			return true, ctx.Err()
		}
	}
}

func (c *conversation) nextTool() {
	if c.toolRunning || len(c.waiting) == 0 || c.arbitrator.holding() {
		return
	}
	req := c.waiting[0]
	needsScope := requiresFinalWords(req.Tool) || c.contextSelector && memoryTool(req.Tool)
	needsWords := req.Tool == ToolRespondPermission && len(req.permissions) > 0 ||
		needsScope
	if needsWords && req.origin == task.FromVoice && !c.userInput && time.Since(req.queuedAt) < 2*time.Second {
		return // Native transcription can arrive after the function call.
	}
	req.haveUserInput = c.userInput
	if needsScope {
		req.currentWords = c.currentWords
		c.bindScope(&req)
	}
	req.dialogue = strings.TrimSpace(c.dialogue)
	c.waiting = c.waiting[1:]
	turn := c.turn
	c.toolRunning = true
	ctx, cancel := context.WithTimeout(c.ctx, turnTimeout)
	c.cancelTool = cancel
	if req.Tool == "computer_step" || req.Tool == AnnotateScreen {
		ctx = inputgate.With(ctx, c.Runtime.dispatchCheck(turn))
	}
	go func() {
		defer cancel()
		output := c.runTool(ctx, req)
		if c.options.OnTool != nil {
			summary := output
			if len(summary) > 200 {
				summary = summary[:200]
			}
			c.options.OnTool(req.Tool, req.Arguments, summary, toolSucceeded(output))
		}
		result := toolResult{toolRequest: req, output: output, turn: turn}
		select {
		case c.toolResults <- result:
		case <-c.ctx.Done():
		}
	}()
}

func (c *conversation) toolReturned(result toolResult) {
	c.toolRunning = false
	c.cancelTool = nil
	if result.turn == c.turn {
		if err := c.session.RespondTool(result.CallID, result.output); err != nil {
			c.emit(Event{Kind: Error, Text: "The voice provider could not receive the tool result."})
			c.interrupt(true)
		}
	}
	c.nextTool()
}
