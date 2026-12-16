package hearing

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/infrastructure/datapath"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/models"
	"orb.local/orbd/infrastructure/speechmodel"
)

const (
	sampleRate     = 16000
	segmentSeconds = 20
	preRoll        = sampleRate * 320 / 1000
)

// Ear detects speech locally with Silero and routes transcription to the
// selected cloud or on-device recognizer.
type Ear struct {
	// Models is the installer state. Nil detects from Orb's data directory.
	Models *speechmodel.Store
	// ResolveLocalStore returns the active local ASR model store when switched
	// between Qwen3-ASR 1.7B and 0.6B. Nil falls back to Models.
	ResolveLocalStore func() *speechmodel.Store
	// ResolveCloud returns the active cloud ASR target when a cloud ASR source
	// is selected. Returning ok=false uses the on-device speech.cpp worker.
	ResolveCloud func(ctx context.Context) (CloudTarget, bool)
	// Terms supplies the recognition prompt for one stream. Nil uses the
	// fixed terms (Orb, agent, Feed).
	Terms func() []string
	// Locate overrides worker discovery. Nil uses asr.Find.
	Locate func() string
	// Log receives decode latency in milliseconds. It never receives text.
	Log *slog.Logger

	// ModelState, when set, is Check's model snapshot. Tests use it.
	ModelState func() domain.SpeechModel
	// CheckVAD overrides Silero VAD discovery in Check. Nil checks models.Hearing.
	CheckVAD func() error
	// decoder, when set, skips the speech.cpp process. Tests use it.
	decoder decoder
	// newActivity, when set, skips Silero. Tests use it.
	newActivity func() activity

	mu         sync.Mutex
	engine     *asr.Engine
	engineFile string
	fallback   *speechmodel.Store
	silero     string
	closed     bool
}

// New returns an ear that loads models on the first Open.
func New() *Ear { return &Ear{} }

type decoder interface {
	Decode(ctx context.Context, samples []float32, draft string, hotwords []string) (string, error)
}

type activity interface {
	Accept(pcm []float32)
	Speech() bool
	Reset()
	Close()
}

// Check implements application.Checker.
func (e *Ear) Check(ctx context.Context) application.Dependency {
	if ctx == nil {
		ctx = context.Background()
	}
	if e.ResolveCloud != nil {
		if target, ok := e.ResolveCloud(ctx); ok {
			if target.APIKey == "" {
				return application.Dependency{State: application.NotReady, Progress: -1}
			}
			if err := e.vadReady(); err != nil {
				return application.Dependency{State: application.NotReady, Detail: "Silero VAD missing", Progress: -1}
			}
			label := target.Provider
			if label == "deepseek" {
				label = "DeepSeek"
			} else if label == "dashscope" {
				label = "DashScope"
			} else if label == "openai" {
				label = "OpenAI"
			}
			if target.Model != "" {
				label += " · " + target.Model
			}
			return application.Dependency{State: application.Ready, Detail: label, Progress: -1}
		}
	}
	m := e.snapshot(ctx)
	switch m.State {
	case domain.SpeechModelDownloading:
		progress := -1.0
		if m.Total > 0 {
			progress = float64(m.Done) / float64(m.Total)
		}
		return application.Dependency{State: application.Preparing, Progress: progress}
	case domain.SpeechModelVerifying:
		return application.Dependency{State: application.Preparing, Progress: -1}
	case domain.SpeechModelFailed:
		return application.Dependency{State: application.Unavailable, Progress: -1}
	case domain.SpeechModelReady:
		if e.workerPath() == "" {
			return application.Dependency{State: application.NotReady, Progress: -1}
		}
		if err := e.vadReady(); err != nil {
			return application.Dependency{State: application.NotReady, Detail: "Silero VAD missing", Progress: -1}
		}
		name := m.Name
		if name == "" {
			name = "Qwen3-ASR 1.7B"
		}
		return application.Dependency{State: application.Ready, Detail: name + " · on device", Progress: -1}
	default:
		return application.Dependency{State: application.NotReady, Progress: -1}
	}
}

