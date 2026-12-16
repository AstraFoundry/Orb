package application

import (
	"context"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
)

// captureRate is the microphone rate AudioDuplex promises.
const captureRate = 16000

// captureBacklog is how much PCM we keep while Hearing.Open is still loading.
const captureBacklog = captureRate * 10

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
	a.rejectBargePermission()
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
	buf := &captureBuf{}
	err := a.deps.Audio.Start(ctx, buf.write)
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
	buf.attach(hs)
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
		vl.beginTurn(cmd.text, false, true, false, time.Time{})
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
		vl.onFinal(ev)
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

func (vl *voiceLoop) onFinal(ev HearingEvent) {
	text := strings.TrimSpace(ev.Text)
	ended := ev.At
	if ended.IsZero() {
		ended = time.Now()
	}
	overTalk := vl.mode == vTurn || vl.mode == vSpeculative || vl.barge != nil
	if overTalk {
		if text == "" || backchannel(text) {
			vl.disarmBarge()
			return
		}
		vl.a.rejectBargePermission()
		keep := vl.mode == vSpeculative && !vl.a.wasHeard(vl.orbTurn)
		prev := vl.userText
		vl.stopTurn(keep)
		if keep {
			vl.beginTurn(mergeTranscript(prev, text), true, false, true, ended)
		} else {
			vl.beginTurn(text, false, false, true, ended)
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
		vl.beginTurn(mergeTranscript(prev, text), true, false, true, ended)
		return
	}
	vl.beginTurn(text, false, false, true, ended)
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
	vl.a.rejectBargePermission()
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

func (vl *voiceLoop) beginTurn(text string, cont, typed, speculative bool, spokeAt time.Time) {
	if !typed && !spokeAt.IsZero() {
		vl.a.armFirstAudio(spokeAt)
	}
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
	// Publish before handing off. A fast worker can already be speaking
	// (or finished) by the time enqueue returns.
	vl.partial = ""
	vl.a.setPhase(vl.gen, domain.VoiceThinking, "")
	vl.a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobUser,
		text: text, typed: typed, speak: true, spec: speculative,
		gen: vl.gen, userTurn: vl.userTurn, orbTurn: vl.orbTurn,
	})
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
	vl.a.setPhase(vl.gen, domain.VoiceThinking, "")
	vl.a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobHidden,
		text: instruction, speak: true, gen: vl.gen, orbTurn: vl.orbTurn,
	})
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
	pipe := a.openSpeak(ctx, gen, turn)
	split := clauseSplitter{}
	var err error
	for _, clause := range split.Push(text) {
		if err = pipe.push(clause); err != nil {
			break
		}
	}
	if err == nil {
		if tail := split.Flush(); tail != "" {
			err = pipe.push(tail)
		}
	}
	if fin := pipe.finish(); err == nil {
		err = fin
	}
	return err
}

// spokenJob is one clause. clause is the original slice of Turn.Text.
// Synthesis uses the normalized form; Spoken advances by len(clause).
type spokenJob struct {
	stream context.Context
	clause string
	ch     <-chan []float32
	err    error
	skip   bool
	mute   bool
}

// speakPipe plays clauses in order and synthesizes at most one clause ahead.
type speakPipe struct {
	a      *App
	ctx    context.Context
	gen    int64
	turn   domain.TurnID
	jobs   chan spokenJob
	done   chan error
	once   sync.Once
	err    error
	mu     sync.Mutex
	failed error
}

func (a *App) openSpeak(ctx context.Context, gen int64, turn domain.TurnID) *speakPipe {
	p := &speakPipe{
		a:    a,
		ctx:  ctx,
		gen:  gen,
		turn: turn,
		jobs: make(chan spokenJob),
		done: make(chan error, 1),
	}
	go func() { p.done <- p.play() }()
	return p
}

func (p *speakPipe) push(clause string) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	failed := p.failed
	p.mu.Unlock()
	if failed != nil {
		return failed
	}
	job := p.prepare(clause)
	select {
	case <-p.ctx.Done():
		return p.ctx.Err()
	case p.jobs <- job:
	}
	p.mu.Lock()
	failed = p.failed
	p.mu.Unlock()
	return failed
}

func (p *speakPipe) finish() error {
	p.once.Do(func() {
		close(p.jobs)
		p.err = <-p.done
	})
	return p.err
}

