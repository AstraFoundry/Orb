package plugins

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
	"orb.local/core/surface"
)

const (
	orbVersion   = "1.0.0"
	changeCap    = 200
	healthWindow = 10 * time.Minute
	healthLimit  = 3
)

// Endpoint is one connector the host starts.
type Endpoint struct {
	Dir     string
	Command string
	Args    []string
	Env     map[string]string
	URL     string
	Bearer  string
}

// Tool is one tool a connector listed.
type Tool struct {
	Name        string
	Description string
	Input       json.RawMessage
}

// Session is a running connector.
type Session interface {
	Tools() []Tool
	Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error)
	Close() error
}

// Dialer starts a connector. Tests pass a fake.
type Dialer interface {
	Dial(ctx context.Context, ep Endpoint) (Session, error)
}

// Triggers records a plugin's proactive rules. Add starts them disarmed.
type Triggers interface {
	Add(ctx context.Context, tr domain.Trigger) (domain.TriggerID, error)
	Remove(ctx context.Context, id domain.TriggerID) error
}

// Hooks are the rest of orbd. Nil hooks skip that side effect.
type Hooks struct {
	Language    func() string
	SelfImprove func() domain.SelfImprove
	VoiceBusy   func() bool
	Post        func(topic string, body []byte) error
	Apply       func(effective map[domain.PluginID]json.RawMessage)
	Secret      func(name string) (string, error)
	Speak       func(text string)
	Changed     func()
	Triggers    Triggers
	// Trash moves a removed plugin folder. Nil uses the macOS Trash.
	Trash func(dir string) (string, error)
	// Model fills one model-backed view while the Main Agent is idle.
	// A busy error leaves the view pending for the next idle tick.
	Model func(ctx context.Context, prompt string) (domain.ViewNode, error)
}

// Options opens a host under Dir.
type Options struct {
	Log      *slog.Logger
	Interval time.Duration
	Debounce time.Duration
	Dialer   Dialer
	Now      func() time.Time
	Hooks    Hooks
}

// Manager is the plugin host for one data directory.
type Manager struct {
	dir      string
	log      *slog.Logger
	interval time.Duration
	debounce time.Duration
	dialer   Dialer
	now      func() time.Time
	hooks    Hooks
	key      []byte
	host     plugin.Host

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	state    plugin.StateFile
	changes  []domain.Change
	undo     map[domain.ChangeID]undoBody
	running  map[domain.PluginID]*livePlugin
	feed     []domain.FeedItem
	queued   map[domain.PluginID]queuedGen
	hits     map[domain.PluginID][]time.Time
	baseline map[domain.PluginID]string
	pending  map[domain.PluginID]watchStamp
	slots    map[string]string
	replace  bool
	patched  map[domain.PluginID][]domain.PluginPatch
	effect   map[domain.PluginID]json.RawMessage
	skills   []SkillRef
	seq      int
	baseURL  string
	undoing  domain.ChangeID
	broken   map[domain.PluginID]string

	drafts      map[domain.PluginID]*draftState
	watches     map[domain.PluginID]*signalWatch
	samples     []signalSample
	proposalAt  []time.Time
	declined    map[domain.PluginID]string
	askEvidence map[domain.PluginID]string
	// proactiveTasks are the running tasks a trigger or monitor opened.
	proactiveTasks map[string]bool
	judge          Judge
}

// SkillRef is a skill a running plugin contributes.
type SkillRef struct {
	Plugin domain.PluginID
	Name   string
	Dir    string
}

type queuedGen struct {
	N      int
	Dir    string
	Report plugin.Report
}

type watchStamp struct {
	Sig string
	At  time.Time
}

type undoBody struct {
	Kind       domain.ChangeKind   `json:"kind"`
	Plugin     domain.PluginID     `json:"plugin"`
	Settings   json.RawMessage     `json:"settings,omitempty"`
	Generation int                 `json:"generation,omitempty"`
	Previous   int                 `json:"previous,omitempty"`
	Trash      string              `json:"trash,omitempty"`
	Path       string              `json:"path,omitempty"`
	Dev        bool                `json:"dev,omitempty"`
	Enabled    bool                `json:"enabled,omitempty"`
	Source     domain.PluginSource `json:"source,omitempty"`
}

