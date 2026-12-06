package application

import (
	"context"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
)

type vMode int

const (
	vIdle vMode = iota
	vHearing
	vSpeculative
	vTurn
)

type armedTimer struct {
	id int
	ch <-chan time.Time
}

type voiceLoop struct {
	a          *App
	ctx        context.Context
	gen        int64
	mode       vMode
	partial    string
	userText   string
	userTurn   domain.TurnID
	contUser   bool
	orbTurn    domain.TurnID
	turnCancel context.CancelFunc
	barge      *armedTimer
	preempt    *armedTimer
	armSeq     int
}

func (a *App) Listen(on bool) {
	if on {
		a.startListen()
		return
	}
	a.stopListen()
}

func (a *App) startListen() {
	a.voiceMu.Lock()
	if a.listening {
		a.voiceMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(a.ctx())
	a.listenCancel = cancel
	a.listening = true
	a.voiceMu.Unlock()
	go a.runVoice(ctx)
}

func (a *App) stopListen() {
	a.voiceMu.Lock()
	cancel := a.listenCancel
	a.voiceMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) Interrupt() {
	if a.deps.Audio != nil {
		a.deps.Audio.Flush()
	}
	a.dropUnspoken.Store(false)
	a.cancels.Fire()
	if !a.isListening() {
		a.markInFlightInterrupted()
		return
	}
	gen := a.voiceGen.Add(1)
	a.sendVoice(voiceCmd{op: opInterrupt, gen: gen})
}

func (a *App) Say(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if a.isListening() {
		a.sendVoice(voiceCmd{op: opSay, text: text})
		return
	}
	ctx, cancel := context.WithCancel(a.ctx())
	a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobUser,
		text: text, typed: true, speak: false,
		userTurn: domain.TurnID(a.mint("turn")),
		orbTurn:  domain.TurnID(a.mint("turn")),
	})
}

func (a *App) runVoice(ctx context.Context) {
	gen := a.voiceGen.Add(1)
	defer func() {
		a.voiceMu.Lock()
		a.listening = false
		a.listenCancel = nil
		a.voiceMu.Unlock()
	}()
	a.setPhase(gen, domain.VoiceStarting, "")
	if a.deps.Audio == nil || a.deps.Hearing == nil {
		a.setVoiceProblem(gen, "Microphone is not available.")
		return
	}
	var (
		streamMu sync.Mutex
		stream   HearingStream
	)
	err := a.deps.Audio.Start(ctx, func(pcm []float32) {
		streamMu.Lock()
		s := stream
		streamMu.Unlock()
		if s != nil {
			s.Feed(pcm)
		}
	})
	if err != nil {
		a.setVoiceProblem(gen, oneLine(err))
		return
	}
	lang := a.Snapshot().Settings.Language
	hs, err := a.deps.Hearing.Open(ctx, lang)
	if err != nil {
		_ = a.deps.Audio.Stop()
		a.setVoiceProblem(gen, oneLine(err))
		return
	}
	streamMu.Lock()
	stream = hs
	streamMu.Unlock()
	checked := a.now()
	a.hub.update(func(st *State) {
		if st.Health.Microphone.State != Ready {
			st.Health.Microphone = Dependency{State: Ready, Detail: "Microphone", Progress: -1}
			st.Health.CheckedAt = checked
		}
	})
	a.setPhase(gen, domain.VoiceListening, "")
	vl := &voiceLoop{a: a, ctx: ctx, gen: gen, mode: vIdle}
	vl.loop(hs)
}

