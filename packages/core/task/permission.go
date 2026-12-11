package task

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"

	"orb.local/core/gateway"
)

// ErrCeiling indicates that a permission decision exceeds the configured ceiling.
var ErrCeiling = errors.New("permission grant exceeds policy ceiling")

type request struct {
	id        string
	dst       target
	event     gateway.Event
	answering bool
}

func grantRank(g Grant) int {
	switch g {
	case GrantReject:
		return 1
	case GrantOnce:
		return 2
	case GrantTask:
		return 3
	case GrantAlways:
		return 4
	default:
		return 0
	}
}

func (m *Runtime) allowsGrant(g Grant) bool {
	rank := grantRank(g)
	return rank > 0 && (m.cfg.PermissionCeiling == "" || rank <= grantRank(m.cfg.PermissionCeiling))
}

// One-shot adapter options implement both grant scopes. The bookkeeping
// follows qwen-audio-agent's task/permission-policy.mjs.
func (m *Runtime) enqueueRequest(id ID, dst target, event gateway.Event) {
	m.mu.Lock()
	t, err := m.activeLocked(id)
	if err != nil || !t.targets[dst] || event.RequestID == "" {
		m.mu.Unlock()
		return
	}
	for _, ask := range t.asks {
		if ask.dst == dst && ask.event.RequestID == event.RequestID {
			m.mu.Unlock()
			return
		}
	}
	req := &request{id: rand.Text()[:12], dst: dst, event: event}
	t.asks = append(t.asks, req)
	auto := event.Kind == gateway.EvPermission && option(event.Options, "allow_once") != "" &&
		(m.taskGrantActive(t) || m.sessionGrant(t))
	if auto {
		req.answering = true
	}
	t.refreshRequests()
	snapshot := m.checkpointLocked(t)
	m.mu.Unlock()
	if auto {
		go m.autoApprove(id, req)
	} else {
		m.emit(Event{Task: snapshot, Kind: string(event.Kind), SessionID: dst.session})
	}
}

func (m *Runtime) RespondPermission(ctx context.Context, id ID, permissionID string, grant Grant) error {
	kind := "allow_once"
	switch grant {
	case GrantOnce, GrantTask, GrantAlways:
	case GrantReject:
		kind = "reject_once"
	default:
		return errors.New("invalid permission decision")
	}
	if !m.allowsGrant(grant) {
		return ErrCeiling
	}
	m.mu.Lock()
	t, req, err := m.findRequestLocked(id, permissionID, gateway.EvPermission)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	selected := option(req.event.Options, kind)
	if selected == "" && grant == GrantReject {
		// An empty option declines this invocation without installing a backend rule.
		selected = ""
	} else if selected == "" {
		m.mu.Unlock()
		return gateway.ErrUnsupported
	}
	req.answering = true
	rollback := m.applyGrant(t, grant)
	m.mu.Unlock()

	err = m.sendPermission(ctx, req, selected)
	m.mu.Lock()
	if err != nil {
		rollback()
	} else {
		m.pruneGrants()
	}

	snapshot := m.finishRequestLocked(t, req, err)
	m.mu.Unlock()
	event := Event{Task: snapshot, Kind: "permission", SessionID: req.dst.session}
	if err == nil {
		event.Grant, event.ResolvedPermissionID = grant, req.id
	}
	m.emit(event)
	if err == nil && (grant == GrantTask || grant == GrantAlways) {
		m.flushApprovals(scope{snapshot.Owner, snapshot.ConversationID})
	}
	return err
}

// Apply before responding because the agent may immediately ask again.
// Rollback is conditional so a failed vote cannot undo a newer decision.
func (m *Runtime) applyGrant(t *runtimeTask, grant Grant) func() {
	if grant == GrantOnce {
		return func() {}
	}
	m.decisionVersion++
	version := m.decisionVersion
	previousAllowed, previousAllowedAt, previousVersion := t.allowed, t.allowedAt, t.approvalVersion
	var issued time.Time
	if grant != GrantReject {
		issued = m.cfg.Now()
	}
	t.allowed, t.allowedAt, t.approvalVersion = grant != GrantReject, issued, version
	key := scope{t.Owner, t.ConversationID}
	oldSession, existed := m.grants[key]
	if grant != GrantTask {
		m.grants[key] = sessionApproval{at: issued, version: version}
	}
	return func() {
		if t.approvalVersion == version && !t.State.Terminal() && t.State != Cancelling {
			t.allowed, t.allowedAt, t.approvalVersion = previousAllowed, previousAllowedAt, previousVersion
		}
		if grant != GrantTask && m.grants[key].version == version {
			if existed {
				m.grants[key] = oldSession
			} else {
				delete(m.grants, key)
			}
		}
	}
}

// EndConversation expires grants scoped to the disconnected frontend.
func (m *Runtime) EndConversation(owner, conversationID string) {
	m.mu.Lock()
	delete(m.grants, scope{owner, conversationID})
	m.mu.Unlock()
}

func (m *Runtime) taskGrantActive(t *runtimeTask) bool {
	return t.allowed && m.allowsGrant(GrantTask) &&
		(m.cfg.TaskGrantTTL <= 0 || m.cfg.Now().Sub(t.allowedAt) < m.cfg.TaskGrantTTL)
}