// Resolve the active source before considering a resident local worker.
// Reopening the mic after changing source must not reuse the old decoder.
func (e *Ear) resolve(ctx context.Context) (decoder, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e.mu.Lock()
	cached, closed := e.decoder, e.closed
	e.mu.Unlock()
	if closed {
		return nil, errors.New("The speech recognizer is not available.")
	}
	if e.ResolveCloud != nil {
		if target, selected := e.ResolveCloud(ctx); selected {
			if target.APIKey == "" {
				return nil, errors.New("The speech recognition key is not configured.")
			}
			if e.newActivity == nil {
				if err := e.ensureVADOnly(); err != nil {
					return nil, err
				}
			}
			return &cloudDecoder{target: target}, nil
		}
	}
	if cached != nil {
		return cached, nil
	}
	if err := e.ensure(ctx); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.decoder, nil
}

// Warm prepares only the selected route. Cloud ASR needs local VAD only.
func (e *Ear) Warm(ctx context.Context) error {
	_, err := e.resolve(ctx)
	return err
}

// Open starts one recognition stream.
func (e *Ear) Open(ctx context.Context, lang application.Language) (application.HearingStream, error) {
	_ = lang
	dec, err := e.resolve(ctx)
	if err != nil {
		return nil, err
	}
	var vad activity
	if e.newActivity != nil {
		vad = e.newActivity()
	} else {
		var err error
		vad, err = e.platformVAD()
		if err != nil {
			return nil, err
		}
	}
	if dec == nil || vad == nil {
		if vad != nil {
			vad.Close()
		}
		return nil, errors.New("The speech recognizer could not be loaded.")
	}
	s := newStream(e, dec, vad, e.terms())
	go s.run()
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-s.done:
		}
	}()
	return s, nil
}

// Close releases the worker. Streams should be closed first.
func (e *Ear) Close() {
	e.mu.Lock()
	e.closed = true
	eng := e.engine
	e.engine = nil
	if eng != nil && e.decoder == eng {
		e.decoder = nil
	}
	e.mu.Unlock()
	if eng != nil {
		eng.Close()
	}
}

func (e *Ear) terms() []string {
	if e.Terms == nil {
		return asr.Hotwords(nil, "")
	}
	return append([]string(nil), e.Terms()...)
}

func (e *Ear) workerPath() string {
	if e.Locate != nil {
		return e.Locate()
	}
	return asr.Find()
}

func (e *Ear) vadReady() error {
	if e.CheckVAD != nil {
		return e.CheckVAD()
	}
	if e.newActivity != nil {
		return nil
	}
	_, err := models.Hearing()
	return err
}

func (e *Ear) snapshot(ctx context.Context) domain.SpeechModel {
	if e.ModelState != nil {
		return e.ModelState()
	}
	return e.store().Detect(ctx)
}