func (vl *voiceLoop) loop(hs HearingStream) {
	defer func() { _ = hs.Close() }()
	defer func() {
		if vl.a.deps.Audio != nil {
			_ = vl.a.deps.Audio.Stop()
		}
	}()
	events := hs.Events()
	for {
		var bargeC, preC <-chan time.Time
		var bargeID, preID int
		if vl.barge != nil {
			bargeC = vl.barge.ch
			bargeID = vl.barge.id
		}
		if vl.preempt != nil {
			preC = vl.preempt.ch
			preID = vl.preempt.id
		}
		select {
		case <-vl.ctx.Done():
			vl.shutdown()
			return
		case cmd := <-vl.a.voiceCmds:
			vl.onCmd(cmd)
		case ev, ok := <-events:
			if !ok {
				vl.a.setVoiceProblem(vl.gen, "Hearing stopped.")
				return
			}
			vl.onEvent(ev)
		case <-bargeC:
			vl.onBargeTimer(bargeID)
		case <-preC:
			vl.onPreemptTimer(preID)
		}
	}
}

func (vl *voiceLoop) shutdown() {
	vl.disarmBarge()
	vl.disarmPreempt()
	vl.a.dropUnspoken.Store(false)
	if vl.turnCancel != nil {
		vl.turnCancel()
		vl.turnCancel = nil
	}
	vl.a.cancels.Fire()
	vl.a.markInFlightInterrupted()
	gen := vl.a.voiceGen.Add(1)
	vl.a.setPhase(gen, domain.VoiceOff, "")
}

func (vl *voiceLoop) onCmd(cmd voiceCmd) {
	switch cmd.op {
	case opInterrupt:
		if cmd.gen != vl.a.voiceGen.Load() {
			return
		}
		vl.mode = vIdle
		vl.partial = ""
		vl.userText = ""
		vl.userTurn = ""
		vl.orbTurn = ""
		vl.turnCancel = nil
		vl.disarmBarge()
		vl.disarmPreempt()
		vl.gen = cmd.gen
		vl.a.markInFlightInterrupted()
		vl.a.setPhase(cmd.gen, domain.VoiceListening, "")
	case opSay:
		if vl.mode == vTurn || vl.mode == vSpeculative || vl.mode == vHearing {
			vl.stopTurn(false)
		}
		vl.beginTurn(cmd.text, false, true, false)
	case opGreet:
		const greet = "Greet the user briefly in their language. One short sentence. Welcome them to Orb."
		if vl.mode == vTurn || vl.mode == vSpeculative {
			ctx, cancel := context.WithCancel(vl.ctx)
			vl.a.enqueue(job{
				ctx: ctx, cancel: cancel, kind: jobHidden,
				text: greet, speak: true, gen: vl.gen,
				orbTurn: domain.TurnID(vl.a.mint("turn")),
			})
			return
		}
		vl.beginHidden(greet)
	}
}

func (vl *voiceLoop) onEvent(ev HearingEvent) {
	switch ev.Kind {
	case SpeechStarted:
		vl.onStarted()
	case SpeechPartial:
		vl.partial = ev.Text
		vl.onPartial()
	case SpeechFinal:
		vl.onFinal(ev.Text)
	case SpeechAbandoned:
		vl.onAbandoned()
	}
}

func (vl *voiceLoop) onStarted() {
	if vl.mode == vTurn || vl.mode == vSpeculative || vl.phaseBusy() {
		if vl.mode == vIdle {
			vl.mode = vTurn
		}
		vl.armBarge()
		return
	}
	vl.mode = vHearing
	vl.partial = ""
	vl.a.setPhase(vl.gen, domain.VoiceHearing, "")
}

func (vl *voiceLoop) phaseBusy() bool {
	switch vl.a.Snapshot().Voice.Phase {
	case domain.VoiceSpeaking, domain.VoiceThinking:
		return true
	default:
		return false
	}
}

func (vl *voiceLoop) onPartial() {
	if vl.mode == vHearing && vl.barge == nil {
		vl.a.setPhase(vl.gen, domain.VoiceHearing, vl.partial)
		return
	}
	if vl.barge != nil && vl.bargeHeld() && strings.TrimSpace(vl.partial) != "" && !backchannel(vl.partial) {
		vl.commitBarge()
	}
}

