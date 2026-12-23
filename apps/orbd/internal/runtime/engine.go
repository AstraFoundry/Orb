package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/agent"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/gateway"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/perception"
	"orb.local/core/proactive"
	branchjournal "orb.local/core/session/journal"
	"orb.local/core/skill"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/borrow"
	"orb.local/orbd/infrastructure/brain"
	"orb.local/orbd/infrastructure/folders"
	"orb.local/orbd/infrastructure/gateway/acp"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/keychain"
	memoryDisk "orb.local/orbd/infrastructure/memory"
	"orb.local/orbd/infrastructure/plugins"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/speech"
	"orb.local/orbd/infrastructure/speechmodel"
	"orb.local/orbd/infrastructure/speechregistry"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/orbd/internal/server"
)

const owner = "local"

type engine struct {
	application.Orb
	ctx                 context.Context
	log                 *slog.Logger
	trace               *computerTrace
	continuation        *cascade.DesktopContinuation
	continuationMu      sync.Mutex
	continuationLibrary string
	store               *store.Store
	tasks               *task.Runtime
	catalog             *gateway.Registry
	sessions            *gateway.SessionRegistry
	keys                *keychain.Store
	models              llm.Registry
	slot                *modelSlot
	memory              *memoryDisk.Markdown
	observe             *perception.Context
	scheduler           *proactive.Scheduler
	lookout             *proactive.Lookout
	consolidator        *memory.Consolidator
	surfaces            *surface.Store

	goals       *surface.GoalBook
	branches    *branchjournal.Book
	decisions   *decisions
	scanner     *borrow.Scanner
	offers      *borrow.Offer
	settler     *feedSettler
	feedWake    chan struct{}
	inheritMu   sync.Mutex
	inheriting  bool
	dataDir     string
	skillPrompt string
	audio       application.AudioDuplex
	ear         *hearing.Ear
	speechReg   *speechregistry.Service
	ttsRouter   *speech.Router
	pages       *pageTools
	live        *voiceRun
	pageShown   string
	plugins     *plugins.Manager
	pluginTools *surface.ToolBridge

	mu        sync.Mutex
	voice     domain.Voice
	presence  domain.Presence
	micReady  application.Dependency
	turns     []domain.Turn
	listeners map[uint64]func()
	next      uint64
	desired   bool
	returns   returnState
	pending   int
	// held refuses a new voice session while a packaged host checks for idle.
	// shutting stays set once that check found the daemon idle.
	held     bool
	shutting bool
	control  chan struct{}
	inputMu  sync.Mutex
	input    chan voiceInput
}

// Open connects the modular speech, planning, execution, and context paths.
// The older facade still serves existing direct-session and skill controls.
func Open(ctx context.Context, dir string, log *slog.Logger, notify application.Notifier, audio application.AudioDuplex, host *server.Server) (application.Orb, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	var release []func()
	closeAll := func() {
		cancel()
		for _, stop := range slices.Backward(release) {
			stop()
		}
	}
	st, err := store.Open(dir)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	release = append(release, func() { _ = st.Close() })
	e, err := openEngine(ctx, dir, log, notify, audio, host, st, &release)
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	return e, closeAll, nil
}

