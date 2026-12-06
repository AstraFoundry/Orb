// Package native implements Qwen Serve's REST/SSE surface. It ports the
// managed-session path of Qwen-Live-Harness's adaptor/qwen-code-adaptor.ts.
// The daemon owns session history; Orb correlates only its own prompt IDs.
package native

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/gateway/internal/transport"
)

const requestTimeout = 15 * time.Second

var requiredFeatures = []string{
	"session_create", "session_prompt", "session_events", "session_cancel",
	"session_permission_vote", "session_mid_turn_message_mutation",
}

type Config struct {
	ID, Name, BaseURL, DefaultCwd string
	HTTP                          *http.Client
	Headers                       transport.Headers
	Sessions                      *gateway.SessionRegistry
}

type Qwen struct {
	cfg      Config
	base     string
	http     transport.Client
	sessions *gateway.SessionRegistry
	events   gateway.Events
	mu       sync.Mutex
	desc     gateway.Descriptor
	caps     capabilities
	active   map[string]*turn
	clients  map[string]string
	closed   bool
}

type capabilities struct {
	Features              []string
	Version, WorkspaceCwd string
}

func (c capabilities) has(name string) bool { return slices.Contains(c.Features, name) }

type turn struct {
	event              gateway.Event
	remoteID, clientID string
	receipt            promptReceipt
	cancel             context.CancelFunc
	cancelMu           sync.Mutex
	cancelled          bool
	permissions        map[string][]gateway.Option
}

var _ gateway.Port = (*Qwen)(nil)

func New(cfg Config) (*Qwen, error) {
	base, err := transport.URL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if base.RawQuery != "" {
		return nil, errors.New("the Qwen Serve base URL cannot contain a query")
	}
	if cfg.ID == "" {
		cfg.ID = "qwen-serve"
	}
	if cfg.Name == "" {
		cfg.Name = "Qwen Serve"
	}
	if cfg.Sessions == nil {
		cfg.Sessions, _ = gateway.NewSessionRegistry(context.Background(), nil)
	}
	return &Qwen{cfg: cfg, base: strings.TrimRight(base.String(), "/"),
		http: transport.Client{HTTP: cfg.HTTP, Headers: cfg.Headers}, sessions: cfg.Sessions,
		active: make(map[string]*turn), clients: make(map[string]string),
		desc: gateway.Descriptor{ID: cfg.ID, Name: cfg.Name, Protocol: gateway.Native, Availability: gateway.Probing}}, nil
}

func (q *Qwen) Describe() gateway.Descriptor {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.desc
}

func (q *Qwen) Start(ctx context.Context) error {
	q.mu.Lock()
	state, closed := q.desc.Availability, q.closed
	q.mu.Unlock()
	if closed {
		return gateway.ErrClosed
	}
	if state == gateway.Ready {
		return nil
	}
	return q.probe(ctx)
}

func (q *Qwen) Health(ctx context.Context) gateway.Descriptor {
	_ = q.probe(ctx)
	return q.Describe()
}

