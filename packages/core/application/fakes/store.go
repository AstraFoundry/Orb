package fakes

import (
	"context"
	"fmt"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

// Store is an in-memory Store.
type Store struct {
	mu          sync.Mutex
	Settings    application.Settings
	HasSettings bool
	DidOnboard  bool
	SessionRows map[domain.SessionID]domain.Session
	Entries     map[domain.SessionID][]domain.Entry
	Turns       map[domain.TurnID]domain.Turn
	TurnOrder   []domain.TurnID
	FeedRows    map[domain.FeedID]domain.FeedItem
	FeedOrder   []domain.FeedID
	TriggerRows map[domain.TriggerID]domain.Trigger
	SkillRows   map[domain.SkillID]domain.Skill
	FactRows    map[domain.FactID]domain.Fact
	Prefs       map[domain.AgentID]bool
}

func NewStore() *Store {
	return &Store{
		SessionRows: map[domain.SessionID]domain.Session{},
		Entries:     map[domain.SessionID][]domain.Entry{},
		Turns:       map[domain.TurnID]domain.Turn{},
		FeedRows:    map[domain.FeedID]domain.FeedItem{},
		TriggerRows: map[domain.TriggerID]domain.Trigger{},
		SkillRows:   map[domain.SkillID]domain.Skill{},
		FactRows:    map[domain.FactID]domain.Fact{},
		Prefs:       map[domain.AgentID]bool{},
	}
}

func (s *Store) LoadSettings() (application.Settings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.Settings
	out.Suggestions = append([]string(nil), s.Settings.Suggestions...)
	return out, s.HasSettings, nil
}

func (s *Store) SaveSettings(in application.Settings) error {
	s.mu.Lock()
	in.Suggestions = application.NormalizeSuggestions(in.Suggestions)
	s.Settings = in
	s.HasSettings = true
	s.mu.Unlock()
	return nil
}

func (s *Store) Onboarded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.DidOnboard
}

func (s *Store) SetOnboarded() error {
	s.mu.Lock()
	s.DidOnboard = true
	s.mu.Unlock()
	return nil
}

func (s *Store) Sessions() ([]domain.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Session, 0, len(s.SessionRows))
	for _, sess := range s.SessionRows {
		out = append(out, sess)
	}
	return out, nil
}

func (s *Store) SaveSession(sess domain.Session) error {
	s.mu.Lock()
	s.SessionRows[sess.ID] = sess
	s.mu.Unlock()
	return nil
}

func (s *Store) Timeline(id domain.SessionID) ([]domain.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.Entry(nil), s.Entries[id]...), nil
}

func (s *Store) AppendEntry(id domain.SessionID, e domain.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tl := s.Entries[id]
	for i := range tl {
		if tl[i].Seq == e.Seq {
			tl[i] = e
			s.Entries[id] = tl
			return nil
		}
	}
	s.Entries[id] = append(tl, e)
	return nil
}

func (s *Store) Conversation(limit int) ([]domain.Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.TurnOrder
	if limit > 0 && len(ids) > limit {
		ids = ids[len(ids)-limit:]
	}
	out := make([]domain.Turn, 0, len(ids))
	for _, id := range ids {
		if t, ok := s.Turns[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (s *Store) SaveTurn(t domain.Turn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Turns[t.ID]; !ok {
		s.TurnOrder = append(s.TurnOrder, t.ID)
	}
	s.Turns[t.ID] = t
	return nil
}

func (s *Store) Feed() ([]domain.FeedItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.FeedItem
	for i := len(s.FeedOrder) - 1; i >= 0; i-- {
		item := s.FeedRows[s.FeedOrder[i]]
		if item.ResolvedAt.IsZero() {
			out = append(out, item)
		}
	}
	return out, nil
}

func (s *Store) SaveFeedItem(item domain.FeedItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.FeedRows[item.ID]; !ok {
		s.FeedOrder = append(s.FeedOrder, item.ID)
	}
	s.FeedRows[item.ID] = item
	return nil
}

func (s *Store) Triggers() ([]domain.Trigger, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Trigger, 0, len(s.TriggerRows))
	for _, tr := range s.TriggerRows {
		out = append(out, tr)
	}
	return out, nil
}

func (s *Store) SaveTrigger(tr domain.Trigger) error {
	s.mu.Lock()
	s.TriggerRows[tr.ID] = tr
	s.mu.Unlock()
	return nil
}

func (s *Store) DeleteTrigger(id domain.TriggerID) error {
	s.mu.Lock()
	delete(s.TriggerRows, id)
	s.mu.Unlock()
	return nil
}

func (s *Store) Skills() ([]domain.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Skill, 0, len(s.SkillRows))
	for _, sk := range s.SkillRows {
		out = append(out, sk)
	}
	return out, nil
}

func (s *Store) SaveSkill(sk domain.Skill) error {
	s.mu.Lock()
	s.SkillRows[sk.ID] = sk
	s.mu.Unlock()
	return nil
}

func (s *Store) DeleteSkill(id domain.SkillID) error {
	s.mu.Lock()
	delete(s.SkillRows, id)
	s.mu.Unlock()
	return nil
}

func (s *Store) Facts() ([]domain.Fact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Fact, 0, len(s.FactRows))
	for _, f := range s.FactRows {
		out = append(out, f)
	}
	return out, nil
}

func (s *Store) SaveFact(f domain.Fact) error {
	s.mu.Lock()
	s.FactRows[f.ID] = f
	s.mu.Unlock()
	return nil
}

func (s *Store) DeleteFact(id domain.FactID) error {
	s.mu.Lock()
	delete(s.FactRows, id)
	s.mu.Unlock()
	return nil
}

