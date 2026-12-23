package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"fmt"

	"orb.local/core/application"
	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/perception"
	"orb.local/core/plugin"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/keychain"
	screen "orb.local/orbd/infrastructure/perception"
	"orb.local/orbd/infrastructure/plugins"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/realtime/factory"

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

func (e *engine) Listen(on bool) { e.listen(on, false) }

func (e *engine) ListenWithBriefing() { e.listen(true, true) }

func (e *engine) listen(on, explicit bool) {
	e.mu.Lock()
	if !on && e.desired {
		e.returns.last = time.Now()
	}
	e.returns.requested = on && explicit && !e.desired
	e.desired = on
	e.mu.Unlock()
	select {
	case e.control <- struct{}{}:
	default:
	}
}

// A paste and send may follow draft onset in the same UI tick. A single
// ordered lane prevents a delayed interrupt from canceling the correction.
type voiceInput struct {
	text      string
	interrupt bool
}

func (e *engine) Say(text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	e.inputMu.Lock()
	defer e.inputMu.Unlock()
	select {
	case e.input <- voiceInput{text: text}:
	default:
		e.log.Warn("voice input queue is full")
	}
}

func (e *engine) Interrupt() {
	e.inputMu.Lock()
	defer e.inputMu.Unlock()
	// Retire queued instructions too. The consumer may already have one
	// in flight, so always deliver the interruption before any later text.
	for {
		select {
		case <-e.input:
		default:
			e.input <- voiceInput{interrupt: true}
			return
		}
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
	warm chan struct{}
	*realtime.Runtime
	ctx          context.Context
	cancel       context.CancelFunc
	cleanup      func()
	audio        bool
	reply        domain.Turn
	progress     bool
	response     string
	announcement bool
	// refs are the goals and posts a response talks about, by response ID,
	// for a delivery accepted before its response began (ADR 027).
	refs         map[string][]domain.TurnAction
	playing      bool
	playDone     chan playbackResult
	dialogue     []llm.Message
	library      string
	cascade      bool
	started      time.Time
	firstAudio   time.Duration
	correction   *bool
	audioNoted   bool
	speechFailed bool
}

func (c *voiceRun) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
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
			e.mu.Lock()
			on, explicit := e.desired, e.returns.requested
			e.returns.requested = false
			e.mu.Unlock()
			if on {
				var brief *realtime.ReturnBrief
				if explicit {
					brief = e.takeReturn(time.Now())
				}
				if open(true) && brief != nil {
					if err := call.OfferReturn(*brief); err != nil && e.ctx.Err() == nil {
						e.log.Warn("offer return briefing", "err", err)
					}
				}
			} else {
				stop()
				e.setVoice(domain.VoiceOff, "", "")
			}
		case input := <-e.input:
			if input.interrupt {
				if call != nil {
					_ = call.Interrupt()
				}
				continue
			}
			text := input.text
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
	if e.speechReg != nil {
		settings = e.speechReg.VoiceSettings(settings)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	// The prompt, tool calls and session-end extraction must address
	// one library even if the user changes selection while we drain.
	if e.memory != nil && settings.MemoryLibrary == "" {
		library, err := e.memory.Selected(ctx)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("resolve voice library: %w", err)
		}
		settings.MemoryLibrary = library
	}
	// Optional tools stay out of the fixed voice prompt (qwen-audio-agent deep-dive §3).
	quietFrom, quietUntil := settings.QuietFrom, settings.QuietUntil
	tools := e.optionalVoiceTools(host, model, settings)
	_, page := tools[toolLookAtPage]
	opts := realtime.RuntimeOptions{
		Owner:         owner,
		ResultsSince:  time.Now(),
		Cwd:           settings.Workspace,
		OptionalTools: tools,
		Profile:       e.voiceProfile(e.Orb.Snapshot(), page),
		Arbitration:   e.arbitration(),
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
		OnTool: func(name, args, summary string, ok bool) {
			if name == memory.ToolName || name == contextindex.ToolName {
				return
			}
			if name == realtime.AnnotateScreen {
				if e.log != nil {
					if op, status := annotationOutcome(args, summary, ok); status != "" {
						e.log.Info("voice annotation finished", "operation", op, "status", status)
					}
				}
				return
			}
			if e.plugins == nil || name == computerTool || name == "look_at_screen" {
				return
			}
			e.plugins.Dispatch(context.Background(), "tool.after", map[string]any{"tool": name, "summary": summary})
			e.plugins.NoteVoice(plugins.VoiceSample{ToolOK: &ok})
		},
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
	if e.memory != nil {
		prefs, err := (memory.Service{Store: e.memory}).Preferences(ctx, settings.MemoryLibrary)
		if err != nil {
			if e.log != nil {
				e.log.Warn("voice preferences unavailable")
			}
		} else if prefs != "" {
			cfg.Instructions = strings.TrimSpace(cfg.Instructions + "\n\n" + prefs)
		}
	}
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
	if c, ok := provider.(*cascade.Provider); ok {
		c.TraceScope = e.trace.scope
		c.TraceDrawing = e.trace.drawing
		c.TraceTask = e.trace.task
		c.TraceDraft = e.trace.draft
		c.Continuation = e.continuationFor(settings.MemoryLibrary)
	}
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
		fallback.TraceScope = e.trace.scope
		fallback.TraceDrawing = e.trace.drawing
		fallback.TraceTask = e.trace.task
		fallback.TraceDraft = e.trace.draft
		fallback.Continuation = e.continuationFor(settings.MemoryLibrary)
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
	call := &voiceRun{library: settings.MemoryLibrary, Runtime: r, ctx: ctx, cancel: cancel, cleanup: cleanup, audio: audio, playDone: make(chan playbackResult, 2), cascade: provider.ID() == "cascade"}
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
		if host != nil && settings.Visual == "live" && call.cascade {
			call.warm = make(chan struct{}, 1)
			go warmWindow(ctx, host, call.warm)
		}
		if host != nil && settings.Visual == "live" && r.Capabilities().Images {
			go streamDesktop(ctx, host, r)
		}
	}
	if e.plugins != nil {
		e.plugins.Dispatch(ctx, "session.start", map[string]any{"audio": audio})
	}
	return call, nil
}

