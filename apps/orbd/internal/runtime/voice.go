package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"fmt"

	"orb.local/core/application"
	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/perception"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/keychain"
	screen "orb.local/orbd/infrastructure/perception"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/realtime/factory"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/orbd/internal/server"
)

const (
	presenceNone = iota
	presenceWake
	presenceRest
)

// duckedPlaybackGain is the speaker level during the provisional barge-in
// window. fullPlaybackGain is the level after the reply is carried or flushed.
const (
	duckedPlaybackGain float32 = 0.25
	fullPlaybackGain   float32 = 1
)

// openVoiceRuntime opens one realtime session. Tests replace it so a fallback
// provider does not load on-device speech models.
var openVoiceRuntime = realtime.OpenRuntime

func (e *engine) Listen(on bool) {
	e.mu.Lock()
	e.desired = on
	e.mu.Unlock()
	select {
	case e.control <- struct{}{}:
	default:
	}
}

func (e *engine) Say(text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	select {
	case e.input <- text:
	default:
		e.log.Warn("voice input queue is full")
	}
}

func (e *engine) Interrupt() {
	select {
	case e.interrupt <- struct{}{}:
	default:
	}
}

func (e *engine) setVoice(phase domain.VoicePhase, partial, problem string) {
	e.mu.Lock()
	e.voice = domain.Voice{Phase: phase, Partial: partial, Problem: problem}
	e.mu.Unlock()
	e.changed()
}

func (e *engine) wantMic() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.desired
}

func (e *engine) addTurn(turn domain.Turn) {
	e.mu.Lock()
	for i := len(e.turns) - 1; i >= 0; i-- {
		if e.turns[i].ID == turn.ID {
			e.turns[i] = turn
			e.mu.Unlock()
			e.changed()
			return
		}
	}
	e.turns = append(e.turns, turn)
	if len(e.turns) > 200 {
		e.turns = e.turns[len(e.turns)-200:]
	}
	e.mu.Unlock()
	e.changed()
}

type voiceRun struct {
	*realtime.Runtime
	ctx          context.Context
	cancel       context.CancelFunc
	cleanup      func()
	audio        bool
	reply        domain.Turn
	response     string
	announcement bool
	// refs are the goals and posts a response talks about, by response ID,
	// for a delivery accepted before its response began (ADR 027).
	refs     map[string][]domain.TurnAction
	playing  bool
	playDone chan playbackResult
	dialogue []llm.Message
	cascade  bool
}

func (c *voiceRun) Close() error {
	err := c.Runtime.Close()
	c.release()
	return err
}

func (c *voiceRun) release() {
	if c.cleanup != nil {
		c.cleanup()
		c.cleanup = nil
	}
}

type playbackResult struct {
	response string
	err      error
}

func (e *engine) voiceLoop(host *server.Server, model llm.Model) {
	var call *voiceRun
	var events <-chan realtime.Event
	var playback <-chan playbackResult
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	stop := func() {
		if call == nil {
			return
		}
		e.setLive(nil)
		call.cancel()
		if call.audio {
			_ = e.audio.Stop()
		}
		_ = call.Close()
		e.finishReply(call, false, true)
		e.consolidate(call, model)
		call, events, playback = nil, nil, nil
		if e.ctx.Err() == nil {
			e.applyPresence()
		}
	}
	defer stop()
	open := func(audio bool) bool {
		if call != nil && call.audio == audio {
			return true
		}
		stop()
		if audio {
			e.setVoice(domain.VoiceStarting, "", "")
		}
		var err error
		call, err = e.openVoice(host, model, audio)
		if err != nil {
			e.log.Warn("open realtime conversation", "err", err)
			e.setVoice(domain.VoiceOff, "", voiceOpenProblem(err))
			return false
		}
		if !e.setLive(call) {
			call.cancel()
			_ = call.Close()
			call = nil
			e.setVoice(domain.VoiceOff, "", "")
			return false
		}
		if !call.cascade {
			e.injectPage(call, true)
		}
		events, playback = call.Events(), call.playDone
		if audio {
			e.setVoice(domain.VoiceListening, "", "")
		}
		return true
	}
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-e.control:
			if e.wantMic() {
				open(true)
			} else {
				stop()
				e.setVoice(domain.VoiceOff, "", "")
			}
		case text := <-e.input:
			e.clearRest()
			if open(e.wantMic()) {
				if !call.cascade {
					e.injectPage(call, true)
				}
				err := call.SendText(text)
				if errors.Is(err, realtime.ErrInputBusy) {
					_ = call.Interrupt()
					err = call.SendText(text)
				}
				if err != nil {
					e.log.Warn("send typed turn", "err", err)
					continue
				}
				e.userTurn(call, text, true)
			}
		case <-e.interrupt:
			if call != nil {
				_ = call.Interrupt()
			}
		case event, ok := <-events:
			if !ok {
				stop()
				e.setVoice(domain.VoiceOff, "", "The voice session ended.")
				continue
			}
			e.voiceEvent(call, event)
		case outcome := <-playback:
			if outcome.response == call.response {
				if outcome.err == nil {
					_ = call.PlaybackStarted(outcome.response)
					_ = call.PlaybackCompleted(outcome.response)
				}
				e.finishReply(call, outcome.err == nil, outcome.err != nil)
				e.idle(call)
			}
		case <-ticker.C:
			if call == nil && e.shouldWake() {
				e.Listen(true)
			}
			if call != nil && call.audio && e.Orb.Snapshot().Settings.Proactivity != application.Quiet {
				if err := e.scheduler.QueueFeed(call.Enqueue); err != nil && e.ctx.Err() == nil {
					e.log.Warn("queue proactive notices", "err", err)
				}
			}
			e.changed()
		}
	}
}