func openEngine(ctx context.Context, dir string, log *slog.Logger, notify application.Notifier, audio application.AudioDuplex, host *server.Server, st *store.Store, release *[]func()) (*engine, error) {
	if err := st.ImportLegacyJournals(ctx, dir); err != nil {
		return nil, fmt.Errorf("import runtime journals: %w", err)
	}
	keys := &keychain.Store{}
	slot := &modelSlot{}
	modelsSvc := &brain.Service{Dir: dir, Keys: keys, Log: log}
	modelsSvc.Rebuild = func(ctx context.Context, profiles []llm.Profile, active string) error {
		return slot.install(profiles, active, keys, nil)
	}
	modelsSvc.Legacy = func(ctx context.Context, settings application.Settings) ([]llm.Profile, error) {
		return legacyProfiles(ctx, settings, keys)
	}
	recognizer := speechmodel.Open(dir)
	speechReg := &speechregistry.Service{
		DeepSeekOnly: os.Getenv("ORB_SPEECH_PROVIDER") == "deepseek",
		Dir:          dir,
		Keys:         keys,
		Log:          log,
		ASRPrimary:   recognizer,
	}
	ttsRouter := speech.NewRouter(speechReg.ResolveTTS, log)
	*release = append(*release, ttsRouter.Close)
	voices := &speech.Preview{Speaker: ttsRouter, Audio: audio, Log: log}
	ear := hearing.New()
	ear.Models = recognizer
	ear.ResolveLocalStore = speechReg.ResolveLocalASR
	ear.ResolveCloud = speechReg.ResolveCloudASR
	ear.Log = log
	if dir != "" {
		if err := skill.Ensure(filepath.Join(dir, "skills")); err != nil {
			return nil, err
		}
	}
	base, scanner, stopLegacy, err := openLegacy(ctx, dir, log, notify, st.Legacy(), keys, recognizer, ear, modelsSvc, voices, speechReg)
	if err != nil {
		return nil, err
	}
	*release = append(*release, stopLegacy)
	modelsSvc.Publish = func(sources []domain.BrainSource) { base.SetBrainSources(sources) }
	modelsSvc.Apply = func(profile llm.Profile) error {
		return base.UpdateSettings(func(s *application.Settings) { applyBrainSettings(s, profile) })
	}
	speechReg.Settings = func() application.Settings { return base.Snapshot().Settings }
	speechReg.Apply = base.UpdateSettings
	speechReg.Publish = base.SetSpeechSources
	speechReg.Voices = base.SetVoices
	if err := modelsSvc.Boot(ctx, base.Snapshot().Settings); err != nil {
		return nil, fmt.Errorf("configure model registry: %w", err)
	}
	if err := speechReg.Boot(ctx); err != nil {
		return nil, fmt.Errorf("configure speech registry: %w", err)
	}
	settings := base.Snapshot().Settings
	hooks := &pluginHooks{}
	sessions, err := gateway.NewSessionRegistry(ctx, st)
	if err != nil {
		return nil, err
	}
	var catalog *gateway.Registry
	var surfaceStore *surface.Store
	var branches *branchjournal.Book
	timeline := sessionTimeline{app: st, branches: func(id domain.SessionID) []domain.Entry { return branches.Timeline(id) }}
	surfaceStore, err = surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{
		Journal: st,
		EvidenceExists: evidenceChecker(ctx, st, timeline, sessions, func() []gateway.Descriptor {
			if catalog == nil {
				return nil
			}
			return catalog.Agents()
		}, &surfaceStore),
	})
	if err != nil {
		return nil, err
	}
	if err := surfaceStore.ReconcileBoards(ctx); err != nil {
		return nil, fmt.Errorf("recover goal boards: %w", err)
	}
	commands := acp.Commands()
	agentIDs := make([]string, 0, len(commands))
	for _, cmd := range commands {
		agentIDs = append(agentIDs, cmd.ID)
	}
	gate := &pluginGate{}
	pluginTools := &surface.ToolBridge{}
	surfaceMCP, mcpBase, stopSurfaceMCP, err := startSurfaceMCPExtra(surfaceStore, agentIDs, gate, pluginTools)
	if err != nil {
		return nil, err
	}
	*release = append(*release, stopSurfaceMCP)
	catalog, err = mountACP(settings.Workspace, sessions, surfaceMCP, hooks)
	if err != nil {
		return nil, err
	}
	*release = append(*release, func() { _ = catalog.Close() })
	libraries, err := memoryDisk.Open(filepath.Join(dir, "memory"))
	if err != nil {
		return nil, err
	}
	if settings.MemoryLibrary != "" {
		if err := libraries.Select(ctx, settings.MemoryLibrary); err != nil {
			return nil, err
		}
	}
	observations := &perception.Context{}
	enabled := enabledCatalog{Registry: catalog, prefs: st.AgentPrefs}
	goalBook := surface.NewGoalBook(surfaceStore, st.ContextIndex())
	goalBook.Session = func(id domain.SessionID) (domain.Session, bool) {
		rows, err := st.Sessions()
		if err != nil {
			return domain.Session{}, false
		}
		for _, row := range rows {
			if row.ID == id {
				return row, true
			}
		}
		return domain.Session{}, false
	}
	goalBook.Agent = func(sessionID string) string {
		for _, desc := range catalog.Agents() {
			for _, binding := range sessions.Sessions(desc.ID) {
				if binding.ID == sessionID {
					return desc.ID
				}
			}
		}
		return ""
	}
	branches, err = branchjournal.Open(ctx, branchjournal.Config{Store: st, Log: log})
	if err != nil {
		return nil, err
	}
	stopJournal := branches.Bind(catalog)
	// The scheduler starts after the Main Agent; its subscriptions bind then.
	subscriptions := &subscriptionPort{}
	main, err := agent.New(agent.Config{
		Model: slot, Gateway: enabled, Sessions: sessions, Memory: memory.Service{Store: libraries},
		ContextIndex: st.ContextIndex(), Goals: goalBook, Folders: folders.Folders{}, Subscriptions: subscriptions,
		Perception: func(_, _ string) string { return observations.Render(time.Now()) },
	})
	if err != nil {
		return nil, err
	}
	manager, err := task.NewManager(ctx, task.Config{Gateway: enabled, Worker: main.Run, MaxActive: 4, MaxPerOwner: 2,
		Store: st, Reattach: reattachTask(sessions, enabled), OnWork: branches.Note,
	})
	if err != nil {
		return nil, err
	}
	*release = append(*release, manager.Close)
	var surfaceSrv *surface.Server
	if host != nil {
		surfaceSrv = &surface.Server{
			Store:   surfaceStore,
			Token:   host.Token,
			Context: ctx,
			OnReply: surfaceReplyHandler(manager, surfaceStore, goalBook, slot),
		}
		host.Surface = surfaceSrv
	}
	settler := &feedSettler{store: surfaceStore}
	scheduler, err := proactive.New(ctx, proactive.Config{
		Store: proactiveDisk.StateFile{Dir: dir, Legacy: st}, Tasks: manager, Owner: owner,
		Watcher: &proactiveDisk.Watcher{DataDir: dir}, Allowed: st.ScheduleAllowed,
		OnError: func(err error) { log.Warn("proactive runtime", "err", err) },
	})
	if err != nil {
		return nil, err
	}
	subscriptions.bind(scheduler)
	reader := surface.Research{
		Store: surfaceStore, Model: slot, Fetch: proactiveDisk.ReadSource,
		Language: func() string { return string(base.Snapshot().Settings.Language) },
		PreferencesText: func() string {
			docs, err := (memory.Service{Store: libraries}).Read(ctx, "")
			if err != nil {
				log.Warn("feed preferences unavailable")
				return ""
			}
			if len(docs) > 0 {
				return docs[0].Markdown // USER.md in the selected library.
			}
			return ""
		},
	}
	lookout, err := proactive.NewLookout(proactive.LookoutConfig{
		Source: proactiveDisk.DaemonLookoutSource{
			Tasks:           manager,
			TimelineReader:  timeline,
			ProactiveReader: scheduler,
			Surfaces:        surfaceStore,
		},
		Enabled: func() bool {
			return hooks.lookoutOn(base.Snapshot().Settings.Proactivity != application.Quiet)
		},
		Emit: func(emitCtx context.Context, idea proactive.LookoutIdea) error {
			if idea.GoalID == "" || len(idea.Evidence) == 0 {
				return nil
			}
			_, err := surfaceStore.AddComment(surface.Target{Kind: contract.Goal, ID: string(idea.GoalID)}, domain.FeedComment{ID: "lookout-" + idea.ID, AgentID: "orb", Role: domain.CommentWatcher, Text: idea.Title + "\n" + idea.Summary, EvidenceRefs: idea.Evidence}, contract.AddCommentOptions{})
			if errors.Is(err, contract.ErrConflict) {
				return nil
			}
			return err
		},
		OnError: func(err error) { log.Warn("lookout patrol", "err", err) },
	})
	if err != nil {
		return nil, err
	}
	offers := &borrow.Offer{
		Scanner: scanner, Surfaces: surfaceStore,
		Language: func() string { return string(base.Snapshot().Settings.Language) },
		AgentName: func(id domain.AgentID) string {
			for _, command := range acp.Commands() {
				if command.ID == string(id) && command.Name != "" {
					return command.Name
				}
			}
			for _, agent := range base.Snapshot().Agents {
				if agent.ID == id && agent.Name != "" {
					return agent.Name
				}
			}
			if id == "" {
				return "agent"
			}
			return string(id)
		},
		Instructions: memoryInstructions{mem: memory.Service{Store: libraries}},
		OnError:      func(err error) { log.Warn("inheritance", "err", err) },
	}
	dec := newDecisions(goalBook, surfaceStore, manager)
	lang := func() application.Language { return base.Snapshot().Settings.Language }
	slot.language = lang
	recognizer.Language = lang
	dec.approval = func() application.ApprovalPolicy { return base.Snapshot().Settings.Approval }
	dec.language = lang
	dec.log = log
	e := &engine{
		Orb: base, ctx: ctx, log: log, store: st, tasks: manager, catalog: catalog, sessions: sessions, keys: keys, models: slot, slot: slot,
		memory: libraries, observe: observations, scheduler: scheduler, lookout: lookout, surfaces: surfaceStore, goals: goalBook, branches: branches,
		decisions: dec, scanner: scanner, returns: returnState{wake: make(chan struct{}, 1)},
		offers: offers, settler: settler, feedWake: make(chan struct{}, 1), dataDir: dir, audio: audio, ear: ear,
		speechReg: speechReg, ttsRouter: ttsRouter,
		voice: domain.Voice{Phase: domain.VoiceOff}, listeners: make(map[uint64]func()),
		control: make(chan struct{}, 1), input: make(chan voiceInput, 16),
		pages: newPageTools(), pluginTools: pluginTools,
	}
	trace, closeTrace := openComputerTrace(dir, log)
	e.trace = trace
	*release = append(*release, closeTrace)
	if surfaceSrv != nil {
		surfaceSrv.OnResultOpened = e.resultOpened
		surfaceSrv.OnAsk = e.answerAsk
		surfaceSrv.OnCommentAsk = e.decisions.Answer
		surfaceSrv.Notices = func() []domain.FeedItem { return e.Snapshot().Feed }
	}
	if dir != "" {
		if err := e.openPlugins(dir, gate, hooks, keys, scheduler, surfaceStore, surfaceSrv, mcpBase); err != nil {
			return nil, err
		}
		*release = append(*release, func() { _ = e.plugins.Close() })
	}
	if base.Snapshot().Onboarded {
		e.kickInherit()
	}
	consolidator := &memory.Consolidator{
		Memory:    memory.Service{Store: libraries},
		Model:     slot,
		ShouldRun: func() bool { return !e.wantMic() && !e.hasActiveTasks() },
	}
	e.consolidator = consolidator
	branches.SetOnFlush(e.changed)
	ear.Terms = func() []string {
		st := e.Snapshot()
		return asr.Hotwords(st.Agents, st.Settings.BrainModel)
	}
	*release = append(*release, branches.Close, stopJournal, ear.Close, base.Subscribe(e.changed), catalog.Subscribe(observations.ObserveAgent),
		manager.Subscribe(func(ev task.Event) {
			next, skip := e.decisions.Handle(ctx, ev)
			if !skip {
				if err := goalBook.ObserveTask(ctx, owner, next); err != nil && ctx.Err() == nil {
					log.Warn("sync goal branch", "err", err)
				}
			}
			if err := scheduler.ObserveTask(ctx, ev); err != nil && ctx.Err() == nil {
				log.Warn("observe proactive task", "err", err)
			}
			if ev.Task.State.Terminal() {
				surfaceStore.ActionsChanged()
			}
			e.trackWork(ev)
			e.observePluginTask(ev)
			e.changed()
		}),
	)
	var workers sync.WaitGroup
	workers.Go(func() { scheduler.Run(ctx) })
	workers.Go(func() { reader.Run(ctx) })
	// Keep settling pre-upgrade asks without enqueuing work as articles.
	*release = append(*release, e.feedEvents(ctx)(func(domain.FeedItem) { surfaceStore.ActionsChanged() }))
	workers.Go(func() { lookout.Run(ctx) })
	workers.Go(func() { e.prepareReturns(slot) })
	workers.Go(func() { archiveSettled(ctx, surfaceStore, log) })
	workers.Go(func() { consolidator.Run(ctx) })
	workers.Go(func() { e.probe(ctx) })
	workers.Go(func() { e.voiceLoop(host, slot) })
	*release = append(*release, workers.Wait)
	return e, nil
}

