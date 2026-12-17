package application

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"orb.local/core/domain"
)

// How many recent turns the brain sees, and how many the UI snapshot keeps.
const (
	contextTurnLimit = 16
	maxTurns         = 200
	maxToolRounds    = 6
	ttsRate          = 24000
	defaultWatch     = 5 * time.Minute
	bargeWindow      = 200 * time.Millisecond
	preemptWindow    = 300 * time.Millisecond
)

// Deps are the ports a composition root plugs in.
type Deps struct {
	Agents    Agents
	Store     Store
	Brain     Brain
	Hearing   Hearing
	Speech    Speech
	Audio     AudioDuplex
	Skills    Skills
	Borrowing Borrowing
	// SpeechModels installs the speech recognition model; nil where the
	// host has no installer (tests, the preview).
	SpeechModels SpeechModels
	// Brains connects and switches language models; Voices previews voices;
	// SpeechSources manages ASR, TTS, and Realtime sources. Nil where the
	// host has none.
	Brains        Brains
	Voices        Voices
	SpeechSources SpeechSources
	Watcher       Watcher
	Notifier      Notifier
	Clock         Clock
	Logger        *slog.Logger
	// WatchEvery is how often watch triggers are polled. Zero means 5 minutes.
	WatchEvery time.Duration
	// ExternalTriggers delegates scheduling to the resident runtime.
	ExternalTriggers bool
	// SkipAgentProbe leaves the startup catalog probe to the gateway. A second
	// probe would start another process for every mounted agent.
	SkipAgentProbe bool
}

// App is Orb's application service. It implements Orb.
type App struct {
	deps       Deps
	clock      Clock
	log        *slog.Logger
	hub        *hub
	watchEvery time.Duration

	lifeMu  sync.Mutex
	root    context.Context
	stop    context.CancelFunc
	started bool

	idSeq atomic.Uint64

	regMu     sync.Mutex
	timelines map[domain.SessionID][]domain.Entry
	live      map[domain.SessionID]bool
	bootWait  map[domain.SessionID]chan struct{}

	jobs chan job

	voiceMu      sync.Mutex
	listening    bool
	listenCancel context.CancelFunc
	voiceCmds    chan voiceCmd
	voiceGen     atomic.Int64
	dropUnspoken atomic.Bool
	cancels      cancelSlot

	deferMu  sync.Mutex
	deferred []speechItem

	// speakingAsk is the permission Orb is saying aloud. A real barge-in
	// answers it reject_once; a backchannel leaves it waiting.
	askMu       sync.Mutex
	speakingAsk *spokenAsk

	fpMu         sync.Mutex
	fingerprints map[domain.TriggerID]string
	lastWatch    time.Time
	triggerKick  chan struct{}

	heardMu sync.Mutex
	heard   map[domain.TurnID]bool

	audioMu     sync.Mutex
	speechEnded time.Time
	audioLogged bool
}

type jobKind int

const (
	jobUser jobKind = iota
	jobHidden
	jobTrigger
	jobSpeak
)

type job struct {
	ctx        context.Context
	cancel     context.CancelFunc
	kind       jobKind
	text       string
	typed      bool
	speak      bool
	spec       bool
	gen        int64
	userTurn   domain.TurnID
	orbTurn    domain.TurnID
	trigger    domain.TriggerID
	feed       domain.FeedID
	excerpt    string
	askSession domain.SessionID
	askRequest string
}

type speechItem struct {
	text       string
	turn       domain.TurnID
	feed       domain.FeedID
	askSession domain.SessionID
	askRequest string
}

type voiceOp int

const (
	opInterrupt voiceOp = iota
	opSay
	opGreet
)

type voiceCmd struct {
	op   voiceOp
	gen  int64
	text string
}

// cancelSlot holds the cancel of the turn that is running, if any.
type cancelSlot struct {
	mu    sync.Mutex
	token int64
	fn    context.CancelFunc
}