func (e *engine) openVoice(host *server.Server, model llm.Model, audio bool) (*voiceRun, error) {
	settings := e.Orb.Snapshot().Settings
	ctx, cancel := context.WithCancel(e.ctx)
	// Optional tools stay out of the fixed voice prompt (qwen-audio-agent deep-dive §3).
	quietFrom, quietUntil := settings.QuietFrom, settings.QuietUntil
	tools := e.optionalVoiceTools(host, model, settings)
	_, page := tools[toolLookAtPage]
	opts := realtime.RuntimeOptions{
		Owner:         owner,
		ResultsSince:  time.Now(),
		Cwd:           settings.Workspace,
		OptionalTools: tools,
		Profile:       voiceProfile(e.Orb.Snapshot(), page),
		Arbitration:   realtime.DefaultArbitrationPolicy(),
		QuietHours:    inQuietHours(quietFrom, quietUntil, time.Now()),
		ShouldYield: func() bool {
			return inQuietHours(quietFrom, quietUntil, time.Now())
		},
		OnBargeIn: func(m realtime.BargeInMetric) {
			if e.log != nil {
				e.log.Debug("voice barge-in", "outcome", m.Outcome, "overlap_ms", m.Overlap.Milliseconds(), "interrupted", m.Interrupted, "backchannel", m.Backchannel)
			}
		},
		OnPresence: e.requestPresence,
		OnNote: func(ctx context.Context, say, body string) error {
			if err := e.publishNote(ctx, say, body); err != nil {
				if e.log != nil {
					e.log.Warn("publish voice note", "err", err)
				}
				return err
			}
			return nil
		},
	}
	// The skill pin is applied once, when the session opens (ADR 020).
	cfg := realtime.Config{Language: string(settings.Language), Voice: settings.Voice, TextOnly: !audio, Instructions: e.skillSessionPrompt()}
	var endpointFn func(string) string
	if e.speechReg != nil {
		endpointFn = e.speechReg.RealtimeEndpoint
	}
	provider, id, cleanup := factory.SelectWithOptions(ctx, settings, model, &keychain.Store{}, e.log, factory.Options{
		Ear:      e.ear,
		Speech:   e.ttsRouter,
		Endpoint: endpointFn,
	})
	e.bindPage(provider)
	r, err := openVoiceRuntime(ctx, provider, cfg, e.tasks, opts)
	if err != nil && id != "cascade" {
		if e.log != nil {
			e.log.Warn("realtime provider unavailable; falling back to cascade", "provider", id, "err", err)
		}
		if cleanup != nil {
			cleanup()
		}
		fallback := cascade.NewCustom(model, e.ear, e.ttsRouter)
		e.bindPage(fallback)
		provider, cleanup = fallback, fallback.Close
		r, err = openVoiceRuntime(ctx, provider, cfg, e.tasks, opts)
	}
	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		cancel()
		return nil, fmt.Errorf("open voice session: %w", err)
	}
	call := &voiceRun{Runtime: r, ctx: ctx, cancel: cancel, cleanup: cleanup, audio: audio, playDone: make(chan playbackResult, 2), cascade: provider.ID() == "cascade"}
	if audio {
		err := e.audio.Start(ctx, func(pcm []float32) {
			_ = r.SendAudio(protocol.PCMFrame(protocol.AudioIn, pcm)[1:])
		})
		if err != nil {
			cancel()
			_ = call.Close()
			return nil, err
		}
		e.mu.Lock()
		e.micReady = application.Dependency{State: application.Ready, Progress: -1}
		e.mu.Unlock()
	}
	return call, nil
}