func (e *engine) hasActiveTasks() bool {
	if e.tasks == nil {
		return false
	}
	for _, t := range e.tasks.List() {
		if !t.State.Terminal() {
			return true
		}
	}
	return false
}

func mountACP(cwd string, sessions *gateway.SessionRegistry, surfaceMCP map[string]sdk.McpServer, hooks *pluginHooks) (*gateway.Registry, error) {
	catalog, err := gateway.NewRegistry()
	if err != nil {
		return nil, err
	}
	for _, command := range acp.Commands() {
		var extraMCP []sdk.McpServer
		if mcp, ok := surfaceMCP[command.ID]; ok {
			extraMCP = []sdk.McpServer{mcp}
		}
		port, err := acp.New(acp.Config{
			Command: command, DefaultCwd: cwd, Sessions: sessions, ExtraMCP: extraMCP,
			PluginMCP: hooks.mcpServers, MainPrompt: hooks.mainPrompt, WorkerPrompt: hooks.workerPrompt,
		})
		if err == nil {
			err = catalog.Mount(port)
		}
		if err != nil {
			_ = catalog.Close()
			return nil, err
		}
	}
	return catalog, nil
}

type enabledCatalog struct {
	*gateway.Registry
	prefs func() (map[domain.AgentID]bool, error)
}

