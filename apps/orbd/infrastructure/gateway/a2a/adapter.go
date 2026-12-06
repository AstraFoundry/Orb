// Package a2a ports qwen-audio-agent's backend/adapters/a2a/backend-adapter.mjs
// to the JSON-RPC binding. Server-issued contexts persist separately from
// remote task IDs. Interrupted tasks continue through the same remote task.
package a2a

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

type Config struct {
	ID, Name, CardURL string
	HTTP              *http.Client
	Headers           transport.Headers
	Sessions          *gateway.SessionRegistry
	PollInterval      time.Duration
}

type Adapter struct {
	cfg      Config
	http     transport.Client
	cardURL  string
	sessions *gateway.SessionRegistry
	events   gateway.Events
	mu       sync.Mutex
	desc     gateway.Descriptor
	wire     binding
	active   map[string]*turn
	closed   bool
}

type turn struct {
	event     gateway.Event
	wire      binding
	cancel    context.CancelFunc
	remoteID  string
	requestID string
	answer    chan string
	cancelMu  sync.Mutex
	cancelled bool
}

var _ gateway.Port = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	card, err := transport.URL(cfg.CardURL)
	if err != nil {
		return nil, err
	}
	if card.Path == "" || card.Path == "/" {
		card = card.JoinPath(".well-known", "agent-card.json")
	}
	if cfg.ID == "" {
		return nil, errors.New("A2A agent ID is required")
	}
	if cfg.Name == "" {
		cfg.Name = cfg.ID
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.Sessions == nil {
		cfg.Sessions, _ = gateway.NewSessionRegistry(context.Background(), nil)
	}
	return &Adapter{cfg: cfg, http: transport.Client{HTTP: cfg.HTTP, Headers: cfg.Headers},
		cardURL: card.String(), sessions: cfg.Sessions, active: make(map[string]*turn),
		desc: gateway.Descriptor{ID: cfg.ID, Name: cfg.Name, Protocol: gateway.A2A, Availability: gateway.Probing}}, nil
}

func (a *Adapter) Describe() gateway.Descriptor {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.desc
}

func (a *Adapter) Start(ctx context.Context) error {
	a.mu.Lock()
	ready, closed := a.wire.endpoint != "", a.closed
	a.mu.Unlock()
	if closed {
		return gateway.ErrClosed
	}
	if ready {
		return nil
	}
	return a.probe(ctx)
}

func (a *Adapter) Health(ctx context.Context) gateway.Descriptor {
	_ = a.probe(ctx)
	return a.Describe()
}

func (a *Adapter) probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var card agentCard
	err := a.http.JSON(ctx, http.MethodGet, a.cardURL, nil, nil, &card)
	if errors.Is(err, transport.StatusError(http.StatusNotFound)) {
		if cardURL, _ := url.Parse(a.cardURL); strings.HasSuffix(cardURL.Path, "/.well-known/agent-card.json") {
			cardURL.Path = strings.TrimSuffix(cardURL.Path, "agent-card.json") + "agent.json"
			err = a.http.JSON(ctx, http.MethodGet, cardURL.String(), nil, nil, &card)
		}
	}
	var wire binding
	if err == nil {
		wire, err = card.selectBinding(a.cardURL)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return gateway.ErrClosed
	}
	a.desc.ProbedAt = time.Now()
	switch {
	case err == nil:
		a.wire = wire
		if card.Name != "" {
			a.desc.Name = card.Name
		}
		a.desc.Version = card.Version
		a.desc.Availability, a.desc.Problem = gateway.Ready, ""
		// A2A has task-state input, not a steering update. qwen-audio-agent's
		// A2A adapter does not advertise workUpdates.
		a.desc.Capabilities = gateway.Capabilities{ResumeSession: true, ListSessions: true,
			Images: slices.ContainsFunc(card.DefaultInputModes, func(mode string) bool { return strings.HasPrefix(mode, "image/") })}
	case errors.Is(err, transport.StatusError(401)) || errors.Is(err, transport.StatusError(403)):
		a.desc.Availability, a.desc.Problem = gateway.NeedsAuth, "The A2A agent requires authentication."
	default:
		a.desc.Availability, a.desc.Problem = gateway.Broken, "The A2A agent could not be reached or does not offer JSON-RPC."
	}
	return err
}