func (s *cancelSlot) Set(fn context.CancelFunc) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token++
	s.fn = fn
	return s.token
}

func (s *cancelSlot) Clear(token int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == token {
		s.fn = nil
	}
}

func (s *cancelSlot) Fire() {
	s.mu.Lock()
	fn := s.fn
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// New builds an App. Call Start before serving the UI.
func New(d Deps) *App {
	if d.Clock == nil {
		d.Clock = wallClock{}
	}
	log := d.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	watch := d.WatchEvery
	if watch <= 0 {
		watch = defaultWatch
	}
	return &App{
		deps:         d,
		clock:        d.Clock,
		log:          log,
		hub:          newHub(d.Clock, State{}),
		watchEvery:   watch,
		timelines:    map[domain.SessionID][]domain.Entry{},
		live:         map[domain.SessionID]bool{},
		bootWait:     map[domain.SessionID]chan struct{}{},
		jobs:         make(chan job, 32),
		voiceCmds:    make(chan voiceCmd, 16),
		fingerprints: map[domain.TriggerID]string{},
		triggerKick:  make(chan struct{}, 1),
		heard:        map[domain.TurnID]bool{},
	}
}

var _ Orb = (*App)(nil)

// Start loads persisted state and starts the trigger engine, the agent event
// loop, and agent probing. Cancelling ctx stops those loops.
func (a *App) Start(ctx context.Context) error {
	if a.deps.Store == nil {
		return fmt.Errorf("orb: store is required")
	}
	a.lifeMu.Lock()
	if a.started {
		a.lifeMu.Unlock()
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	root, stop := context.WithCancel(ctx)
	a.root = root
	a.stop = stop
	a.started = true
	a.lifeMu.Unlock()

	if err := a.load(); err != nil {
		stop()
		a.lifeMu.Lock()
		a.started = false
		a.lifeMu.Unlock()
		return err
	}
	go a.convWorker(root)
	go a.agentEvents(root)
	if !a.deps.ExternalTriggers {
		go a.triggerLoop(root)
	}
	go a.refreshHealth(root)
	if a.deps.Brain != nil {
		go func() { _ = a.deps.Brain.Warm(root) }()
	}
	a.warm(root, a.deps.Hearing)
	a.warm(root, a.deps.Speech)
	if !a.deps.SkipAgentProbe {
		a.ProbeAgents()
	}
	return nil
}

func (a *App) warm(ctx context.Context, port any) {
	w, ok := port.(Warmer)
	if !ok || w == nil {
		return
	}
	go func() { _ = w.Warm(ctx) }()
}

func (a *App) ctx() context.Context {
	a.lifeMu.Lock()
	defer a.lifeMu.Unlock()
	if a.root != nil {
		return a.root
	}
	return context.Background()
}

func (a *App) now() time.Time { return a.clock.Now() }

func (a *App) mint(prefix string) string {
	n := a.idSeq.Add(1)
	return fmt.Sprintf("%s-%d-%d", prefix, a.now().UnixMilli(), n)
}

func (a *App) info(msg string, args ...any) { a.log.Info(msg, args...) }

func (a *App) warn(msg string, args ...any) { a.log.Warn(msg, args...) }

func (a *App) Snapshot() State { return a.hub.snapshot() }

func (a *App) Subscribe(fn func()) (unsubscribe func()) { return a.hub.subscribe(fn) }

func (a *App) Levels() Levels {
	if a.deps.Audio == nil {
		return Levels{}
	}
	return a.deps.Audio.Levels()
}

func (a *App) load() error {
	st := State{Settings: defaultSettings()}
	if saved, ok, err := a.deps.Store.LoadSettings(); err != nil {
		return fmt.Errorf("load settings: %w", err)
	} else if ok {
		st.Settings = saved
	} else if err := a.deps.Store.SaveSettings(st.Settings); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	st.Onboarded = a.deps.Store.Onboarded()

	sessions, err := a.deps.Store.Sessions()
	if err != nil {
		return fmt.Errorf("load sessions: %w", err)
	}
	for i := range sessions {
		if sessions[i].Status != domain.SessionClosed {
			sessions[i].Status = domain.SessionIdle
			sessions[i].Pending = nil
			sessions[i].Activity = ""
		}
		tl, err := a.deps.Store.Timeline(sessions[i].ID)
		if err != nil {
			return fmt.Errorf("load timeline: %w", err)
		}
		a.timelines[sessions[i].ID] = tl
	}
	sortSessions(sessions)
	st.Sessions = sessions

	turns, err := a.deps.Store.Conversation(maxTurns)
	if err != nil {
		return fmt.Errorf("load conversation: %w", err)
	}
	st.Conversation = turns

	feed, err := a.deps.Store.Feed()
	if err != nil {
		return fmt.Errorf("load feed: %w", err)
	}
	st.Feed = feed

	triggers, err := a.deps.Store.Triggers()
	if err != nil {
		return fmt.Errorf("load triggers: %w", err)
	}
	now := a.now()
	for i := range triggers {
		if triggers[i].Kind != domain.TriggerSchedule {
			continue
		}
		next, err := nextCron(triggers[i].Spec, now)
		if err != nil {
			continue
		}
		if triggers[i].NextFire.IsZero() || !triggers[i].NextFire.After(now) {
			triggers[i].NextFire = next
			_ = a.deps.Store.SaveTrigger(triggers[i])
		}
	}
	st.Triggers = triggers

	skills, err := a.deps.Store.Skills()
	if err != nil {
		return fmt.Errorf("load skills: %w", err)
	}
	st.Skills = a.mergeDiskSkills(skills)

	facts, err := a.deps.Store.Facts()
	if err != nil {
		return fmt.Errorf("load facts: %w", err)
	}
	st.Facts = facts

	if connectors, err := a.readConnectors(); err != nil {
		a.warn("connectors", "err", err)
	} else {
		st.Connectors = connectors
	}

	if a.deps.Agents != nil {
		prefs, err := a.deps.Store.AgentPrefs()
		if err != nil {
			return fmt.Errorf("load agent prefs: %w", err)
		}
		known := a.deps.Agents.Known()
		for i := range known {
			if on, ok := prefs[known[i].ID]; ok {
				known[i].Enabled = on
			}
		}
		st.Agents = known
	}
	a.hub.replace(st)
	return nil
}

func (a *App) mergeDiskSkills(saved []domain.Skill) []domain.Skill {
	if a.deps.Skills == nil {
		return saved
	}
	disk, err := a.deps.Skills.Load()
	if err != nil {
		a.warn("skills load", "err", err)
		return saved
	}
	byID := map[domain.SkillID]domain.Skill{}
	for _, s := range saved {
		byID[s.ID] = s
	}
	for _, s := range disk {
		if _, ok := byID[s.ID]; ok {
			continue
		}
		if s.Status == "" {
			s.Status = domain.SkillReady
		}
		byID[s.ID] = s
		_ = a.deps.Store.SaveSkill(s)
	}
	out := make([]domain.Skill, 0, len(byID))
	for _, s := range saved {
		out = append(out, byID[s.ID])
		delete(byID, s.ID)
	}
	for _, s := range disk {
		if extra, ok := byID[s.ID]; ok {
			out = append(out, extra)
			delete(byID, s.ID)
		}
	}
	return out
}

func defaultSettings() Settings {
	home, _ := os.UserHomeDir()
	ws := home
	if home != "" {
		code := filepath.Join(home, "code")
		if st, err := os.Stat(code); err == nil && st.IsDir() {
			ws = code
		}
	}
	return Settings{
		Language:    systemLanguage(),
		Proactivity: Balanced,
		Visual:      "live",
		Approval:    AllowReads,
		Workspace:   ws,
		Brain:       BrainDeepSeek,
		BrainModel:  "deepseek-flash",
		Voice:       "af_sarah",
	}
}

func systemLanguage() Language {
	return languageFromLocale(os.Getenv("LC_ALL"), os.Getenv("LANG"))
}

func languageFromLocale(values ...string) Language {
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.Contains(strings.ToLower(v), "zh") {
			return SimplifiedChinese
		}
		return English
	}
	return English
}

func (a *App) UpdateSettings(change func(*Settings)) error {
	if change == nil {
		return nil
	}
	var next Settings
	a.hub.update(func(st *State) {
		change(&st.Settings)
		st.Settings.Suggestions = NormalizeSuggestions(st.Settings.Suggestions)
		next = st.Settings
		next.Suggestions = append([]string(nil), st.Settings.Suggestions...)
	})
	if a.deps.Store == nil {
		return nil
	}
	if err := a.deps.Store.SaveSettings(next); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}

func (a *App) CompleteOnboarding() {
	if a.deps.Store != nil {
		if err := a.deps.Store.SetOnboarded(); err != nil {
			a.warn("onboarding", "err", err)
		}
	}
	a.hub.update(func(st *State) { st.Onboarded = true })
	if !a.isListening() {
		return
	}
	a.sendVoice(voiceCmd{op: opGreet})
}

func (a *App) refreshHealth(ctx context.Context) {
	h := Health{CheckedAt: a.now()}
	h.Brain = a.brainHealth(ctx)
	h.Microphone = portHealth(ctx, a.deps.Audio)
	h.Hearing = portHealth(ctx, a.deps.Hearing)
	h.Voice = a.voiceHealth(ctx)
	a.hub.update(func(st *State) { st.Health = h })
}

func (a *App) brainHealth(ctx context.Context) Dependency {
	if a.deps.Brain == nil {
		return Dependency{State: NotReady, Progress: -1}
	}
	return a.deps.Brain.Check(ctx)
}

func (a *App) voiceHealth(ctx context.Context) Dependency {
	if a.deps.Speech == nil {
		return Dependency{State: NotReady, Progress: -1}
	}
	return portHealth(ctx, a.deps.Speech)
}

func portHealth(ctx context.Context, port any) Dependency {
	if port == nil {
		return Dependency{State: Unavailable, Progress: -1}
	}
	if c, ok := port.(Checker); ok {
		return c.Check(ctx)
	}
	if r, ok := port.(ReadyProbe); ok {
		if err := r.Ready(ctx); err != nil {
			return Dependency{State: Unavailable, Progress: -1}
		}
		return Dependency{State: Ready, Progress: -1}
	}
	return Dependency{State: NotReady, Progress: -1}
}

func (a *App) RequestMicrophone(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	lang := a.Snapshot().Settings.Language
	if a.deps.Audio == nil {
		return fmt.Errorf("%s", Phrase(lang, "there is no microphone", "没有麦克风。"))
	}
	ask, ok := a.deps.Audio.(MicrophoneRequester)
	if !ok {
		return fmt.Errorf("%s", Phrase(lang, "this device cannot ask for the microphone", "这台设备不能请求麦克风权限。"))
	}
	checked := a.now()
	if err := ask.RequestMicrophone(ctx); err != nil {
		a.hub.update(func(st *State) {
			st.Health.Microphone = Dependency{State: Unavailable, Progress: -1}
			st.Health.CheckedAt = checked
		})
		return fmt.Errorf("%s", UserText(lang, oneLine(err)))
	}
	a.hub.update(func(st *State) {
		st.Health.Microphone = Dependency{State: Ready, Detail: "Microphone", Progress: -1}
		st.Health.CheckedAt = checked
	})
	return nil
}

func (a *App) enqueue(j job) {
	select {
	case a.jobs <- j:
	default:
		go func() { a.jobs <- j }()
	}
}

func (a *App) convWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-a.jobs:
			a.runJob(j)
			a.pumpDeferred()
		}
	}
}