// suppressed reports a user preference that turns an agent off. Agents stay
// available until that preference exists; the legacy row starts disabled
// because its own probe no longer runs.
func (g enabledCatalog) suppressed(id string) bool {
	if g.prefs == nil {
		return false
	}
	prefs, err := g.prefs()
	if err != nil {
		return false
	}
	on, ok := prefs[domain.AgentID(id)]
	return ok && !on
}

func (g enabledCatalog) Port(id string) (gateway.Port, bool) {
	if g.suppressed(id) {
		return nil, false
	}
	return g.Registry.Port(id)
}

func (g enabledCatalog) Agents() []gateway.Descriptor {
	return slices.DeleteFunc(g.Registry.Agents(), func(agent gateway.Descriptor) bool {
		return g.suppressed(agent.ID)
	})
}

func projectAgents(rows []domain.Agent, live []gateway.Descriptor, prefs func() (map[domain.AgentID]bool, error)) []domain.Agent {
	byID := make(map[string]gateway.Descriptor, len(live))
	for _, desc := range live {
		byID[desc.ID] = desc
	}
	var stored map[domain.AgentID]bool
	if prefs != nil {
		stored, _ = prefs()
	}
	out := slices.Clone(rows)
	for i := range out {
		desc, ok := byID[string(out[i].ID)]
		if !ok {
			continue
		}
		out[i].Availability = domain.AgentAvailability(desc.Availability)
		out[i].Problem = desc.Problem
		out[i].Version = desc.Version
		out[i].ProbedAt = desc.ProbedAt
		out[i].CanLoadSession = desc.Capabilities.LoadSession
		out[i].Modes = append([]string(nil), desc.Capabilities.Modes...)
		out[i].Models = append([]string(nil), desc.Capabilities.Models...)
		if on, explicit := stored[out[i].ID]; explicit {
			out[i].Enabled = on
		} else {
			out[i].Enabled = desc.Availability == gateway.Ready
		}
	}
	return out
}