func (m *Runtime) sessionGrant(t *runtimeTask) bool {
	if !m.allowsGrant(GrantAlways) {
		return false
	}
	issued := m.grants[scope{t.Owner, t.ConversationID}].at
	return !issued.IsZero() && m.cfg.Now().Sub(issued) < 6*time.Hour
}

func (m *Runtime) pruneGrants() {
	now := m.cfg.Now()
	var oldest scope
	var timestamp time.Time
	for key, approval := range m.grants {
		issued := approval.at
		if now.Sub(issued) >= 6*time.Hour {
			delete(m.grants, key)
		} else if timestamp.IsZero() || issued.Before(timestamp) {
			oldest, timestamp = key, issued
		}
	}
	if len(m.grants) > 500 {
		delete(m.grants, oldest)
	}
}

func (m *Runtime) flushApprovals(key scope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.tasks {
		if t.Owner != key.owner || t.ConversationID != key.conversation || (!m.taskGrantActive(t) && !m.sessionGrant(t)) {
			continue
		}
		for _, req := range t.asks {
			if req.event.Kind == gateway.EvPermission && !req.answering && option(req.event.Options, "allow_once") != "" {
				req.answering = true
				go m.autoApprove(id, req)
			}
		}
	}
}

func (m *Runtime) autoApprove(id ID, req *request) {
	m.mu.Lock()
	t, err := m.activeLocked(id)
	if err != nil || !slices.Contains(t.asks, req) {
		m.mu.Unlock()
		return
	}
	if !m.taskGrantActive(t) && !m.sessionGrant(t) {
		snapshot := m.finishRequestLocked(t, req, ErrRequest)
		m.mu.Unlock()
		m.emit(Event{Task: snapshot, Kind: "permission", SessionID: req.dst.session})
		return
	}
	m.mu.Unlock()
	err = m.sendPermission(m.ctx, req, option(req.event.Options, "allow_once"))
	m.mu.Lock()
	snapshot := m.finishRequestLocked(t, req, err)
	m.mu.Unlock()
	event := Event{Task: snapshot, Kind: "permission", SessionID: req.dst.session}
	if err == nil {
		event.Grant, event.ResolvedPermissionID = GrantTask, req.id
	}
	m.emit(event)
}

func (m *Runtime) sendPermission(ctx context.Context, req *request, selected string) error {
	port, ok := m.port(req.dst.agent)
	if !ok {
		return gateway.ErrSession
	}
	return port.RespondAuthorization(ctx, req.dst.session, req.event.RequestID, selected)
}

func (m *Runtime) RespondInput(ctx context.Context, id ID, inputID, answer string) error {
	if strings.TrimSpace(answer) == "" {
		return errors.New("an answer is required")
	}
	m.mu.Lock()
	t, req, err := m.findRequestLocked(id, inputID, gateway.EvInput)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	req.answering = true
	m.mu.Unlock()
	port, ok := m.port(req.dst.agent)
	err = gateway.ErrSession
	if ok {
		err = port.RespondInput(ctx, req.dst.session, req.event.RequestID, answer)
	}
	m.mu.Lock()
	snapshot := m.finishRequestLocked(t, req, err)
	m.mu.Unlock()
	m.emit(Event{Task: snapshot, Kind: "input", SessionID: req.dst.session})
	return err
}

func (m *Runtime) findRequestLocked(id ID, requestID string, kind gateway.EventKind) (*runtimeTask, *request, error) {
	t, err := m.activeLocked(id)
	if err != nil {
		return nil, nil, err
	}
	for _, req := range t.asks {
		if req.id == requestID && req.event.Kind == kind && !req.answering {
			return t, req, nil
		}
	}
	return nil, nil, ErrRequest
}

func (m *Runtime) finishRequestLocked(t *runtimeTask, req *request, err error) Task {
	if err == nil {
		t.asks = slices.DeleteFunc(t.asks, func(other *request) bool { return req == other })
	} else {
		req.answering = false
	}
	t.refreshRequests()
	return m.checkpointLocked(t)
}

func (t *runtimeTask) removeRequests(dst target, id string) {
	t.asks = slices.DeleteFunc(t.asks, func(req *request) bool {
		return req.dst == dst && (id == "" || req.event.RequestID == id)
	})
	t.refreshRequests()
}

func (t *runtimeTask) refreshRequests() {
	t.Permission, t.Input = nil, nil
	for _, req := range t.asks {
		if req.answering {
			continue
		}
		event := req.event
		switch {
		case event.Kind == gateway.EvPermission && t.Permission == nil:
			t.Permission = &Permission{ID: req.id, SessionID: req.dst.session, Title: gateway.SafeDetail(event.ToolTitle, 160),
				Detail: gateway.SafeDetail(event.Text, 500), Kind: event.ToolKind, Agent: req.dst.agent, At: event.At}
		case event.Kind == gateway.EvInput && t.Input == nil:
			t.Input = &InputRequest{ID: req.id, SessionID: req.dst.session, Question: gateway.SafeDetail(event.Text, 500), At: event.At}
			for _, choice := range event.Options {
				t.Input.Options = append(t.Input.Options, gateway.SafeDetail(choice.Name, 100))
			}
		}
	}
}

func option(options []gateway.Option, kind string) string {
	for _, candidate := range options {
		if candidate.Kind == kind {
			return candidate.ID
		}
	}
	return ""
}