func (a *App) runJob(j job) {
	if j.cancel != nil {
		token := a.cancels.Set(j.cancel)
		defer a.cancels.Clear(token)
		defer j.cancel()
	}
	if j.ctx == nil {
		j.ctx = a.ctx()
	}
	switch j.kind {
	case jobUser:
		a.runUserTurn(j)
	case jobHidden:
		a.runHidden(j)
	case jobTrigger:
		a.runTriggerJob(j)
	case jobSpeak:
		a.runSpeakJob(j)
	}
}

func (a *App) notePhase(gen int64, phase domain.VoicePhase) {
	if gen == 0 {
		return
	}
	a.hub.update(func(st *State) {
		if a.voiceGen.Load() != gen {
			return
		}
		if st.Voice.Phase == domain.VoiceOff {
			return
		}
		st.Voice.Phase = phase
		if phase != domain.VoiceHearing {
			st.Voice.Partial = ""
		}
	})
}

func (a *App) setPhase(gen int64, phase domain.VoicePhase, partial string) {
	a.hub.update(func(st *State) {
		if gen != 0 && a.voiceGen.Load() != gen {
			return
		}
		st.Voice.Phase = phase
		st.Voice.Partial = partial
		if phase != domain.VoiceOff && phase != domain.VoiceStarting {
			st.Voice.Problem = ""
		}
	})
}