type livePlugin struct {
	dir      string
	manifest plugin.Manifest
	report   plugin.Report
	sessions map[string]Session
	tools    []Tool
	views    []domain.PluginView
	sources  map[string]viewHold
	triggers []domain.TriggerID
	evals    []plugin.Case
	models   []pendingModel
	ctx      context.Context
	cancel   context.CancelFunc
	previous int
	token    string
	gen      int
}

type viewHold struct {
	file   plugin.ViewFile
	path   string
	static bool
}

// Open loads plugins under dir and starts the watcher.
func Open(dir string, opt Options) (*Manager, error) {
	if dir == "" {
		return nil, errors.New("plugin data directory is required")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".archive"), 0o755); err != nil {
		return nil, fmt.Errorf("create plugin directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".drafts"), 0o755); err != nil {
		return nil, fmt.Errorf("create plugin directory: %w", err)
	}
	if opt.Interval <= 0 {
		opt.Interval = time.Second
	}
	if opt.Debounce <= 0 {
		opt.Debounce = 300 * time.Millisecond
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Dialer == nil {
		opt.Dialer = stdioDialer{}
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("plugin signing key: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		dir: dir, log: opt.Log, interval: opt.Interval, debounce: opt.Debounce,
		dialer: opt.Dialer, now: opt.Now, hooks: opt.Hooks, key: key,
		ctx: ctx, cancel: cancel,
		state:       plugin.StateFile{Plugins: map[domain.PluginID]plugin.PluginState{}},
		undo:        map[domain.ChangeID]undoBody{},
		running:     map[domain.PluginID]*livePlugin{},
		queued:      map[domain.PluginID]queuedGen{},
		hits:        map[domain.PluginID][]time.Time{},
		baseline:    map[domain.PluginID]string{},
		pending:     map[domain.PluginID]watchStamp{},
		slots:       map[string]string{},
		broken:      map[domain.PluginID]string{},
		drafts:      map[domain.PluginID]*draftState{},
		watches:     map[domain.PluginID]*signalWatch{},
		declined:    map[domain.PluginID]string{},
		askEvidence: map[domain.PluginID]string{},
	}
	if err := m.load(); err != nil {
		cancel()
		return nil, err
	}
	m.recomputeLocked()
	m.wg.Add(1)
	go m.loop()
	m.emitApply()
	return m, nil
}

// Close stops the watcher and every running plugin.
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.cancel()
	m.wg.Wait()
	m.mu.Lock()
	ids := make([]domain.PluginID, 0, len(m.running))
	for id := range m.running {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	var err error
	for _, id := range ids {
		err = errors.Join(err, m.host.Stop(id))
	}
	return err
}

// SetBaseURL is the loopback origin agents use to reach plugin connectors.
func (m *Manager) SetBaseURL(base string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.baseURL = base
	m.mu.Unlock()
}

func (m *Manager) language() string {
	if m.hooks.Language != nil {
		if lang := m.hooks.Language(); lang != "" {
			return lang
		}
	}
	return "en"
}

func (m *Manager) selfImprove() domain.SelfImprove {
	if m.hooks.SelfImprove == nil {
		return domain.SelfImproveAsk
	}
	mode := m.hooks.SelfImprove()
	if mode == "" {
		return domain.SelfImproveAsk
	}
	return mode
}

func (m *Manager) voiceBusy() bool {
	return m.hooks.VoiceBusy != nil && m.hooks.VoiceBusy()
}

func (m *Manager) touch() {
	if m.hooks.Changed != nil {
		m.hooks.Changed()
	}
}

func (m *Manager) emitApply() {
	if m.hooks.Apply == nil {
		return
	}
	m.mu.Lock()
	effect := make(map[domain.PluginID]json.RawMessage, len(m.effect))
	for id, raw := range m.effect {
		effect[id] = append(json.RawMessage(nil), raw...)
	}
	m.mu.Unlock()
	m.hooks.Apply(effect)
}

// Enabled reports whether a built-in or installed plugin is on.
func (m *Manager) Enabled(id domain.PluginID) bool {
	if m == nil {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabledLocked(id)
}

func (m *Manager) enabledLocked(id domain.PluginID) bool {
	if plugin.IsBuiltIn(id) {
		st, ok := m.state.Plugins[id]
		if !ok {
			return true
		}
		return st.Enabled
	}
	st, ok := m.state.Plugins[id]
	return ok && st.Enabled && m.running[id] != nil
}

// Skills are the skills running plugins contribute.
func (m *Manager) Skills() []SkillRef {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]SkillRef(nil), m.skills...)
}

// Slots are the composed prompt fragments and whether voice.persona replaces the role.
func (m *Manager) Slots() (map[string]string, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]string, len(m.slots))
	for k, v := range m.slots {
		out[k] = v
	}
	return out, m.replace
}