func (e *engine) Snapshot() application.State {
	base := e.Orb.Snapshot()
	e.mu.Lock()
	voice, mic := e.voice, e.micReady
	base.Conversation = append(base.Conversation, e.turns...)
	e.mu.Unlock()
	if len(base.Conversation) > 200 {
		base.Conversation = base.Conversation[len(base.Conversation)-200:]
	}
	if mic.State != "" {
		base.Health.Microphone = mic
	}
	base.Presence = e.presenceNow()
	agents := e.catalog.Agents()
	base.Agents = projectAgents(base.Agents, agents, e.store.AgentPrefs)
	for i := range base.Agents {
		base.Agents[i].Problem = application.UserText(base.Settings.Language, base.Agents[i].Problem)
	}
	var bindings []gateway.SessionBinding
	for _, agent := range agents {
		for _, binding := range e.sessions.Sessions(agent.ID) {
			if binding.Owner == owner {
				bindings = append(bindings, binding)
			}
		}
	}
	libraries, _ := e.memory.Libraries(e.ctx)
	names := make([]string, 0, len(libraries))
	for _, library := range libraries {
		names = append(names, library.ID)
	}
	selected, _ := e.memory.Selected(e.ctx)
	base.Settings.MemoryLibrary = selected
	state := e.scheduler.Snapshot()
	base.Triggers = nil
	for _, rule := range state.Rules {
		base.Triggers = append(base.Triggers, rule.Trigger)
	}
	sort.Slice(base.Triggers, func(i, j int) bool {
		return base.Triggers[i].CreatedAt.After(base.Triggers[j].CreatedAt)
	})
	base.Feed = append(base.Feed, state.Feed...)
	if e.decisions != nil {
		base.Feed = append(e.decisions.Notices(), base.Feed...)
	}
	if e.plugins != nil {
		base.Feed = append(base.Feed, e.plugins.FeedItems()...)
	}
	sort.SliceStable(base.Feed, func(i, j int) bool {
		return base.Feed[i].CreatedAt.After(base.Feed[j].CreatedAt)
	})
	base.Health.Brain = brainDependency(e.slot)
	if e.ear != nil {
		base.Health.Hearing = e.ear.Check(e.ctx)
	}
	if e.speechReg != nil {
		base.Health.Voice = e.speechReg.CheckTTS(e.ctx, base.Settings)
	} else {
		base.Health.Voice = speech.InstalledVoice(base.Settings.Voice, base.Settings.Language)
	}
	projected := application.ProjectRuntime(base, voice, e.tasks.List(), e.models.Profiles(), names, bindings)
	if e.branches != nil {
		projected.Sessions = branchjournal.Overlay(projected.Sessions, e.branches.Sessions())
	}
	if e.plugins != nil {
		proj, theme := e.plugins.Project(projected.Settings.Theme)
		projected.Plugins = proj.Plugins
		projected.Views = proj.Views
		projected.Tools = proj.Tools
		projected.Themes = proj.Themes
		projected.Changes = proj.Changes
		projected.Settings.Theme = theme
	}
	return projected
}