func (a *App) setVoiceProblem(gen int64, problem string) {
	a.hub.update(func(st *State) {
		if gen != 0 && a.voiceGen.Load() != gen {
			return
		}
		st.Voice.Phase = domain.VoiceOff
		st.Voice.Partial = ""
		st.Voice.Problem = UserText(st.Settings.Language, problem)
	})
}

func (a *App) isListening() bool {
	a.voiceMu.Lock()
	defer a.voiceMu.Unlock()
	return a.listening
}

func (a *App) voiceIdle() bool {
	return a.Snapshot().Voice.Phase == domain.VoiceListening
}

func (a *App) sendVoice(cmd voiceCmd) {
	select {
	case a.voiceCmds <- cmd:
	default:
		go func() { a.voiceCmds <- cmd }()
	}
}

func (a *App) ensureTurn(t domain.Turn) {
	a.hub.update(func(st *State) {
		for i := range st.Conversation {
			if st.Conversation[i].ID == t.ID {
				return
			}
		}
		st.Conversation = append(st.Conversation, t)
		if len(st.Conversation) > maxTurns {
			st.Conversation = append([]domain.Turn(nil), st.Conversation[len(st.Conversation)-maxTurns:]...)
		}
	})
}

func (a *App) mutateTurn(id domain.TurnID, fn func(*domain.Turn)) (domain.Turn, bool) {
	var out domain.Turn
	var ok bool
	a.hub.update(func(st *State) {
		for i := range st.Conversation {
			if st.Conversation[i].ID != id {
				continue
			}
			fn(&st.Conversation[i])
			out = cloneTurn(st.Conversation[i])
			ok = true
			return
		}
	})
	return out, ok
}