func (q *Qwen) probe(ctx context.Context) error {
	var caps capabilities
	err := q.call(ctx, http.MethodGet, "/capabilities", "", nil, &caps)
	if err == nil {
		for _, required := range requiredFeatures {
			if !caps.has(required) {
				err = fmt.Errorf("Qwen Serve does not advertise %s: %w", required, gateway.ErrUnsupported)
				break
			}
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return gateway.ErrClosed
	}
	q.desc.ProbedAt = time.Now()
	switch {
	case err == nil:
		q.caps = caps
		q.desc.Version = caps.Version
		q.desc.Availability, q.desc.Problem = gateway.Ready, ""
		q.desc.Capabilities = gateway.Capabilities{ListSessions: true, WorkUpdates: true, Images: caps.has("session_attachments"),
			ResumeSession: caps.has("session_resume") || caps.has("unstable_session_resume"), LoadSession: caps.has("session_load")}
	case errors.Is(err, transport.StatusError(401)) || errors.Is(err, transport.StatusError(403)):
		q.desc.Availability, q.desc.Problem = gateway.NeedsAuth, "Qwen Serve requires authentication."
	default:
		q.desc.Availability, q.desc.Problem = gateway.Broken, "Qwen Serve is unavailable or does not support the required session operations."
	}
	return err
}

func (q *Qwen) Submit(ctx context.Context, work gateway.Work) (out gateway.Outcome, err error) {
	if err := q.Start(ctx); err != nil {
		return out, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	id := work.SessionID
	if id == "" {
		id = rand.Text()
	}
	run := &turn{event: gateway.Event{Agent: q.cfg.ID, TaskID: work.TaskID, SessionID: id}, cancel: cancel,
		permissions: make(map[string][]gateway.Option)}
	q.mu.Lock()
	if q.closed || q.active[id] != nil {
		err := gateway.ErrBusy
		if q.closed {
			err = gateway.ErrClosed
		}
		q.mu.Unlock()
		return out, err
	}
	q.active[id] = run
	caps, clientID := q.caps, q.clients[id]
	q.mu.Unlock()
	defer func() {
		if ctx.Err() != nil {
			_ = q.cancelPrompt(context.WithoutCancel(ctx), run)
			err = ctx.Err()
		}
		q.mu.Lock()
		delete(q.active, id)
		q.mu.Unlock()
		kind := gateway.EvTurnEnded
		if err != nil {
			kind = gateway.EvFailed
		}
		q.publish(run, gateway.Event{Kind: kind})
	}()
	binding, identity, err := q.bind(ctx, work, id, clientID, caps)
	if err != nil {
		return out, err
	}
	q.mu.Lock()
	run.remoteID, run.clientID = binding.RemoteID, identity
	q.clients[id] = identity
	q.mu.Unlock()
	prompt, err := q.promptBlocks(ctx, run, work, caps)
	if err != nil {
		return out, err
	}
	var receipt promptReceipt
	// Only the accepted prompt ID may advance this turn. The cursor is
	// captured by the daemon at admission, before it emits that turn.
	if err := q.call(ctx, http.MethodPost, sessionPath(binding.RemoteID, "/prompt"), identity, map[string]any{"prompt": prompt}, &receipt); err != nil {
		return out, err
	}
	if receipt.PromptID == "" {
		return out, errors.New("Qwen Serve did not return a prompt receipt")
	}
	q.mu.Lock()
	run.receipt = receipt
	q.mu.Unlock()
	q.publish(run, gateway.Event{Kind: gateway.EvSession})
	out, err = q.await(ctx, run, receipt)
	if err == nil {
		binding.UpdatedAt = time.Now()
		err = q.sessions.Save(context.WithoutCancel(ctx), binding)
	}
	return out, err
}

type openedSession struct {
	SessionID, ClientID, WorkspaceCwd string
	HasActivePrompt                   bool
}

func (q *Qwen) bind(ctx context.Context, work gateway.Work, id, clientID string, caps capabilities) (gateway.SessionBinding, string, error) {
	binding, known := q.sessions.Get(q.cfg.ID, work.Owner, id)
	path := "/session"
	params := map[string]any{"sessionScope": "thread", "sourceType": "orb"}
	cwd := work.Cwd
	if work.SessionID != "" {
		if !known || (cwd != "" && cwd != binding.Cwd) {
			return binding, "", gateway.ErrSession
		}
		if clientID != "" {
			return binding, clientID, nil
		}
		switch {
		case caps.has("session_resume") || caps.has("unstable_session_resume"):
			path = sessionPath(binding.RemoteID, "/resume")
		case caps.has("session_load"):
			path = sessionPath(binding.RemoteID, "/load")
		default:
			return binding, "", gateway.ErrUnsupported
		}
		cwd = binding.Cwd
	}
	if cwd == "" {
		cwd = q.cfg.DefaultCwd
	}
	if cwd == "" {
		cwd = caps.WorkspaceCwd
	}
	if cwd != "" {
		params["cwd"] = cwd
	}
	var opened openedSession
	if err := q.call(ctx, http.MethodPost, path, "", params, &opened); err != nil {
		return binding, "", err
	}
	if opened.SessionID == "" || (known && opened.SessionID != binding.RemoteID) {
		return binding, "", gateway.ErrSession
	}
	if opened.HasActivePrompt {
		return binding, "", gateway.ErrBusy
	}
	if !known {
		if opened.WorkspaceCwd != "" {
			cwd = opened.WorkspaceCwd
		}
		binding = gateway.SessionBinding{AgentID: q.cfg.ID, Owner: work.Owner, Role: gateway.Project,
			SessionInfo: gateway.SessionInfo{ID: id, RemoteID: opened.SessionID, Cwd: cwd, UpdatedAt: time.Now()}}
		if err := q.sessions.Save(ctx, binding); err != nil {
			return binding, "", err
		}
	}
	return binding, opened.ClientID, nil
}

func (q *Qwen) Update(ctx context.Context, id, instruction string) error {
	run, err := q.running(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(instruction) == "" {
		return errors.New("an instruction is required")
	}
	var out struct{ Accepted bool }
	err = q.call(ctx, http.MethodPost, sessionPath(run.remoteID, "/mid-turn-message"), run.clientID, map[string]string{"message": instruction}, &out)
	if err == nil && !out.Accepted {
		return gateway.ErrBusy
	}
	return err
}

func (q *Qwen) Cancel(ctx context.Context, id string) error {
	run, err := q.running(id)
	if err != nil {
		return err
	}
	return q.cancelPrompt(ctx, run)
}

func (q *Qwen) cancelPrompt(ctx context.Context, run *turn) error {
	run.cancelMu.Lock()
	defer run.cancelMu.Unlock()
	q.mu.Lock()
	receipt, caps := run.receipt, q.caps
	q.mu.Unlock()
	if run.cancelled || receipt.PromptID == "" {
		return nil
	}
	var err error
	if caps.has("session_pending_prompt_mutation") {
		var outcome struct{ Removed bool }
		err = q.call(ctx, http.MethodDelete, sessionPath(run.remoteID, "/pending-prompts/"+url.PathEscape(receipt.PromptID)), run.clientID, nil, &outcome)
		if err == nil && !outcome.Removed {
			return gateway.ErrSession
		}
	} else {
		err = q.call(ctx, http.MethodPost, sessionPath(run.remoteID, "/cancel"), run.clientID, nil, nil)
	}
	run.cancelled = err == nil
	return err
}

func (q *Qwen) RespondAuthorization(ctx context.Context, id, requestID, optionID string) error {
	run, err := q.running(id)
	if err != nil {
		return err
	}
	q.mu.Lock()
	options, known := run.permissions[requestID]
	q.mu.Unlock()
	if !known {
		return gateway.ErrSession
	}
	outcome := map[string]string{"outcome": "cancelled"}
	if optionID != "" {
		allowed := slices.ContainsFunc(options, func(o gateway.Option) bool {
			return o.ID == optionID && (o.Kind == "allow_once" || o.Kind == "reject_once")
		})
		if !allowed {
			return gateway.ErrUnsupported
		}
		outcome["outcome"], outcome["optionId"] = "selected", optionID
	}
	return q.call(ctx, http.MethodPost, sessionPath(run.remoteID, "/permission/"+url.PathEscape(requestID)),
		run.clientID, map[string]any{"outcome": outcome}, nil)
}

func (q *Qwen) RespondInput(context.Context, string, string, string) error {
	return gateway.ErrUnsupported
}

func (q *Qwen) Sessions(ctx context.Context) ([]gateway.SessionInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []gateway.SessionInfo
	for _, entry := range q.sessions.Sessions(q.cfg.ID) {
		result = append(result, entry.SessionInfo)
	}
	return result, nil
}

func (q *Qwen) Subscribe(fn func(gateway.Event)) func() { return q.events.Subscribe(fn) }

func (q *Qwen) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for _, run := range q.active {
		run.cancel()
	}
	return nil
}

func (q *Qwen) running(id string) (*turn, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	run := q.active[id]
	if run == nil || run.receipt.PromptID == "" {
		return nil, gateway.ErrSession
	}
	return run, nil
}

func (q *Qwen) publish(run *turn, event gateway.Event) {
	event.Agent, event.TaskID, event.SessionID = run.event.Agent, run.event.TaskID, run.event.SessionID
	q.events.Publish(event)
}

func (q *Qwen) call(ctx context.Context, method, path, clientID string, payload, result any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return q.http.JSON(ctx, method, q.base+path, clientHeaders(clientID), payload, result)
}

func sessionPath(id, suffix string) string { return "/session/" + url.PathEscape(id) + suffix }

func clientHeaders(id string) http.Header {
	h := make(http.Header)
	if id != "" {
		h.Set("X-Qwen-Client-Id", id)
	}
	return h
}