func (a *Adapter) Submit(ctx context.Context, work gateway.Work) (out gateway.Outcome, err error) {
	if err := a.Start(ctx); err != nil {
		return out, err
	}
	sessionID := work.SessionID
	if sessionID == "" {
		sessionID = rand.Text()
	}
	known, exists := a.sessions.Get(a.cfg.ID, work.Owner, sessionID)
	if work.SessionID != "" && !exists {
		return out, gateway.ErrSession
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	run := &turn{event: gateway.Event{Agent: a.cfg.ID, TaskID: work.TaskID, SessionID: sessionID}, cancel: cancel}
	a.mu.Lock()
	if a.closed || a.active[sessionID] != nil {
		err := gateway.ErrBusy
		if a.closed {
			err = gateway.ErrClosed
		}
		a.mu.Unlock()
		return out, err
	}
	run.wire = a.wire
	a.active[sessionID] = run
	a.mu.Unlock()
	a.publish(run, gateway.Event{Kind: gateway.EvSession})
	defer func() {
		if ctx.Err() != nil {
			cancelCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = a.cancelRemote(cancelCtx, run)
			release()
			err = ctx.Err()
		}
		a.mu.Lock()
		delete(a.active, sessionID)
		a.mu.Unlock()
		kind := gateway.EvTurnEnded
		if err != nil {
			kind = gateway.EvFailed
		}
		a.publish(run, gateway.Event{Kind: kind})
	}()

	job := remoteTask{ContextID: known.RemoteID}
	msg := run.wire.message(gateway.Instruction(work), job.ContextID, "", work.Images)
	for {
		reply, sendErr := a.send(ctx, run, msg, &job)
		if sendErr != nil {
			return out, sendErr
		}
		if reply != nil {
			if err := a.remember(ctx, run, work, reply.ContextID); err != nil {
				return out, err
			}
			return gateway.Outcome{SessionID: sessionID, StopReason: "end_turn", Text: partsText(reply.Parts), Artifacts: partsRefs(reply.Parts)}, nil
		}
		if err := a.remember(ctx, run, work, job.ContextID); err != nil {
			return out, err
		}
		switch state(job.Status.State) {
		case "completed":
			return job.outcome(sessionID), nil
		case "canceled", "cancelled":
			return gateway.Outcome{SessionID: sessionID, StopReason: "cancelled"}, nil
		case "auth_required":
			return out, errors.New("the A2A agent requires external authorization")
		case "input_required":
			answer, err := a.waitForInput(ctx, run, job)
			if err != nil {
				return out, err
			}
			msg = run.wire.message(answer, job.ContextID, job.ID, nil)
			job.Status = status{}
			continue
		default:
			return out, errors.New("the A2A agent did not complete the task")
		}
	}
}

func (a *Adapter) remember(ctx context.Context, run *turn, work gateway.Work, remote string) error {
	if remote == "" {
		return nil
	}
	return a.sessions.Save(ctx, gateway.SessionBinding{
		SessionInfo: gateway.SessionInfo{ID: run.event.SessionID, RemoteID: remote, Cwd: work.Cwd, UpdatedAt: time.Now()},
		AgentID:     a.cfg.ID, Owner: work.Owner, Role: gateway.Project,
	})
}

func (a *Adapter) waitForInput(ctx context.Context, run *turn, job remoteTask) (string, error) {
	requestID, answer := rand.Text(), make(chan string, 1)
	a.mu.Lock()
	run.requestID, run.answer = requestID, answer
	a.mu.Unlock()
	question := partsText(job.Status.Message.Parts)
	if question == "" {
		question = "The agent needs more information to continue."
	}
	a.publish(run, gateway.Event{Kind: gateway.EvInput, RequestID: requestID, Text: question})
	select {
	case text := <-answer:
		a.publish(run, gateway.Event{Kind: gateway.EvInputResolved, RequestID: requestID})
		return text, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (a *Adapter) Update(context.Context, string, string) error {
	return gateway.ErrUnsupported
}

func (a *Adapter) RespondInput(ctx context.Context, id, requestID, answer string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(answer) == "" {
		return errors.New("an answer is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	run := a.active[id]
	if run == nil {
		return gateway.ErrSession
	}
	if run.answer == nil || (requestID != "" && requestID != run.requestID) {
		return gateway.ErrUnsupported
	}
	run.answer <- answer
	run.answer = nil
	return nil
}

func (a *Adapter) RespondAuthorization(context.Context, string, string, string) error {
	return gateway.ErrUnsupported
}

func (a *Adapter) Cancel(ctx context.Context, id string) error {
	a.mu.Lock()
	run := a.active[id]
	a.mu.Unlock()
	if run == nil {
		return gateway.ErrSession
	}
	err := a.cancelRemote(ctx, run)
	run.cancel()
	return err
}

func (a *Adapter) cancelRemote(ctx context.Context, run *turn) error {
	run.cancelMu.Lock()
	defer run.cancelMu.Unlock()
	a.mu.Lock()
	id := run.remoteID
	a.mu.Unlock()
	if id == "" || run.cancelled {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	payload := run.wire.request("CancelTask", "tasks/cancel", map[string]any{"id": id})
	var response rpcResponse
	if err := a.http.JSON(ctx, http.MethodPost, run.wire.endpoint, run.wire.headers(false), payload, &response); err != nil {
		return err
	}
	_, err := response.result(payload.ID)
	run.cancelled = err == nil
	return err
}

func (a *Adapter) Sessions(ctx context.Context) ([]gateway.SessionInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []gateway.SessionInfo
	for _, entry := range a.sessions.Sessions(a.cfg.ID) {
		result = append(result, entry.SessionInfo)
	}
	return result, nil
}

func (a *Adapter) Subscribe(fn func(gateway.Event)) func() { return a.events.Subscribe(fn) }

func (a *Adapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	for _, run := range a.active {
		run.cancel()
	}
	return nil
}

func (a *Adapter) publish(run *turn, event gateway.Event) {
	event.Agent, event.TaskID, event.SessionID = run.event.Agent, run.event.TaskID, run.event.SessionID
	a.events.Publish(event)
}

func (a *Adapter) correlate(run *turn, current *remoteTask, id, contextID string) error {
	if id == "" || (current.ID != "" && id != current.ID) ||
		(current.ContextID != "" && contextID != "" && contextID != current.ContextID) {
		return fmt.Errorf("A2A returned an unrelated task: %w", gateway.ErrSession)
	}
	current.ID = id
	if contextID != "" {
		current.ContextID = contextID
	}
	a.mu.Lock()
	run.remoteID = id
	a.mu.Unlock()
	return nil
}