func (vl *voiceLoop) onFinal(text string) {
	text = strings.TrimSpace(text)
	overTalk := vl.mode == vTurn || vl.mode == vSpeculative || vl.barge != nil
	if overTalk {
		if text == "" || backchannel(text) {
			vl.disarmBarge()
			return
		}
		keep := vl.mode == vSpeculative && !vl.a.wasHeard(vl.orbTurn)
		prev := vl.userText
		vl.stopTurn(keep)
		if keep {
			vl.beginTurn(mergeTranscript(prev, text), true, false, true)
		} else {
			vl.beginTurn(text, false, false, true)
		}
		return
	}
	if text == "" {
		vl.mode = vIdle
		vl.partial = ""
		vl.a.setPhase(vl.gen, domain.VoiceListening, "")
		return
	}
	if vl.contUser && vl.userTurn != "" {
		prev := vl.userText
		vl.contUser = false
		vl.beginTurn(mergeTranscript(prev, text), true, false, true)
		return
	}
	vl.beginTurn(text, false, false, true)
}

func (vl *voiceLoop) onAbandoned() {
	if vl.barge != nil {
		vl.disarmBarge()
		return
	}
	if vl.mode == vHearing {
		vl.mode = vIdle
		vl.partial = ""
		vl.a.setPhase(vl.gen, domain.VoiceListening, "")
	}
}

func (vl *voiceLoop) onBargeTimer(id int) {
	if vl.barge == nil || vl.barge.id != id {
		return
	}
	if backchannel(vl.partial) {
		vl.holdBarge()
		return
	}
	vl.commitBarge()
}

func (vl *voiceLoop) onPreemptTimer(id int) {
	if vl.preempt == nil || vl.preempt.id != id {
		return
	}
	vl.preempt = nil
	if vl.mode != vSpeculative {
		return
	}
	vl.mode = vTurn
	vl.a.dropUnspoken.Store(false)
}

func (vl *voiceLoop) commitBarge() {
	keep := vl.mode == vSpeculative && !vl.a.wasHeard(vl.orbTurn)
	vl.stopTurn(keep)
	vl.contUser = keep
	vl.mode = vHearing
	vl.a.setPhase(vl.gen, domain.VoiceHearing, vl.partial)
}

// stopTurn cancels the in-flight reply. keepUser is set for a speculative
// reply that has not been spoken, so the transcript can still grow.
func (vl *voiceLoop) stopTurn(keepUser bool) {
	if vl.a.deps.Audio != nil {
		vl.a.deps.Audio.Flush()
	}
	vl.a.dropUnspoken.Store(keepUser)
	if vl.turnCancel != nil {
		vl.turnCancel()
		vl.turnCancel = nil
	}
	vl.a.cancels.Fire()
	if keepUser {
		vl.a.removeTurn(vl.orbTurn)
	} else {
		vl.a.markInFlightInterrupted()
		vl.userTurn = ""
		vl.userText = ""
	}
	vl.orbTurn = ""
	vl.disarmBarge()
	vl.disarmPreempt()
	vl.gen = vl.a.voiceGen.Add(1)
	vl.mode = vIdle
}

func (vl *voiceLoop) beginTurn(text string, cont, typed, speculative bool) {
	vl.disarmBarge()
	vl.contUser = false
	vl.userText = text
	if !cont || vl.userTurn == "" {
		vl.userTurn = domain.TurnID(vl.a.mint("turn"))
	}
	vl.a.upsertUser(vl.userTurn, text, typed)
	vl.orbTurn = domain.TurnID(vl.a.mint("turn"))
	ctx, cancel := context.WithCancel(vl.ctx)
	vl.turnCancel = cancel
	vl.a.cancels.Set(cancel)
	if speculative {
		vl.mode = vSpeculative
		vl.a.dropUnspoken.Store(true)
		vl.armPreempt()
	} else {
		vl.mode = vTurn
		vl.a.dropUnspoken.Store(false)
		vl.disarmPreempt()
	}
	vl.a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobUser,
		text: text, typed: typed, speak: true, spec: speculative,
		gen: vl.gen, userTurn: vl.userTurn, orbTurn: vl.orbTurn,
	})
	vl.partial = ""
	vl.a.setPhase(vl.gen, domain.VoiceThinking, "")
}