func (e *engine) optionalVoiceTools(host *server.Server, model llm.Model, settings application.Settings) map[string]realtime.ToolHandler {
	var tools map[string]realtime.ToolHandler
	if settings.Visual == "on-demand" || settings.Visual == "live" {
		tools = screenTools(screen.Screen{Host: host}, model)
	}
	if e.memory != nil {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		tools[memory.ToolName] = memory.Service{Store: e.memory}.Tool(settings.MemoryLibrary)
	}
	if e.store != nil {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		tools[contextindex.ToolName] = contextindex.RecallTool(e.store.ContextIndex())
	}
	if host != nil {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		if e.pages == nil {
			e.pages = newPageTools()
		}
		if e.pages.apply == nil {
			e.pages.apply = e.SetPage
		}
		for name, handler := range e.pages.handlers(host) {
			tools[name] = handler
		}
	}
	if tools == nil {
		tools = map[string]realtime.ToolHandler{}
	}
	for name, handler := range e.appearanceTools() {
		tools[name] = handler
	}
	if root := e.skillRoot(); root != "" {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		for name, handler := range skillTools(root) {
			tools[name] = handler
		}
	}
	return tools
}

func screenTools(capture screen.Screen, model llm.Model) map[string]realtime.ToolHandler {
	visual := perception.Visual{Screen: capture, Model: model}
	const name = "look_at_screen"
	return map[string]realtime.ToolHandler{
		name: {
			Tool: realtime.Tool{Name: name, Description: "Look at the current screen when the user asks about it.",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{
					"question": map[string]any{"type": "string"},
				}, "required": []string{"question"}}},
			Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
				var args struct {
					Question string `json:"question"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return nil, err
				}
				return visual.Look(ctx, args.Question)
			},
		},
	}
}

func (e *engine) userTurn(call *voiceRun, text string, typed bool) {
	if text == "" {
		return
	}
	turn := domain.Turn{ID: domain.TurnID(rand.Text()), Speaker: domain.SpeakerUser,
		Text: text, At: time.Now(), Typed: typed, Done: true,
	}
	e.addTurn(turn)
	e.saveTurn(turn)
	call.addDialogue(llm.Message{Role: "user", Content: text})
	e.setVoice(domain.VoiceThinking, "", "")
}

func (e *engine) voiceEvent(call *voiceRun, event realtime.Event) {
	e.observe.ObserveVoice(event)
	switch event.Kind {
	case realtime.SpeechStarted, realtime.TranscriptPartial:
		e.clearRest()
		e.setVoice(domain.VoiceHearing, event.Text, "")
	case realtime.SpeechStopped:
		if event.Abandoned {
			e.idle(call)
		}
	case realtime.TranscriptFinal:
		e.clearRest()
		if call != nil && !call.cascade {
			e.injectPage(call, true)
		}
		e.userTurn(call, event.Text, false)
	case realtime.ResponseStarted:
		e.beginResponse(call, event)
	case realtime.ResponseText:
		if call.response == event.ResponseID && event.Text != "" {
			call.reply.Text += event.Text
			shown := call.reply
			if caption, note := realtime.StageCaption(call.reply.Text); note != "" {
				shown.Text = caption
			}
			e.addTurn(shown)
		}
	case realtime.ResponseAudio:
		e.playResponse(call, event)
	case realtime.ResponseDone:
		if call.response != event.ResponseID {
			return
		}
		if call.playing && !event.Interrupted {
			e.waitPlayback(call)
		} else {
			e.finishReply(call, false, event.Interrupted)
			e.idle(call)
		}
	case realtime.PlaybackDuck:
		e.setPlaybackGain(duckedPlaybackGain)
	case realtime.PlaybackUnduck:
		e.setPlaybackGain(fullPlaybackGain)
	case realtime.PlaybackFlush:
		e.audio.Flush()
		e.setPlaybackGain(fullPlaybackGain)
		e.finishReply(call, false, true)
	case realtime.DeliveryChanged:
		if err := e.scheduler.ObserveDelivery(e.ctx, event); err != nil && e.ctx.Err() == nil {
			e.log.Warn("save proactive delivery", "err", err)
		}
		e.referenceDelivery(call, event)
		e.changed()
	case realtime.Error:
		e.log.Warn("realtime provider reported an error")
		e.setVoice(domain.VoiceOff, "", "The voice provider could not finish the turn.")
	}
}

func (e *engine) setPlaybackGain(gain float32) {
	if e == nil || e.audio == nil {
		return
	}
	type playbackGain interface {
		SetPlaybackGain(float32)
	}
	if g, ok := e.audio.(playbackGain); ok {
		g.SetPlaybackGain(gain)
	}
}

func (e *engine) beginResponse(call *voiceRun, event realtime.Event) {
	e.finishReply(call, false, true)
	call.response = event.ResponseID
	call.announcement = event.DeliveryID != ""
	call.reply = domain.Turn{ID: domain.TurnID(rand.Text()), Speaker: domain.SpeakerOrb, At: time.Now()}
	if refs := call.refs[event.ResponseID]; len(refs) > 0 {
		call.reply.Actions = append(call.reply.Actions, refs...)
		delete(call.refs, event.ResponseID)
	}
}

func (e *engine) idle(call *voiceRun) {
	changed := e.applyPresence()
	if changed && !e.wantMic() {
		return
	}
	if changed && e.wantMic() && (call == nil || !call.audio) {
		return
	}
	phase := domain.VoiceOff
	if call != nil && call.audio {
		phase = domain.VoiceListening
	}
	e.setVoice(phase, "", "")
}

func (e *engine) playResponse(call *voiceRun, event realtime.Event) {
	if !call.audio || call.response != event.ResponseID {
		return
	}
	frame := make([]byte, 1+len(event.Audio))
	frame[0] = protocol.AudioOut
	copy(frame[1:], event.Audio)
	pcm, err := protocol.DecodePCM(frame, protocol.AudioOut)
	if err != nil {
		return
	}
	e.audio.Play(pcm)
	if !call.playing {
		call.playing = true
		e.setVoice(domain.VoiceSpeaking, "", "")
		if audio, ok := e.audio.(interface{ PlaybackStart() <-chan bool }); ok {
			go func(id string, started <-chan bool) {
				select {
				case started := <-started:
					if started {
						_ = call.PlaybackStarted(id)
					}
				case <-call.ctx.Done():
				}
			}(event.ResponseID, audio.PlaybackStart())
		} else {
			_ = call.PlaybackStarted(event.ResponseID)
		}
	}
}

func (e *engine) waitPlayback(call *voiceRun) {
	id := call.response
	var wait func(context.Context) error
	if audio, ok := e.audio.(interface {
		SealPlayback() func(context.Context) error
	}); ok {
		wait = audio.SealPlayback()
	} else {
		wait = func(ctx context.Context) error {
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			for e.audio.Playing() {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-tick.C:
				}
			}
			return nil
		}
	}
	go func() {
		err := wait(call.ctx)
		select {
		case call.playDone <- playbackResult{response: id, err: err}:
		case <-call.ctx.Done():
		}
	}()
}

func (e *engine) finishReply(call *voiceRun, heard, interrupted bool) {
	turn := call.reply
	if turn.Text != "" && !turn.Done {
		turn.Actions = withRefs(turn.Actions, e.linkedRefs(turn.Text))
		full := turn.Text
		caption, note := realtime.StageCaption(full)
		if note != "" {
			turn.Text = caption
			if !interrupted {
				if err := e.publishNote(call.ctx, caption, note); err != nil && e.log != nil {
					e.log.Warn("publish voice note", "err", err)
				}
			}
		}
		turn.Done = true
		turn.Interrupted = interrupted
		if heard {
			turn.Spoken = len(turn.Text)
		}
		e.addTurn(turn)
		e.saveTurn(turn)
		// A background announcement is not an answer to the last user turn.
		if !interrupted && !call.announcement {
			call.addDialogue(llm.Message{Role: "assistant", Content: full})
		}
	}
	call.reply, call.response, call.playing = domain.Turn{}, "", false
}

func (e *engine) requestPresence(awake bool) {
	e.mu.Lock()
	if awake {
		e.pending = presenceWake
	} else {
		e.pending = presenceRest
	}
	live := e.live != nil
	e.mu.Unlock()
	if !live {
		e.applyPresence()
	}
}

func (e *engine) clearRest() {
	e.mu.Lock()
	if e.pending == presenceRest {
		e.pending = presenceNone
	}
	e.mu.Unlock()
}

func (e *engine) applyPresence() bool {
	e.mu.Lock()
	pending := e.pending
	e.pending = presenceNone
	e.mu.Unlock()
	switch pending {
	case presenceWake:
		e.Listen(true)
		return true
	case presenceRest:
		e.Listen(false)
		return true
	default:
		return false
	}
}

func (e *engine) shouldWake() bool {
	if e.scheduler == nil {
		return false
	}
	settings := e.Orb.Snapshot().Settings
	if settings.Proactivity == application.Quiet || inQuietHours(settings.QuietFrom, settings.QuietUntil, time.Now()) {
		return false
	}
	return e.scheduler.NeedsSpeech()
}

func (e *engine) publishNote(ctx context.Context, say, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("a note needs text")
	}
	if len(body) > 64<<10 {
		return errors.New("a note is too long")
	}
	say = strings.TrimSpace(say)
	if say == "" {
		say, _ = realtime.StageCaption(body)
	}
	composer := e.notes
	if composer == nil {
		if e.surfaces == nil {
			return errors.New("the feed is unavailable")
		}
		composer = &surface.PostComposer{Store: e.surfaces}
	}
	sum := sha256.Sum256([]byte(body))
	id := "note-" + hex.EncodeToString(sum[:8])
	_, err := composer.Compose(ctx, surface.ComposeEvent{
		ID: id, TopicKey: "voice-" + id, Kind: domain.PostBrief, Rank: domain.FeedQuiet,
		Headline: say, Text: body, Role: domain.CommentExecutor,
	})
	if err != nil {
		return fmt.Errorf("publish voice note: %w", err)
	}
	return nil
}

func (e *engine) saveTurn(turn domain.Turn) {
	if e.store == nil {
		return
	}
	if err := e.store.SaveTurn(turn); err != nil {
		e.log.Warn("save conversation turn", "err", err)
	}
	if strings.TrimSpace(turn.Text) != "" {
		err := e.store.ContextIndex().Upsert(e.ctx, contextindex.Record{
			ID:        string(turn.ID),
			Kind:      contextindex.KindTurn,
			Title:     string(turn.Speaker),
			Body:      turn.Text,
			UpdatedAt: turn.At,
		})
		if err != nil && e.ctx.Err() == nil {
			e.log.Warn("index conversation turn", "err", err)
		}
	}
}

func (c *voiceRun) addDialogue(message llm.Message) {
	c.dialogue = append(c.dialogue, message)
	if len(c.dialogue) > 24 {
		c.dialogue = c.dialogue[len(c.dialogue)-24:]
	}
}

func (e *engine) consolidate(call *voiceRun, model llm.Model) {
	if e.ctx.Err() != nil || len(call.dialogue) == 0 {
		return
	}
	extractor := memory.Extractor{Memory: memory.Service{Store: e.memory}, Model: model}
	ctx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	defer cancel()
	if err := extractor.Consolidate(ctx, "", call.dialogue); err != nil && e.ctx.Err() == nil {
		e.log.Warn("consolidate conversation memory", "err", err)
	}
}

func inQuietHours(fromStr, untilStr string, now time.Time) bool {
	if fromStr == "" || untilStr == "" {
		return false
	}
	from, ok1 := parseHM(fromStr)
	until, ok2 := parseHM(untilStr)
	if !ok1 || !ok2 {
		return false
	}
	mins := now.Hour()*60 + now.Minute()
	if from == until {
		return true
	}
	if from < until {
		return mins >= from && mins < until
	}
	return mins >= from || mins < until
}

func parseHM(s string) (int, bool) {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// voiceProfile is what the voice prompt states about this Orb: the model its
// Main Agent runs on, the hands it may use now, and what it can see, so it
// neither guesses nor denies them (realtime.BuildInstructions).
func voiceProfile(st application.State, page bool) realtime.Profile {
	p := realtime.Profile{Language: string(st.Settings.Language), Model: st.Settings.BrainModel, Screen: st.Settings.Visual, Page: page}
	for _, a := range st.Agents {
		if !a.Enabled {
			continue
		}
		switch a.Availability {
		// Agents still being probed count as hands: work handed off waits for
		// one, and the prompt is fixed for the conversation.
		case domain.AgentReady, domain.AgentProbing, domain.AgentUnknown, "":
			p.Hands = append(p.Hands, a.Name)
		case domain.AgentNeedsAuth:
			p.SigningIn = append(p.SigningIn, a.Name)
		}
	}
	return p
}

func voiceOpenProblem(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, prefix := range []string{
		"open voice session: ",
		"open voice provider: ",
		"open cascade recognition: ",
	} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "Orb could not open the voice session."
	}
	return msg
}