func (e *engine) optionalVoiceTools(host *server.Server, model llm.Model, settings application.Settings) map[string]realtime.ToolHandler {
	var tools map[string]realtime.ToolHandler
	if settings.Visual == "on-demand" || settings.Visual == "live" {
		tools = e.screenTools(screen.Screen{Host: host}, model)
		if host != nil {
			tools[computerTool] = tracedComputerSteps(host, e.trace)
			tools[realtime.AnnotateScreen] = annotationTool(host, model, tools[computerTool])
		}
	}
	if e.memory != nil {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		tools[memory.ToolName] = e.trace.memoryTool(memory.Service{Store: e.memory}.Tool(settings.MemoryLibrary))
	}
	if e.store != nil {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		tools[contextindex.ToolName] = e.trace.memoryTool(contextindex.RecallTool(voiceHistory{Index: e.store.ContextIndex(), engine: e}))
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
	if e.scheduler != nil {
		reminder := e.scheduler.ReminderTool()
		schedule := reminder.Run
		reminder.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
			if turn, ok := realtime.ToolTurnFrom(ctx); !ok || !turn.User {
				return nil, errors.New("a reminder requires a current user request")
			}
			return schedule(ctx, raw)
		}
		tools[reminder.Tool.Name] = reminder
	}
	for name, handler := range e.appearanceTools() {
		if name == toolSetAppearance && e.plugins != nil && (!e.plugins.Enabled(plugin.IDAppearance) || !plugins.ParseSelfLook(e.plugins.Effective(plugin.IDAppearance))) {
			continue
		}
		tools[name] = handler
	}
	if e.plugins != nil {
		for _, tool := range e.plugins.VoiceTools() {
			qualified := tool
			tools[qualified.Name] = realtime.ToolHandler{
				Tool: realtime.Tool{
					Name: qualified.Name, Description: qualified.Description,
					Parameters: jsonObject(qualified.Input),
				},
				Run: func(ctx context.Context, args json.RawMessage) (any, error) {
					if reason, deny := e.plugins.BeforeTool(ctx, qualified.Name, args); deny {
						return nil, errors.New(reason)
					}
					return e.plugins.CallVoice(ctx, qualified.Name, args)
				},
			}
		}
	}
	if root := e.skillRoot(); root != "" {
		if tools == nil {
			tools = map[string]realtime.ToolHandler{}
		}
		for name, handler := range skillTools(root) {
			tools[name] = handler
		}
		e.markPluginSkills(tools)
	}
	if e.plugins != nil {
		for _, tool := range e.plugins.VoiceReadTools() {
			qualified := tool
			tools[qualified.Name] = realtime.ToolHandler{
				Tool: realtime.Tool{
					Name: qualified.Name, Description: qualified.Description,
					Parameters: jsonObject(qualified.Input),
				},
				Run: func(ctx context.Context, args json.RawMessage) (any, error) {
					switch qualified.Name {
					case "plugin_list":
						return e.plugins.ListText(), nil
					case "plugin_view":
						var body struct {
							ID string `json:"id"`
						}
						if err := json.Unmarshal(args, &body); err != nil {
							return nil, err
						}
						return e.plugins.ViewText(domain.PluginID(body.ID))
					default:
						return nil, errors.New("That plugin tool is read-only.")
					}
				},
			}
		}
	}
	return tools
}