func (vl *voiceLoop) beginHidden(instruction string) {
	if vl.mode == vTurn || vl.mode == vSpeculative {
		return
	}
	vl.orbTurn = domain.TurnID(vl.a.mint("turn"))
	ctx, cancel := context.WithCancel(vl.ctx)
	vl.turnCancel = cancel
	vl.a.cancels.Set(cancel)
	vl.mode = vTurn
	vl.a.dropUnspoken.Store(false)
	vl.a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobHidden,
		text: instruction, speak: true, gen: vl.gen, orbTurn: vl.orbTurn,
	})
	vl.a.setPhase(vl.gen, domain.VoiceThinking, "")
}

func (vl *voiceLoop) armBarge() {
	vl.armSeq++
	vl.barge = &armedTimer{id: vl.armSeq, ch: vl.a.clock.After(bargeWindow)}
}

func (vl *voiceLoop) holdBarge() {
	if vl.barge == nil {
		vl.barge = &armedTimer{id: vl.armSeq}
	}
	vl.barge.ch = nil
}

func (vl *voiceLoop) bargeHeld() bool {
	return vl.barge != nil && vl.barge.ch == nil
}

func (vl *voiceLoop) disarmBarge() { vl.barge = nil }

func (vl *voiceLoop) armPreempt() {
	vl.armSeq++
	vl.preempt = &armedTimer{id: vl.armSeq, ch: vl.a.clock.After(preemptWindow)}
}

func (vl *voiceLoop) disarmPreempt() { vl.preempt = nil }

func (a *App) speakAll(ctx context.Context, gen int64, turn domain.TurnID, text string) error {
	split := clauseSplitter{}
	for _, clause := range split.Push(text) {
		if err := a.speakClause(ctx, gen, turn, clause); err != nil {
			return err
		}
	}
	if tail := split.Flush(); tail != "" {
		if err := a.speakClause(ctx, gen, turn, tail); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) speakClause(ctx context.Context, gen int64, turn domain.TurnID, clause string) error {
	if !speakable(clause) {
		a.addSpoken(turn, len(clause))
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.deps.Speech == nil {
		a.markHeard(turn)
		a.addSpoken(turn, len(clause))
		return nil
	}
	a.markHeard(turn)
	a.notePhase(gen, domain.VoiceSpeaking)
	st := a.Snapshot().Settings
	voice := st.Voice
	if voice == "" {
		voice = "af_sarah"
	}
	ch, err := a.deps.Speech.Speak(ctx, strings.TrimSpace(clause), st.Language, voice)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	var n int
	if ch != nil {
		for pcm := range ch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n += len(pcm)
			if a.deps.Audio != nil && len(pcm) > 0 {
				a.deps.Audio.Play(pcm)
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if n > 0 {
		dur := time.Duration(n) * time.Second / ttsRate
		timer := a.clock.After(dur)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer:
		}
	}
	a.addSpoken(turn, len(clause))
	return nil
}

func (a *App) markHeard(id domain.TurnID) {
	if id == "" {
		return
	}
	a.heardMu.Lock()
	a.heard[id] = true
	a.heardMu.Unlock()
}

func (a *App) wasHeard(id domain.TurnID) bool {
	a.heardMu.Lock()
	defer a.heardMu.Unlock()
	return a.heard[id]
}

func (a *App) addSpoken(id domain.TurnID, n int) {
	if id == "" || n == 0 {
		return
	}
	a.mutateTurn(id, func(t *domain.Turn) {
		t.Spoken += n
		if t.Spoken > len(t.Text) {
			t.Spoken = len(t.Text)
		}
		if t.Spoken < 0 {
			t.Spoken = 0
		}
	})
}
