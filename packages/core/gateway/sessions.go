package gateway

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

type SessionRole string

const (
	Coordinator SessionRole = "coordinator"
	Project     SessionRole = "project"
)

// SessionBinding keeps a stable Orb ID distinct from the adapter's native ID.
// Only bindings created or adopted by Orb are eligible for continuation.
type SessionBinding struct {
	SessionInfo
	AgentID string
	Owner   string
	Role    SessionRole
	// BranchID scopes a project session to the branch that opened it.
	BranchID string `json:",omitempty"`
	// Model is pinned when an explicit selection is confirmed by the agent.
	Model string `json:",omitempty"`
	// Archived project bindings remain in history and cannot be resumed.
	Archived bool
	// PromptTurns counts accepted coordinator rounds. Zero means the next
	// accepted round still receives the standing instruction prefix, including
	// sessions restored from before the count was recorded. Adapters that do
	// not refresh instructions leave it at zero.
	PromptTurns int
}

// SessionStore persists bindings by Orb ID. SaveSession must atomically upsert
// one binding. A nil store creates an in-memory registry for tests.
type SessionStore interface {
	LoadSessions(context.Context) ([]SessionBinding, error)
	SaveSession(context.Context, SessionBinding) error
}

// SessionRegistry ports qwen-audio-agent's ACP session-registry.mjs. Orb keys
// bindings by agent as well as owner and shares the registry across adapters.
type SessionRegistry struct {
	mu       sync.RWMutex
	store    SessionStore
	bindings map[string]SessionBinding
}

func NewSessionRegistry(ctx context.Context, store SessionStore) (*SessionRegistry, error) {
	r := &SessionRegistry{store: store, bindings: make(map[string]SessionBinding)}
	if store == nil {
		return r, nil
	}
	bindings, err := store.LoadSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("load agent sessions: %w", err)
	}
	for _, binding := range bindings {
		if err := r.validate(binding); err != nil {
			return nil, fmt.Errorf("restore agent session: %w", err)
		}
		r.bindings[binding.ID] = binding
	}
	return r, nil
}

func (r *SessionRegistry) Save(ctx context.Context, binding SessionBinding) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validate(binding); err != nil {
		return err
	}
	if r.store != nil {
		if err := r.store.SaveSession(ctx, binding); err != nil {
			return fmt.Errorf("save agent session: %w", err)
		}
	}
	r.bindings[binding.ID] = binding
	return nil
}

func (r *SessionRegistry) validate(b SessionBinding) error {
	if b.ID == "" || b.AgentID == "" || b.RemoteID == "" || (b.Role != Coordinator && b.Role != Project) {
		return fmt.Errorf("invalid agent session binding: %w", ErrSession)
	}
	if (b.WorktreePath == "") != (b.WorktreeBranch == "") ||
		(b.WorktreePath != "" && (b.Role != Project || b.Cwd != b.WorktreePath)) ||
		((b.Archived || b.BranchID != "") && b.Role != Project) || (b.Model != "" && b.BranchID == "") {
		return fmt.Errorf("invalid agent project session metadata: %w", ErrSession)
	}
	for _, other := range r.bindings {
		if other.ID == b.ID {
			if other.Owner != b.Owner || other.AgentID != b.AgentID || other.RemoteID != b.RemoteID || other.Role != b.Role || other.Cwd != b.Cwd ||
				other.BranchID != b.BranchID || other.Model != b.Model || other.WorktreePath != b.WorktreePath ||
				other.WorktreeBranch != b.WorktreeBranch || (other.Archived && !b.Archived) {
				return fmt.Errorf("agent session binding cannot be reassigned: %w", ErrSession)
			}
		} else if other.AgentID == b.AgentID && (other.RemoteID == b.RemoteID ||
			(b.Role == Coordinator && other.Role == Coordinator && other.Owner == b.Owner)) {
			return fmt.Errorf("agent session already has a binding: %w", ErrSession)
		}
	}
	return nil
}

func (r *SessionRegistry) Get(agentID, owner, sessionID string) (SessionBinding, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.bindings[sessionID]
	if !ok || b.AgentID != agentID || b.Owner != owner {
		return SessionBinding{}, false
	}
	return b, true
}

func (r *SessionRegistry) Coordinator(agentID, owner string) (SessionBinding, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, binding := range r.bindings {
		if binding.AgentID == agentID && binding.Owner == owner && binding.Role == Coordinator {
			return binding, true
		}
	}
	return SessionBinding{}, false
}

// Sessions returns the known bindings for a single agent. Callers displaying
// owner-scoped data must filter by owner before presenting results.
func (r *SessionRegistry) Sessions(agentID string) []SessionBinding {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var bindings []SessionBinding
	for _, b := range r.bindings {
		if b.AgentID == agentID {
			bindings = append(bindings, b)
		}
	}
	slices.SortFunc(bindings, func(a, b SessionBinding) int { return strings.Compare(a.ID, b.ID) })
	sort.SliceStable(bindings, func(i, j int) bool { return bindings[i].UpdatedAt.After(bindings[j].UpdatedAt) })
	return bindings
}