func (p *speakPipe) prepare(clause string) spokenJob {
	lang := p.a.Snapshot().Settings.Language
	norm := strings.TrimSpace(normalizeSpoken(clause, lang))
	if !speakable(norm) {
		return spokenJob{clause: clause, skip: true}
	}
	if p.a.deps.Speech == nil {
		return spokenJob{clause: clause, skip: true, mute: true}
	}
	voice := p.a.Snapshot().Settings.Voice
	if voice == "" {
		voice = "af_sarah"
	}
	stream := WithSpeechStatus(p.ctx)
	ch, err := p.a.deps.Speech.Speak(stream, norm, lang, voice)
	return spokenJob{clause: clause, stream: stream, ch: ch, err: err}
}

func (p *speakPipe) play() error {
	for job := range p.jobs {
		if err := p.a.playClause(p.ctx, p.gen, p.turn, job); err != nil {
			p.mu.Lock()
			p.failed = err
			p.mu.Unlock()
			go func() {
				for range p.jobs {
				}
			}()
			return err
		}
	}
	return nil
}

func (a *App) playClause(ctx context.Context, gen int64, turn domain.TurnID, job spokenJob) error {
	if job.err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return job.err
	}
	if job.skip {
		if job.mute {
			a.markHeard(turn)
		}
		a.addSpoken(turn, len(job.clause))
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Heard means playback started. Spoken waits until the speaker drains,
	// so a barge-in during the clause does not advance the transcript.
	a.markHeard(turn)
	a.notePhase(gen, domain.VoiceSpeaking)
	var n int
	if job.ch != nil {
		for pcm := range job.ch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n += len(pcm)
			if a.deps.Audio != nil && len(pcm) > 0 {
				a.logFirstAudio()
				a.deps.Audio.Play(pcm)
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if n > 0 {
		if playback, ok := a.deps.Audio.(interface{ WaitPlayback(context.Context) error }); ok {
			if err := playback.WaitPlayback(ctx); err != nil {
				return err
			}
		} else {
			dur := time.Duration(n) * time.Second / ttsRate
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-a.clock.After(dur):
			}
		}
	}
	if job.stream != nil {
		if err := SpeechError(job.stream); err != nil {
			return err
		}
	}
	a.addSpoken(turn, len(job.clause))
	return nil
}

func feedClauses(p *speakPipe, split *clauseSplitter, delta string) error {
	if p == nil || delta == "" {
		return nil
	}
	for _, clause := range split.Push(delta) {
		if err := p.push(clause); err != nil {
			return err
		}
	}
	return nil
}

func flushSpeak(p *speakPipe, split *clauseSplitter) error {
	if p == nil {
		return nil
	}
	if tail := split.Flush(); tail != "" {
		return p.push(tail)
	}
	return nil
}

// captureBuf holds microphone PCM until a hearing stream exists, then feeds
// the backlog before any newer audio.
type captureBuf struct {
	mu      sync.Mutex
	stream  HearingStream
	backlog []float32
	limit   int
	priming bool
}

func (b *captureBuf) write(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	b.mu.Lock()
	if b.stream != nil && !b.priming {
		s := b.stream
		b.mu.Unlock()
		s.Feed(pcm)
		return
	}
	b.backlog = append(b.backlog, pcm...)
	limit := b.limit
	if limit <= 0 {
		limit = captureBacklog
	}
	if extra := len(b.backlog) - limit; extra > 0 {
		b.backlog = append([]float32(nil), b.backlog[extra:]...)
	}
	b.mu.Unlock()
}

func (b *captureBuf) attach(s HearingStream) {
	b.mu.Lock()
	b.priming = true
	b.stream = s
	pending := b.backlog
	b.backlog = nil
	b.mu.Unlock()
	for {
		if len(pending) > 0 {
			s.Feed(pending)
		}
		b.mu.Lock()
		pending = b.backlog
		b.backlog = nil
		if len(pending) == 0 {
			b.priming = false
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
	}
}

func (a *App) armFirstAudio(at time.Time) {
	if at.IsZero() {
		return
	}
	a.audioMu.Lock()
	a.speechEnded = at
	a.audioLogged = false
	a.audioMu.Unlock()
}

func (a *App) logFirstAudio() {
	a.audioMu.Lock()
	if a.speechEnded.IsZero() || a.audioLogged {
		a.audioMu.Unlock()
		return
	}
	ms := time.Since(a.speechEnded).Milliseconds()
	a.audioLogged = true
	a.audioMu.Unlock()
	a.info("voice first audio", "ms", ms)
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