// WidgetCatalog is the blocks of plugins that are on.
func (m *Manager) WidgetCatalog() surface.WidgetCatalog {
	if m == nil {
		return nil
	}
	return widgetCatalog{m: m}
}

// WidgetLines lists widgets that are on, for the writing spec.
func (m *Manager) WidgetLines() []surface.WidgetLine {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var lines []surface.WidgetLine
	for _, id := range m.runningOrder() {
		live := m.running[id]
		for _, block := range live.manifest.Contributes.Blocks {
			lines = append(lines, surface.WidgetLine{Plugin: string(id), Name: block.Name, Title: block.Title})
		}
	}
	return lines
}

type widgetCatalog struct{ m *Manager }

func (c widgetCatalog) Widget(pluginID, name string) (string, json.RawMessage, bool) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	live := c.m.running[domain.PluginID(pluginID)]
	if live == nil {
		return "", nil, false
	}
	for _, block := range live.manifest.Contributes.Blocks {
		if block.Name == name {
			return block.Title, append(json.RawMessage(nil), block.Props...), true
		}
	}
	return "", nil, false
}

// FeedItems are the permission and proposal asks still open.
func (m *Manager) FeedItems() []domain.FeedItem {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.FeedItem(nil), m.feed...)
}

// Evals are the cases of the live generation, kept for the evaluator.
func (m *Manager) Evals(id domain.PluginID) []plugin.Case {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	live := m.running[id]
	if live == nil {
		return nil
	}
	return append([]plugin.Case(nil), live.evals...)
}

// MCPEndpoint is one plugin connector agents can call over HTTP.
type MCPEndpoint struct {
	Name  string
	URL   string
	Token string
}

// MCPEndpoints lists connectors of plugins that are on.
func (m *Manager) MCPEndpoints() []MCPEndpoint {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.baseURL == "" {
		return nil
	}
	var out []MCPEndpoint
	for _, id := range m.runningOrder() {
		live := m.running[id]
		if len(live.sessions) == 0 || live.token == "" {
			continue
		}
		out = append(out, MCPEndpoint{
			Name:  string(id),
			URL:   m.baseURL + "/plugin-mcp/" + string(id),
			Token: live.token,
		})
	}
	return out
}

func (m *Manager) runningOrder() []domain.PluginID {
	var ids []domain.PluginID
	for id, st := range m.state.Plugins {
		if m.running[id] == nil {
			continue
		}
		ids = append(ids, id)
		_ = st
	}
	sortIDs(ids, m.state)
	return ids
}

func sortIDs(ids []domain.PluginID, state plugin.StateFile) {
	sort.Slice(ids, func(i, j int) bool {
		a, b := state.Plugins[ids[i]].InstalledAt, state.Plugins[ids[j]].InstalledAt
		if a.Equal(b) {
			return ids[i] < ids[j]
		}
		return a.Before(b)
	})
}