func (e *Ear) store() *speechmodel.Store {
	if e.ResolveLocalStore != nil {
		if st := e.ResolveLocalStore(); st != nil {
			return st
		}
	}
	if e.Models != nil {
		return e.Models
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fallback != nil {
		return e.fallback
	}
	dir, err := datapath.Dir()
	if err != nil {
		dir = ""
	}
	e.fallback = speechmodel.Open(dir)
	return e.fallback
}

type previewJob struct {
	samples []float32
	draft   string
	commit  bool
	n       int
	gen     int
}

type previewResult struct {
	job  previewJob
	text string
	err  error
	ms   int64
}

type stream struct {
	ear      *Ear
	dec      decoder
	vad      activity
	hotwords []string

	levels     foreground
	turn       turnState
	tail       []float32
	committed  []string
	scheduled  int
	draft      string
	previewing bool
	gen        int
	local      bool
	deepseek   bool
	endpoint   *endpointDecode

	streamCtx     context.Context
	streamCancel  context.CancelFunc
	previewCtx    context.Context
	previewCancel context.CancelFunc

	once    sync.Once
	in      chan []float32
	events  chan application.HearingEvent
	results chan previewResult
	done    chan struct{}
}

func newStream(ear *Ear, dec decoder, vad activity, hotwords []string) *stream {
	ctx, cancel := context.WithCancel(context.Background())
	_, local := dec.(*asr.Engine)
	cloud, _ := dec.(*cloudDecoder)
	s := &stream{
		local: local, deepseek: cloud != nil && cloud.target.Provider == "deepseek", ear: ear, dec: dec, vad: vad, hotwords: hotwords,
		streamCtx: ctx, streamCancel: cancel,
		in: make(chan []float32, 512), events: make(chan application.HearingEvent, 32),
		results: make(chan previewResult, 1), done: make(chan struct{}),
	}
	s.armPreview()
	return s
}

func (s *stream) armPreview() {
	if s.previewCancel != nil {
		s.previewCancel()
	}
	s.previewCtx, s.previewCancel = context.WithCancel(s.streamCtx)
}

func (s *stream) Feed(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	buf := make([]float32, len(pcm))
	copy(buf, pcm)
	select {
	case <-s.done:
	case s.in <- buf:
	}
}

func (s *stream) Events() <-chan application.HearingEvent { return s.events }

func (s *stream) Close() error {
	s.once.Do(func() {
		s.streamCancel()
		close(s.done)
	})
	return nil
}

func (s *stream) run() {
	defer close(s.events)
	defer s.vad.Close()
	defer s.streamCancel()
	for {
		select {
		case <-s.done:
			return
		case pcm := <-s.in:
			if !s.processPCM(pcm) {
				return
			}
		case result := <-s.endpointResult():
			if !s.submitEndpoint(result) {
				return
			}
		case res := <-s.results:
			ev := s.onPreview(res)
			if !s.emit(ev) {
				return
			}
			if job := s.maybePreview(); job != nil {
				s.launch(job)
			}
		}
	}
}

func (s *stream) processPCM(pcm []float32) bool {
	ev, job, finished := s.consume(pcm)
	if finished {
		ev = s.finish(ev)
	}
	if !s.emit(ev) {
		return false
	}
	if job != nil {
		s.launch(job)
	}
	return true
}

func (s *stream) emit(ev []application.HearingEvent) bool {
	for _, e := range ev {
		select {
		case <-s.done:
			return false
		case s.events <- e:
		}
	}
	return true
}

func (s *stream) consume(pcm []float32) ([]application.HearingEvent, *previewJob, bool) {
	s.vad.Accept(pcm)
	speech := s.levels.accept(pcm, s.vad.Speech(), s.turn.started)
	if s.continueEndpoint(pcm, speech) {
		return nil, nil, false
	}
	s.tail = append(s.tail, pcm...)
	if !s.turn.started {
		// Keep consonants preceding Silero onset without decoding idle
		// audio or carrying an entire earlier conversation into ASR.
		if len(s.tail) > preRoll+len(pcm) {
			s.tail = s.tail[len(s.tail)-preRoll-len(pcm):]
		}
	}
	sustained := s.turn.sustained()
	now := time.Now()
	ev, finished := s.turn.advance(speech, len(pcm), s.turn.hypothesis, now)
	if s.deepseek && s.turn.started {
		for i := range ev {
			if ev[i].Kind == application.SpeechStarted {
				ev[i].TracksSustain = true
			}
		}
		if !sustained && s.turn.sustained() {
			ev = append(ev, application.HearingEvent{Kind: application.SpeechSustained, At: now})
		}
	}
	if finished {
		return ev, nil, true
	}
	return ev, s.maybePreview(), false
}

func (s *stream) maybePreview() *previewJob {
	if !s.turn.started || s.turn.ended || s.previewing {
		return nil
	}
	// Avoid refreshing a draft using silence alone.
	if s.turn.silenceRun > 0 && (s.local || s.draft != "") {
		if s.local && s.endpoint == nil && s.turn.silenceRun >= sampleRate*128/1000 {
			s.beginEndpoint()
		}
		return nil
	}
	if len(s.tail)-s.scheduled < sampleRate {
		return nil
	}
	n := len(s.tail)
	commit := false
	if n > sampleRate*segmentSeconds {
		parts := asr.SplitAtQuiet(s.tail, sampleRate, segmentSeconds)
		if len(parts) > 0 {
			n = len(parts[0])
			commit = true
		}
	}
	if n <= 0 {
		return nil
	}
	job := &previewJob{
		samples: append([]float32(nil), s.tail[:n]...),
		draft:   s.draft, commit: commit, n: n, gen: s.gen,
	}
	s.previewing = true
	if !commit {
		s.scheduled = n
	}
	return job
}

func (s *stream) launch(job *previewJob) {
	ctx := s.previewCtx
	go func() {
		start := time.Now()
		text, err := s.dec.Decode(ctx, job.samples, job.draft, s.hotwords)
		res := previewResult{job: *job, text: text, err: err, ms: time.Since(start).Milliseconds()}
		select {
		case s.results <- res:
		case <-s.done:
		}
	}()
}

func (s *stream) onPreview(res previewResult) []application.HearingEvent {
	if res.job.gen != s.gen {
		return nil
	}
	s.previewing = false
	if res.err != nil {
		if s.ear != nil && s.ear.Log != nil && !errors.Is(res.err, context.Canceled) {
			s.ear.Log.Warn("hearing decode failed", "err", res.err)
		}
		return nil
	}
	s.logDecode(res.ms)
	if res.job.commit {
		if res.text != "" {
			s.committed = append(s.committed, res.text)
		}
		if res.job.n > 0 && res.job.n <= len(s.tail) {
			s.tail = append([]float32(nil), s.tail[res.job.n:]...)
		}
		s.draft = ""
		s.scheduled = 0
		s.turn.hypothesis = asr.JoinText(s.committed...)
		s.turn.partial = s.turn.hypothesis
		return nil
	}
	if res.text == "" {
		return nil
	}
	s.draft = res.text
	text := asr.JoinText(append(append([]string{}, s.committed...), res.text)...)
	s.turn.hypothesis = text
	if text == s.turn.partial {
		return nil
	}
	s.turn.partial = text
	return []application.HearingEvent{{Kind: application.SpeechPartial, Text: text, At: time.Now()}}
}

func (s *stream) finish(ev []application.HearingEvent) []application.HearingEvent {
	if !hasKind(ev, application.SpeechFinal) && !hasKind(ev, application.SpeechAbandoned) {
		s.reset()
		return ev
	}
	// A cloud request can outlast the pause by more than a second.
	// Keep accepting corrections without sending a speculative final
	// request before the normal endpoint. Discard a late reply on resume.
	if s.local || s.deepseek {
		if s.previewing {
			s.gen++
			s.armPreview()
			s.previewing = false
		}
		if s.endpoint == nil {
			s.beginEndpoint()
		}
		s.endpoint.terminal = ev
		return nil
	}
	s.drainPreview()
	text, err := s.decodeAll(s.streamCtx, s.tail, s.draft)
	return s.completeTurn(ev, text, err)
}

func (s *stream) completeTurn(ev []application.HearingEvent, text string, err error) []application.HearingEvent {
	if err != nil && s.ear != nil && s.ear.Log != nil && s.streamCtx.Err() == nil {
		s.ear.Log.Warn("hearing decode failed", "err", err)
	}
	// Never promote a superseded draft to an executable command.
	if err != nil || text == "" {
		text = ""
	} else {
		text = asr.JoinText(append(s.committed, text)...)
	}
	for i := range ev {
		if ev[i].Kind == application.SpeechAbandoned || ev[i].Kind == application.SpeechFinal {
			ev[i].Kind = application.SpeechAbandoned
			if text != "" {
				ev[i].Kind = application.SpeechFinal
			}
			ev[i].Text = text
		}
	}
	s.reset()
	return ev
}

func (s *stream) drainPreview() {
	if s.previewCancel != nil {
		s.previewCancel()
	}
	if !s.previewing {
		return
	}
	select {
	case <-s.results:
	case <-time.After(2 * time.Second):
	}
	s.previewing = false
}

func (s *stream) decodeAll(ctx context.Context, samples []float32, draft string) (string, error) {
	parts := asr.SplitAtQuiet(samples, sampleRate, segmentSeconds)
	var texts []string
	for i, part := range parts {
		d := ""
		if i == 0 {
			d = draft
		}
		start := time.Now()
		text, err := s.dec.Decode(ctx, part, d, s.hotwords)
		s.logDecode(time.Since(start).Milliseconds())
		if err != nil {
			return "", err
		}
		texts = append(texts, text)
	}
	return asr.JoinText(texts...), nil
}

func (s *stream) logDecode(ms int64) {
	if s.ear != nil && s.ear.Log != nil {
		s.ear.Log.Debug("hearing decode", "ms", ms)
	}
}

func (s *stream) reset() {
	s.dropEndpoint()
	s.gen++
	s.tail = nil
	s.committed = nil
	s.scheduled = 0
	s.draft = ""
	s.previewing = false
	s.turn = turnState{}
	s.vad.Reset()
	if s.streamCtx.Err() == nil {
		s.armPreview()
	}
}

func hasKind(ev []application.HearingEvent, k application.HearingEventKind) bool {
	for _, e := range ev {
		if e.Kind == k {
			return true
		}
	}
	return false
}

var (
	_ application.Hearing = (*Ear)(nil)
	_ application.Warmer  = (*Ear)(nil)
	_ application.Checker = (*Ear)(nil)
)