func (e *engine) arbitration() realtime.ArbitrationPolicy {
	policy := realtime.DefaultArbitrationPolicy()
	if e.plugins == nil {
		return policy
	}
	voice := plugins.ParseVoice(e.plugins.Effective(plugin.IDVoice))
	policy.BackchannelGuard = voice.Backchannel
	if voice.BackchannelWindow > 0 {
		policy.MinBargeInDuration = voice.BackchannelWindow
	}
	return policy
}

func jsonObject(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return map[string]any{"type": "object"}
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return map[string]any{"type": "object"}
	}
	return obj
}

func (e *engine) markPluginSkills(tools map[string]realtime.ToolHandler) {
	if e.plugins == nil {
		return
	}
	owned := map[string]string{}
	for _, skill := range e.plugins.Skills() {
		name := skill.Name
		if name == "" {
			continue
		}
		owned[name] = string(skill.Plugin)
	}
	if len(owned) == 0 {
		return
	}
	if view, ok := tools[toolViewSkill]; ok && view.Run != nil {
		inner := view.Run
		view.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
			var args struct {
				Name string `json:"name"`
				File string `json:"file"`
			}
			if json.Unmarshal(raw, &args) == nil {
				for _, ref := range e.plugins.Skills() {
					if ref.Name != args.Name && filepath.Base(ref.Name) != args.Name {
						continue
					}
					text, ok, err := pluginSkillText(ref, args.File)
					if !ok {
						break
					}
					if err != nil {
						return nil, err
					}
					return map[string]any{"text": text, "plugin": string(ref.Plugin)}, nil
				}
			}
			return inner(ctx, raw)
		}
		tools[toolViewSkill] = view
	}
	if list, ok := tools[toolListSkills]; ok && list.Run != nil {
		inner := list.Run
		list.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
			out, err := inner(ctx, raw)
			if err != nil {
				return nil, err
			}
			body, _ := out.(map[string]any)
			if body == nil {
				body = map[string]any{}
			}
			names, _ := body["names"].([]string)
			for name := range owned {
				names = append(names, name)
			}
			body["names"] = names
			body["plugins"] = owned
			return body, nil
		}
		tools[toolListSkills] = list
	}
}

func pluginSkillText(ref plugins.SkillRef, file string) (string, bool, error) {
	base := filepath.Join(ref.Dir, filepath.FromSlash(ref.Name))
	info, err := os.Stat(base)
	if err != nil {
		return "", false, nil
	}
	target := base
	if info.IsDir() {
		if file == "" {
			file = "SKILL.md"
		}
		target = filepath.Join(base, filepath.FromSlash(file))
	} else if file != "" {
		target = filepath.Join(filepath.Dir(base), filepath.FromSlash(file))
	}
	rel, err := filepath.Rel(ref.Dir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", true, errors.New("That file is outside the plugin.")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", true, err
	}
	return string(data), true, nil
}