func (a *App) saveTurn(t domain.Turn) {
	if a.deps.Store == nil || t.ID == "" {
		return
	}
	if err := a.deps.Store.SaveTurn(t); err != nil {
		a.warn("save turn", "err", err)
	}
}

func (a *App) removeTurn(id domain.TurnID) {
	if id == "" {
		return
	}
	a.hub.update(func(st *State) {
		for i := range st.Conversation {
			if st.Conversation[i].ID == id {
				st.Conversation = append(st.Conversation[:i], st.Conversation[i+1:]...)
				return
			}
		}
	})
}

func (a *App) markInFlightInterrupted() {
	var saved domain.Turn
	var ok bool
	a.hub.update(func(st *State) {
		for i := len(st.Conversation) - 1; i >= 0; i-- {
			t := &st.Conversation[i]
			if t.Speaker != domain.SpeakerOrb || t.Done {
				continue
			}
			if t.Text == "" && t.Spoken == 0 {
				st.Conversation = append(st.Conversation[:i], st.Conversation[i+1:]...)
				return
			}
			t.Interrupted = true
			t.Done = true
			saved = cloneTurn(*t)
			ok = true
			return
		}
	})
	if ok {
		a.saveTurn(saved)
	}
}

func (a *App) finishCancelled(j job) {
	// Speculative replies that were never played are dropped. Once speech has
	// started, the turn stays, with Spoken kept, even if the clause has not
	// finished. The flag rides on the job, so a newer turn cannot change this.
	if j.spec && !a.wasHeard(j.orbTurn) {
		turn, ok := a.mutateTurn(j.orbTurn, func(t *domain.Turn) {})
		if !ok || (turn.Spoken == 0 && !turn.Interrupted) {
			a.removeTurn(j.orbTurn)
			return
		}
	}
	turn, ok := a.mutateTurn(j.orbTurn, func(t *domain.Turn) {
		if t.Done {
			return
		}
		t.Interrupted = true
		t.Done = true
	})
	if ok {
		a.saveTurn(turn)
	}
	if j.gen != 0 {
		a.notePhase(j.gen, domain.VoiceListening)
	}
}