func (s *Store) AgentPrefs() (map[domain.AgentID]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[domain.AgentID]bool{}
	for k, v := range s.Prefs {
		out[k] = v
	}
	return out, nil
}

func (s *Store) SaveAgentPref(id domain.AgentID, on bool) error {
	s.mu.Lock()
	s.Prefs[id] = on
	s.mu.Unlock()
	return nil
}

func (s *Store) Trigger(id domain.TriggerID) (domain.Trigger, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tr, ok := s.TriggerRows[id]
	return tr, ok
}

// SkillsPort is a Skills port.
type SkillsPort struct {
	mu       sync.Mutex
	Loaded   []domain.Skill
	Learned  domain.Skill
	LearnErr error
	RunOut   string
	RunErr   error
	Runs     []RunCall
	Learns   []string
}

type RunCall struct {
	Skill   domain.SkillID
	Command string
	Args    map[string]string
}

func (s *SkillsPort) Learn(ctx context.Context, target string) (domain.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Learns = append(s.Learns, target)
	if s.LearnErr != nil {
		return domain.Skill{}, s.LearnErr
	}
	sk := s.Learned
	if sk.Name == "" {
		sk.Name = target
	}
	sk.Target = target
	sk.Status = domain.SkillReady
	return sk, nil
}

func (s *SkillsPort) Run(ctx context.Context, skill domain.Skill, command string, args map[string]string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Runs = append(s.Runs, RunCall{skill.ID, command, args})
	if s.RunErr != nil {
		return "", s.RunErr
	}
	if s.RunOut == "" {
		return "ok", nil
	}
	return s.RunOut, nil
}

func (s *SkillsPort) Load() ([]domain.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.Skill(nil), s.Loaded...), nil
}

// Borrow is a Borrowing port.
type Borrow struct {
	mu            sync.Mutex
	Items         []domain.Borrowable
	ConnectorRows []domain.Connector
	Err           error
	RemoveErr     error
	Got           []domain.Borrowable
	Removed       []domain.ConnectorID
}

func (b *Borrow) Scan(ctx context.Context) ([]domain.Borrowable, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Err != nil {
		return nil, b.Err
	}
	return append([]domain.Borrowable(nil), b.Items...), nil
}

func (b *Borrow) Borrow(ctx context.Context, items []domain.Borrowable) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Got = append([]domain.Borrowable(nil), items...)
	return b.Err
}

func (b *Borrow) Connectors(ctx context.Context) ([]domain.Connector, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Err != nil {
		return nil, b.Err
	}
	return append([]domain.Connector(nil), b.ConnectorRows...), nil
}

func (b *Borrow) RemoveConnector(ctx context.Context, id domain.ConnectorID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Removed = append(b.Removed, id)
	if b.RemoveErr != nil {
		return b.RemoveErr
	}
	next := make([]domain.Connector, 0, len(b.ConnectorRows))
	found := false
	for _, c := range b.ConnectorRows {
		if c.ID == id {
			found = true
			continue
		}
		next = append(next, c)
	}
	if !found {
		return fmt.Errorf("that connector is gone")
	}
	b.ConnectorRows = next
	return nil
}

// Watch is a Watcher. Set changes the fingerprint returned for a spec.
type Watch struct {
	mu      sync.Mutex
	FP      map[string]string
	Excerpt map[string]string
	Calls   int
	Err     error
}

func NewWatch() *Watch {
	return &Watch{FP: map[string]string{}, Excerpt: map[string]string{}}
}

func (w *Watch) Fingerprint(ctx context.Context, kind domain.TriggerKind, spec string) (string, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Calls++
	if w.Err != nil {
		return "", "", w.Err
	}
	fp := w.FP[spec]
	if fp == "" {
		fp = "fp0"
	}
	return fp, w.Excerpt[spec], nil
}

func (w *Watch) Set(spec, fp, excerpt string) {
	w.mu.Lock()
	w.FP[spec] = fp
	w.Excerpt[spec] = excerpt
	w.mu.Unlock()
}

func (w *Watch) CallCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Calls
}

// Note is a Notifier.
type Note struct {
	mu    sync.Mutex
	Items []domain.FeedItem
}

func (n *Note) Notify(item domain.FeedItem) error {
	n.mu.Lock()
	n.Items = append(n.Items, item)
	n.mu.Unlock()
	return nil
}

func (n *Note) Count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.Items)
}

// World wires one of each fake into Deps.
type World struct {
	Clock   *Clock
	Audio   *Audio
	Hearing *Hearing
	Speech  *Speech
	Brain   *Brain
	Agents  *Agents
	Store   *Store
	Skills  *SkillsPort
	Borrow  *Borrow
	Watch   *Watch
	Note    *Note
}

// NewWorld builds fakes and a fixed clock (Monday 5 Jan 2026, 09:00 UTC).
func NewWorld() *World {
	return &World{
		Clock:   NewClock(time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)),
		Audio:   &Audio{},
		Hearing: &Hearing{},
		Speech:  &Speech{},
		Brain:   &Brain{},
		Agents: NewAgents(domain.Agent{
			ID: "codex", Name: "Codex", Command: []string{"codex-acp"},
		}),
		Store:  NewStore(),
		Skills: &SkillsPort{},
		Borrow: &Borrow{},
		Watch:  NewWatch(),
		Note:   &Note{},
	}
}

func (w *World) Deps() application.Deps {
	return application.Deps{
		Agents: w.Agents, Store: w.Store, Brain: w.Brain, Hearing: w.Hearing,
		Speech: w.Speech, Audio: w.Audio, Skills: w.Skills, Borrowing: w.Borrow,
		Watcher: w.Watch, Notifier: w.Note, Clock: w.Clock,
	}
}