func (e *engine) screenTools(capture screen.Screen, model llm.Model) map[string]realtime.ToolHandler {
	visual := perception.Visual{Screen: tracedScreen{capture, e.trace}, Model: model}
	const name = "look_at_screen"
	return map[string]realtime.ToolHandler{
		name: {
			Tool: realtime.Tool{Name: name, Description: "Look at the current screen when the user asks about it.",
				Parameters: map[string]any{"type": "object", "properties": map[string]any{
					"question": map[string]any{"type": "string"},
				}, "required": []string{"question"}}},
			Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
				if turn, ok := realtime.ToolTurnFrom(ctx); !ok || !turn.User {
					return nil, errors.New("screen reading needs a user turn")
				}
				var args struct {
					Question string `json:"question"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return nil, err
				}
				// A settings edit can revoke access while this call is still open.
				mode := e.Orb.Snapshot().Settings.Visual
				if mode != "live" && mode != "on-demand" {
					return nil, realtime.ErrScreenOff
				}
				answer, err := visual.Look(ctx, args.Question)
				if errors.Is(err, screen.ErrRecordingRequired) {
					return recordingSetup(), nil
				}
				if e.trace != nil {
					turn, _ := realtime.ToolTurnFrom(ctx)
					e.trace.log.Info("display_analysis", "response", traceID(turn.ResponseID), "call", traceID(turn.CallID), "answered", err == nil && answer != "")
				}
				return answer, err
			},
		},
	}
}

func (e *engine) userTurn(call *voiceRun, text string, typed bool) {
	if text == "" {
		return
	}
	if typed && call != nil {
		e.trace.steer(call.response, true)
	}
	turn := domain.Turn{ID: domain.TurnID(rand.Text()), Speaker: domain.SpeakerUser,
		Text: text, At: time.Now(), Typed: typed, Done: true,
	}
	e.mu.Lock()
	e.returns.last = turn.At
	e.returns.ready = nil
	e.returns.focus = ""
	e.mu.Unlock()
	e.addTurn(turn)
	e.saveTurn(turn)
	call.addDialogue(llm.Message{Role: "user", Content: text})
	if e.plugins != nil {
		e.plugins.Dispatch(call.ctx, "turn.user", map[string]any{"typed": typed})

	}
	e.setVoice(domain.VoiceThinking, "", "")
}

func (e *engine) voiceEvent(call *voiceRun, event realtime.Event) {
	e.observe.ObserveVoice(event)
	switch event.Kind {
	case realtime.SpeechStarted, realtime.TranscriptPartial:
		if event.Kind == realtime.SpeechStarted && call != nil {
			e.trace.steer(call.response, false)
			select {
			case call.warm <- struct{}{}:
			default:
			}
		}
		e.clearRest()
		e.setVoice(domain.VoiceHearing, event.Text, "")
	case realtime.SpeechStopped:
		if event.Abandoned {
			e.idle(call)
		}
	case realtime.TranscriptFinal:
		if event.Outcome == realtime.OutcomeCarriedLive {
			return
		}
		e.clearRest()
		if call != nil && !call.cascade {
			e.injectPage(call, true)
		}
		e.userTurn(call, event.Text, false)
	case realtime.ResponseStarted:
		e.beginResponse(call, event)
	case realtime.ResponseProgress, realtime.ResponseText:
		if call.response == event.ResponseID && event.Text != "" {
			// Keep the same stage row. A provisional spoken status does
			// not take space from the final answer or become a Feed note.
			if call.progress {
				call.reply.Text = ""
				call.reply.Spoken = 0
			} else if call.reply.Text != "" && event.Kind == realtime.ResponseProgress {
				return
			}
			call.progress = event.Kind == realtime.ResponseProgress
			call.reply.Text += event.Text
			shown := call.reply
			if caption, note := call.caption(call.reply.Text); note != "" {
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
		call.correction = event.Correction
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
		if call.playing && call.response == event.ResponseID {
			e.setVoice(domain.VoiceSpeaking, "", "")
		}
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
		e.log.Warn("realtime provider reported an error", "stage", event.FailureStage)
		if event.FailureStage == "result_readout" {
			// A missing narration is a turn error. It cannot disconnect a
			// working microphone or create a fictitious assistant message.
			if event.ResponseID != "" && event.ResponseID == call.response && !call.announcement {
				e.finishReply(call, false, true)
				e.idleWithProblem(call, "The voice provider could not finish the turn.")
			}
			return
		}
		// Cascade can report a local planning failure and still deliver
		// its failure caption. Only the matching public turn can finish it.
		if event.FailureStage == "geometry_generation" && event.ResponseID != "" && event.ResponseID == call.response && !call.announcement && !call.progress && call.reply.Text != "" {
			return
		}
		if event.FailureStage == "speech_synthesis" && !call.announcement && event.ResponseID == call.response && !call.progress && call.reply.Text != "" {
			// Keep the completed caption. A partial audio drain cannot
			// establish that the full answer was heard.
			call.speechFailed = true
			return
		}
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
	call.started = time.Now()
	call.audioNoted = false
	call.speechFailed = false
	call.firstAudio = 0
	call.correction = nil
	call.reply = domain.Turn{ID: domain.TurnID(rand.Text()), ResultTaskID: event.ResultTaskID(), Speaker: domain.SpeakerOrb, At: time.Now()}
	if e.trace != nil && !call.announcement {
		e.trace.log.Info("reply", "at_us", e.trace.tick(call.started), "response", traceID(event.ResponseID), "reply_id", string(call.reply.ID), "voice", call.audio)
	}
	if refs := call.refs[event.ResponseID]; len(refs) > 0 {
		call.reply.Actions = append(call.reply.Actions, refs...)
		delete(call.refs, event.ResponseID)
	}
}

func (e *engine) idle(call *voiceRun) {
	e.idleWithProblem(call, "")
}

func (e *engine) idleWithProblem(call *voiceRun, problem string) {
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
	e.setVoice(phase, "", problem)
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
	if !call.audioNoted {
		call.audioNoted = true
		if !call.started.IsZero() {
			call.firstAudio = time.Since(call.started)
		}
	}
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

// Preserve the complete text of short reports when there is no audio.
func (call *voiceRun) caption(text string) (string, string) {
	if !call.audio && call.announcement && utf8.RuneCountInString(text) <= realtime.MaxReportRunes {
		return text, ""
	}
	return realtime.StageCaption(text)
}

func (e *engine) finishReply(call *voiceRun, heard, interrupted bool) {
	// Playout can drain during a provisional hold. A later redirect
	// then has no old audio to flush and must start at normal volume.
	if heard && call.playing {
		e.setPlaybackGain(fullPlaybackGain)
	}
	turn := call.reply
	if turn.Text != "" && !turn.Done {
		turn.Actions = withRefs(turn.Actions, e.linkedRefs(turn.Text))
		full := turn.Text
		caption, note := call.caption(full)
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
		if heard && !call.speechFailed {
			turn.Spoken = len(turn.Text)
		}
		e.addTurn(turn)
		e.saveTurn(turn)
		if e.plugins != nil && !call.announcement {
			e.plugins.Dispatch(call.ctx, "turn.done", map[string]any{"interrupted": interrupted})
			e.plugins.NoteVoice(plugins.VoiceSample{
				Correction: call.correction, Barge: interrupted, ReplyChars: len(turn.Text), FirstAudio: call.firstAudio,
			})
		}
		// A background announcement is not an answer to the last user turn.
		if !interrupted && !call.announcement {
			call.addDialogue(llm.Message{Role: "assistant", Content: full})
		}
	}
	call.reply, call.response, call.playing, call.progress = domain.Turn{}, "", false, false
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
	if e.store == nil {
		return errors.New("conversation history unavailable")
	}
	sum := sha256.Sum256([]byte(body))
	id := "note-" + hex.EncodeToString(sum[:16])
	if err := e.store.SaveNote(ctx, owner, id, say, body); err != nil {
		return err
	}
	if e.surfaces != nil {
		e.surfaces.ActionsChanged()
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
	if e.ctx.Err() != nil || len(call.dialogue) == 0 || e.memory == nil {
		return
	}
	extractor := memory.Extractor{Memory: memory.Service{Store: e.memory}, Model: model, Audit: e.memory.Audit}
	ctx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	defer cancel()
	if err := extractor.Consolidate(ctx, call.library, call.dialogue); err != nil && e.ctx.Err() == nil {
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
			p.Unavailable = append(p.Unavailable, a.Name)
			continue
		}
		switch a.Availability {
		// Agents still being probed count as hands: work handed off waits for
		// one, and the prompt is fixed for the conversation.
		case domain.AgentReady, domain.AgentProbing, domain.AgentUnknown, "":
			p.Hands = append(p.Hands, a.Name)
		case domain.AgentNeedsAuth:
			p.SigningIn = append(p.SigningIn, a.Name)
		default:
			p.Unavailable = append(p.Unavailable, a.Name)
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

// Preparation uses no words, cannot issue an input token and cannot
// send an image to a model before a matching observation.
func warmWindow(ctx context.Context, host computerHost, wake <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			request, cancel := context.WithTimeout(ctx, protocol.HostActionTimeout(protocol.ActionWarmWindow))
			_, _ = host.Action(request, protocol.ActionWarmWindow, nil)
			cancel()
		}
	}
}

// One read in flight. A slow provider skips older samples. Keep the
// provider rate budget even when several host samples arrive in a burst.
func streamDesktop(ctx context.Context, host computerHost, r interface {
	SendLiveImage(context.Context, []byte) error
}) {
	var previous [32]byte
	var cursor protocol.FrameCursor
	for ctx.Err() == nil {
		start := time.Now()
		frameCtx, cancel := context.WithTimeout(ctx, protocol.HostActionTimeout(protocol.ActionComputerFrame))
		raw, err := host.Action(frameCtx, protocol.ActionComputerFrame, cursor)
		timely := frameCtx.Err() == nil
		cancel()
		var frame protocol.ScreenSnapshot
		if err != nil || !timely || json.Unmarshal(raw, &frame) != nil || len(frame.Image) == 0 || len(frame.Image) > 2<<20 {
			cursor = protocol.FrameCursor{}
			previous = [32]byte{}
		} else if frame.Lease%2 == 1 && frame.Sequence > 0 && (cursor.Lease != frame.Lease || frame.Sequence > cursor.Sequence) {
			if cursor.Lease != frame.Lease {
				previous = [32]byte{}
			}
			cursor = frame.FrameCursor
			age := time.Since(time.UnixMilli(frame.CapturedMS))
			digest := sha256.Sum256(frame.Image)
			if age >= 0 && age < protocol.WindowPictureAge && digest != previous && ctx.Err() == nil {
				start = time.Now()
				sendCtx, expire := context.WithTimeout(ctx, protocol.WindowPictureAge-age)
				if r.SendLiveImage(sendCtx, frame.Image) == nil {
					previous = digest
				}
				expire()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second - time.Since(start)):
		}
	}
}

// Project only known operation and receipt codes. Both inputs can contain
// private data. A truncated or unexpected result cannot confirm an action.
func annotationOutcome(args, summary string, ok bool) (string, string) {
	var call struct{ Op string }
	if json.Unmarshal([]byte(args), &call) != nil {
		return "unknown", "unconfirmed"
	}
	var receipt struct{ Status string }
	confirmed := ok && json.Unmarshal([]byte(summary), &receipt) == nil
	switch call.Op {
	case "ink":
		if confirmed {
			switch receipt.Status {
			case "ink_begin", "ink_delta", "ink_pause", "ink_resume":
				return "", ""
			case "ink_ready", "ink_cancel", "ink_erase":
				return call.Op, receipt.Status
			}
		}
	case "clear":
		if confirmed && receipt.Status == "cleared" {
			return call.Op, receipt.Status
		}
	case "object", "window", "text":
		if confirmed && receipt.Status == "highlighted" {
			return call.Op, receipt.Status
		}
	default:
		return "unknown", "unconfirmed"
	}
	return call.Op, "unconfirmed"
}
