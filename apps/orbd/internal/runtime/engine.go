package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/gateway/acp"
	"orb.local/orbd/infrastructure/keychain"
	memoryDisk "orb.local/orbd/infrastructure/memory"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/orbd/internal/server"
)

const owner = "local"

type engine struct {
	application.Orb
	ctx          context.Context
	log          *slog.Logger
	store        *store.Store
	tasks        *task.Runtime
	catalog      *gateway.Registry
	sessions     *gateway.SessionRegistry
	keys         *keychain.Store
	models       llm.Registry
	memory       *memoryDisk.Markdown
	observe      *perception.Context
	scheduler    *proactive.Scheduler
	lookout      *proactive.Lookout
	consolidator *memory.Consolidator
	surfaces     *surface.Store
	audio        application.AudioDuplex

	mu        sync.Mutex
	voice     domain.Voice
	micReady  application.Dependency
	turns     []domain.Turn
	listeners map[uint64]func()
	next      uint64
	desired   bool
	control   chan struct{}
	input     chan string
	interrupt chan struct{}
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
	base, stopLegacy, err := openLegacy(ctx, dir, log, notify, st.Legacy(), keys)
	if err != nil {
		return nil, err
	}
	*release = append(*release, stopLegacy)
	settings := base.Snapshot().Settings
	profiles, model, err := modelRegistry(ctx, dir, settings, keys)
	if err != nil {
		return nil, fmt.Errorf("configure model registry: %w", err)
	}
	sessions, err := gateway.NewSessionRegistry(ctx, st)
	if err != nil {
		return nil, err
	}
	var catalog *gateway.Registry
	var surfaceStore *surface.Store
	surfaceStore, err = surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{
		EvidenceExists: evidenceChecker(ctx, st, sessions, func() []gateway.Descriptor {
			if catalog == nil {
				return nil
			}
			return catalog.Agents()
		}, &surfaceStore),
	})
	if err != nil {
		return nil, err
	}
	commands := acp.Commands()
	agentIDs := make([]string, 0, len(commands))
	for _, cmd := range commands {
		agentIDs = append(agentIDs, cmd.ID)
	}
	surfaceMCP, stopSurfaceMCP, err := startSurfaceMCP(surfaceStore, agentIDs)
	if err != nil {
		return nil, err
	}
	*release = append(*release, stopSurfaceMCP)
	catalog, err = mountACP(settings.Workspace, sessions, surfaceMCP)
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
	main, err := agent.New(agent.Config{
		Model: model, Gateway: enabled, Sessions: sessions, Memory: memory.Service{Store: libraries},
		ContextIndex: st.ContextIndex(), Goals: goalBook,
		Perception: func(_, _ string) string { return observations.Render(time.Now()) },
	})
	if err != nil {
		return nil, err
	}
	manager, err := task.NewManager(ctx, task.Config{Gateway: enabled, Worker: main.Run, MaxActive: 4, MaxPerOwner: 2,
		Store: st, Reattach: reattachTask(sessions, enabled),
	})
	if err != nil {
		return nil, err
	}
	*release = append(*release, manager.Close)
	if host != nil {
		host.Surface = &surface.Server{
			Store:   surfaceStore,
			Token:   host.Token,
			Context: ctx,
			OnReply: surfaceReplyHandler(manager, surfaceStore),
		}
	}
	scheduler, err := proactive.New(ctx, proactive.Config{
		Store: proactiveDisk.StateFile{Dir: dir, Legacy: st}, Tasks: manager, Owner: owner,
		Watcher: &proactiveDisk.Watcher{DataDir: dir},
		OnError: func(err error) { log.Warn("proactive runtime", "err", err) },
	})
	if err != nil {
		return nil, err
	}
	composer := &surface.PostComposer{
		Store: surfaceStore,
		Model: model,
		OnIndexed: func(idxCtx context.Context, detail surface.Detail) error {
			return indexSurfaceDetail(idxCtx, st.ContextIndex(), detail)
		},
	}
	lookout, err := proactive.NewLookout(proactive.LookoutConfig{
		Source: proactiveDisk.DaemonLookoutSource{
			Tasks:           manager,
			TimelineReader:  st,
			ProactiveReader: scheduler,
			Surfaces:        surfaceStore,
		},
		Enabled: func() bool { return base.Snapshot().Settings.Proactivity != application.Quiet },
		Emit: func(emitCtx context.Context, idea proactive.LookoutIdea) error {
			_, err := composer.Compose(emitCtx, surface.ComposeEvent{
				ID:           idea.ID,
				TopicKey:     idea.TopicKey,
				GoalID:       idea.GoalID,
				Kind:         idea.Kind,
				Rank:         idea.Rank,
				Headline:     idea.Title,
				Text:         idea.Summary,
				Why:          idea.Why,
				Role:         domain.CommentWatcher,
				EvidenceRefs: idea.Evidence,
			})
			return err
		},
		OnError: func(err error) { log.Warn("lookout patrol", "err", err) },
	})
	if err != nil {
		return nil, err
	}
	e := &engine{
		Orb: base, ctx: ctx, log: log, store: st, tasks: manager, catalog: catalog, sessions: sessions, keys: keys, models: profiles,
		memory: libraries, observe: observations, scheduler: scheduler, lookout: lookout, surfaces: surfaceStore, audio: audio,
		voice: domain.Voice{Phase: domain.VoiceOff}, listeners: make(map[uint64]func()),
		control: make(chan struct{}, 1), input: make(chan string, 16), interrupt: make(chan struct{}, 1),
	}
	consolidator := &memory.Consolidator{
		Memory:    memory.Service{Store: libraries},
		Model:     model,
		ShouldRun: func() bool { return !e.wantMic() && !e.hasActiveTasks() },
	}
	e.consolidator = consolidator
	*release = append(*release, base.Subscribe(e.changed), catalog.Subscribe(observations.ObserveAgent),
		manager.Subscribe(func(ev task.Event) {
			e.changed()
			if err := goalBook.ObserveTask(ctx, owner, ev); err != nil && ctx.Err() == nil {
				log.Warn("sync goal branch", "err", err)
			}
			if err := scheduler.ObserveTask(ctx, ev); err != nil && ctx.Err() == nil {
				log.Warn("observe proactive task", "err", err)
			}
		}),
	)
	var workers sync.WaitGroup
	workers.Go(func() { scheduler.Run(ctx) })
	workers.Go(func() {
		if err := composer.Run(ctx, manager, proactiveFeedSource(ctx, scheduler)); err != nil && ctx.Err() == nil {
			log.Warn("surface composer stopped", "err", err)
		}
	})
	workers.Go(func() { lookout.Run(ctx) })
	workers.Go(func() { consolidator.Run(ctx) })
	workers.Go(func() { e.probe(ctx) })
	workers.Go(func() { e.voiceLoop(host, model) })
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

func mountACP(cwd string, sessions *gateway.SessionRegistry, surfaceMCP map[string]sdk.McpServer) (*gateway.Registry, error) {
	catalog, err := gateway.NewRegistry()
	if err != nil {
		return nil, err
	}
	for _, command := range acp.Commands() {
		var extraMCP []sdk.McpServer
		if mcp, ok := surfaceMCP[command.ID]; ok {
			extraMCP = []sdk.McpServer{mcp}
		}
		port, err := acp.New(acp.Config{Command: command, DefaultCwd: cwd, Sessions: sessions, ExtraMCP: extraMCP})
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
	agents := e.catalog.Agents()
	base.Agents = projectAgents(base.Agents, agents, e.store.AgentPrefs)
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
	sort.SliceStable(base.Feed, func(i, j int) bool {
		return base.Feed[i].CreatedAt.After(base.Feed[j].CreatedAt)
	})
	return application.ProjectRuntime(base, voice, e.tasks.List(), e.models.Profiles(), names, bindings)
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
		return errors.New("Microphone is unavailable.")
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
	if err := e.scheduler.Dismiss(e.ctx, id); err != nil {
		e.Orb.Dismiss(id)
	}
	e.changed()
}