func (a *App) maySpeakUnprompted() bool {
	st := a.Snapshot()
	if st.Settings.Proactivity == Quiet {
		return false
	}
	if inQuietHours(st.Settings, a.now()) {
		return false
	}
	return true
}

func inQuietHours(s Settings, now time.Time) bool {
	if s.QuietFrom == "" || s.QuietUntil == "" {
		return false
	}
	from, ok1 := parseHM(s.QuietFrom)
	until, ok2 := parseHM(s.QuietUntil)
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

func (a *App) offerSpeech(text string, feed domain.FeedID) {
	a.queueSpeech(speechItem{text: text, feed: feed})
}

func (a *App) queueSpeech(item speechItem) {
	item.text = strings.TrimSpace(item.text)
	if item.text == "" || !a.maySpeakUnprompted() || !a.isListening() {
		return
	}
	if a.voiceIdle() {
		a.enqueueSpeak(item)
		return
	}
	a.pushDeferred(item)
}

func (a *App) enqueueSpeak(item speechItem) {
	ctx, cancel := context.WithCancel(a.ctx())
	a.enqueue(job{
		ctx: ctx, cancel: cancel, kind: jobSpeak,
		text: item.text, feed: item.feed, speak: true,
		gen:        a.voiceGen.Load(),
		orbTurn:    item.turn,
		askSession: item.askSession,
		askRequest: item.askRequest,
	})
}

func (a *App) pushDeferred(item speechItem) {
	a.deferMu.Lock()
	defer a.deferMu.Unlock()
	a.deferred = append(a.deferred, item)
	if len(a.deferred) > 8 {
		a.deferred = a.deferred[len(a.deferred)-8:]
	}
}

func (a *App) pumpDeferred() {
	if !a.voiceIdle() || !a.maySpeakUnprompted() || !a.isListening() {
		return
	}
	a.deferMu.Lock()
	if len(a.deferred) == 0 {
		a.deferMu.Unlock()
		return
	}
	item := a.deferred[0]
	a.deferred = a.deferred[1:]
	a.deferMu.Unlock()
	a.enqueueSpeak(item)
}

func sortSessions(s []domain.Session) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0; j-- {
			if !sessionBefore(s[j], s[j-1]) {
				break
			}
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func sessionBefore(a, b domain.Session) bool {
	if a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.ID > b.ID
	}
	return a.UpdatedAt.After(b.UpdatedAt)
}