// Timeline returns the session the desktop App opened, or the branch journal
// when that App has no rows for the id. Branch sessions are watched from the
// goal canvas and are not App sessions.
func (e *engine) Timeline(id domain.SessionID) []domain.Entry {
	if e.Orb != nil {
		if entries := e.Orb.Timeline(id); len(entries) > 0 {
			return entries
		}
	}
	if e.branches != nil {
		return e.branches.Timeline(id)
	}
	return nil
}

// sessionTimeline is Timeline for the Lookout and the evidence check: a
// goal's branches run as branch sessions, whose entries only the branch
// journal holds.
type sessionTimeline struct {
	app interface {
		Timeline(domain.SessionID) ([]domain.Entry, error)
	}
	branches func(domain.SessionID) []domain.Entry
}

func (t sessionTimeline) Timeline(id domain.SessionID) ([]domain.Entry, error) {
	entries, err := t.app.Timeline(id)
	if err != nil || len(entries) > 0 || t.branches == nil {
		return entries, err
	}
	return t.branches(id), nil
}

func (e *engine) Levels() application.Levels { return e.audio.Levels() }

func (e *engine) Subscribe(fn func()) func() {
	e.mu.Lock()
	e.next++
	id := e.next
	e.listeners[id] = fn
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		delete(e.listeners, id)
		e.mu.Unlock()
	}
}

func (e *engine) changed() {
	e.mu.Lock()
	callbacks := make([]func(), 0, len(e.listeners))
	for _, callback := range e.listeners {
		callbacks = append(callbacks, callback)
	}
	e.mu.Unlock()
	for _, callback := range callbacks {
		callback()
	}
}

func (e *engine) ProbeAgents() {
	go e.probe(e.ctx)
}

// probe publishes each agent as soon as its probe settles.
func (e *engine) probe(ctx context.Context) {
	e.catalog.ProbeEach(ctx, func(desc gateway.Descriptor) {
		e.log.Info("agent probe", "id", desc.ID, "availability", desc.Availability, "problem", desc.Problem)
		e.changed()
	})
}

func (e *engine) RequestMicrophone(ctx context.Context) error {
	mic, ok := e.audio.(application.MicrophoneRequester)
	if !ok {
		return errors.New(application.Phrase(e.Snapshot().Settings.Language, "Microphone is unavailable.", "麦克风不可用。"))
	}
	err := mic.RequestMicrophone(ctx)
	e.mu.Lock()
	e.micReady = application.Dependency{State: application.Ready, Progress: -1}
	if err != nil {
		e.micReady = application.Dependency{State: application.Unavailable, Progress: -1, Detail: err.Error()}
	}
	e.mu.Unlock()
	e.changed()
	return err
}

func (e *engine) EnableTrigger(id domain.TriggerID, on bool) error {
	err := e.scheduler.Enable(e.ctx, id, on)
	e.changed()
	return err
}

func (e *engine) DeleteTrigger(id domain.TriggerID) error {
	err := e.scheduler.Delete(e.ctx, id)
	e.changed()
	return err
}

func (e *engine) Dismiss(id domain.FeedID) {
	if e.decisions != nil {
		e.decisions.Dismiss(id)
	}
	e.resolveFeedItem(id)
	if e.settler != nil {
		e.settler.Note(id, "")
		e.settler.Flush()
	}
	e.changed()
}
