package acp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/coder/acp-go-sdk"
	"orb.local/core/application"
	"orb.local/core/domain"
)

// Connector mounts local coding agents over ACP. It implements application.Agents.
type Connector struct {
	home              string
	initializeTimeout time.Duration
	probeTimeout      time.Duration
	spawn             func(ctx context.Context, argv []string, dir string, env []string) (process, error)
	baseEnv           []string
	bus               *bus

	mu       sync.Mutex
	sessions map[domain.SessionID]*running
	stopped  bool
}

var (
	_ application.Agents = (*Connector)(nil)
	_ acp.Client         = (*client)(nil)
)

var live struct {
	mu   sync.Mutex
	all  []*Connector
	once sync.Once
}

// New returns a connector with the built-in catalog. Shutdown, or a
// SIGINT, SIGTERM, or SIGHUP, kills every child process group.
func New() *Connector {
	c := &Connector{
		home:              homeOrEmpty(),
		initializeTimeout: 20 * time.Second,
		probeTimeout:      45 * time.Second,
		sessions:          map[domain.SessionID]*running{},
		bus:               newBus(),
	}
	live.mu.Lock()
	live.all = append(live.all, c)
	live.mu.Unlock()
	live.once.Do(func() { go watchSignals() })
	return c
}

func homeOrEmpty() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func watchSignals() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	sig, ok := <-ch
	if !ok {
		return
	}
	shutdownAll()
	signal.Stop(ch)
	if s, ok := sig.(syscall.Signal); ok && s != 0 {
		_ = syscall.Kill(os.Getpid(), s)
	}
}

func shutdownAll() {
	live.mu.Lock()
	all := append([]*Connector(nil), live.all...)
	live.mu.Unlock()
	for _, c := range all {
		c.Shutdown()
	}
}

// Shutdown kills every session this connector still holds.
func (c *Connector) Shutdown() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	list := make([]*running, 0, len(c.sessions))
	for _, s := range c.sessions {
		list = append(list, s)
	}
	c.sessions = map[domain.SessionID]*running{}
	c.mu.Unlock()
	for _, s := range list {
		s.shutdown()
	}
	if c.bus != nil {
		c.bus.stopBus()
	}
	live.mu.Lock()
	kept := live.all[:0]
	for _, other := range live.all {
		if other != c {
			kept = append(kept, other)
		}
	}
	live.all = kept
	live.mu.Unlock()
}

// Known returns the catalog with commands resolved against PATH and the
// usual install directories. Nothing is spawned.
func (c *Connector) Known() []domain.Agent {
	out := make([]domain.Agent, len(catalog))
	for i, e := range catalog {
		argv := append([]string{}, e.Argv...)
		if resolved, err := c.resolveArgv(argv); err == nil {
			argv = resolved
		}
		out[i] = domain.Agent{
			ID:           e.ID,
			Name:         e.Name,
			Command:      argv,
			Availability: domain.AgentUnknown,
		}
	}
	return out
}

// Events is the shared stream of session updates.
func (c *Connector) Events() <-chan application.AgentEvent { return c.bus.events() }

// Probe spawns the agent, initializes it, and opens a throwaway session so
// auth blocks and mode lists show up. The process is killed before Probe returns.
func (c *Connector) Probe(ctx context.Context, agent domain.Agent) domain.Agent {
	out := agent
	out.ProbedAt = time.Now()
	out.Availability = domain.AgentProbing
	ctx, cancel := context.WithTimeout(ctx, c.probeTimeout)
	defer cancel()

	argv, err := c.commandOf(agent)
	if errors.Is(err, errMissing) {
		out.Availability = domain.AgentMissing
		out.Problem = ""
		return out
	}
	if err != nil {
		out.Availability = domain.AgentBroken
		out.Problem = readable(err)
		return out
	}
	out.Command = argv

	dir, err := os.MkdirTemp("", "orb-acp-")
	if err != nil {
		out.Availability = domain.AgentBroken
		out.Problem = "Couldn't start a probe directory."
		return out
	}
	defer os.RemoveAll(dir)

	s, err := c.boot(ctx, out, dir, true)
	if err != nil {
		out.Availability = domain.AgentBroken
		out.Problem = problemText(err)
		return out
	}
	defer s.shutdown()

	out.Version = versionOf(s.init)
	out.CanLoadSession = s.init.AgentCapabilities.LoadSession

	sess, err := s.acp.NewSession(ctx, acp.NewSessionRequest{Cwd: dir, McpServers: []acp.McpServer{}})
	if err != nil {
		if geminiBlocked(agent.ID, err) {
			out.Availability = domain.AgentBroken
			out.Problem = geminiProblem
			return out
		}
		if isAuthRequired(err) {
			out.Availability = domain.AgentNeedsAuth
			out.Problem = needsAuthProblem(agent, s.init.AuthMethods)
			return out
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			out.Availability = domain.AgentBroken
			out.Problem = didntAnswer
			return out
		}
		out.Availability = domain.AgentBroken
		out.Problem = readable(err)
		return out
	}
	modes, models := modesAndModels(sess.Modes, sess.ConfigOptions)
	out.Modes = modes
	out.Models = models
	out.Availability = domain.AgentReady
	out.Problem = ""
	return out
}

func problemText(err error) string {
	var pe *problemErr
	if errors.As(err, &pe) && pe.text != "" {
		return pe.text
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return didntAnswer
	}
	return readable(err)
}

// Start launches one process for an Orb session and creates or resumes the
// ACP session. remoteID selects session/load, or session/resume for Kimi
// when the agent advertises it.
func (c *Connector) Start(ctx context.Context, agent domain.Agent, id domain.SessionID, cwd, remoteID string) (string, error) {
	if id == "" {
		return "", &problemErr{text: "A session needs an id."}
	}
	c.mu.Lock()
	if _, ok := c.sessions[id]; ok {
		c.mu.Unlock()
		return "", &problemErr{text: "That session is already open."}
	}
	c.mu.Unlock()

	dir, err := absDir(cwd)
	if err != nil {
		return "", asProblem(err)
	}
	argv, err := c.commandOf(agent)
	if err != nil {
		if errors.Is(err, errMissing) {
			name := agent.Name
			if name == "" {
				name = string(agent.ID)
			}
			return "", &problemErr{text: name + " is not installed."}
		}
		return "", asProblem(err)
	}
	agent.Command = argv

	s, err := c.boot(ctx, agent, dir, false)
	if err != nil {
		return "", asProblem(err)
	}
	s.id = id
	ok := false
	defer func() {
		if !ok {
			s.shutdown()
		}
	}()

	remote, err := c.openSession(ctx, s, remoteID)
	if err != nil {
		return "", asProblem(err)
	}
	s.mu.Lock()
	s.remote = acp.SessionId(remote)
	s.mu.Unlock()

	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return "", &problemErr{text: "Orb is shutting down."}
	}
	if _, exists := c.sessions[id]; exists {
		c.mu.Unlock()
		return "", &problemErr{text: "That session is already open."}
	}
	c.sessions[id] = s
	c.mu.Unlock()
	ok = true
	return remote, nil
}

func (c *Connector) openSession(ctx context.Context, s *running, remoteID string) (string, error) {
	caps := s.init.AgentCapabilities
	mcp := []acp.McpServer{}
	switch {
	case remoteID != "" && s.agent.ID == "kimi" && caps.SessionCapabilities.Resume != nil:
		resp, err := s.acp.ResumeSession(ctx, acp.ResumeSessionRequest{
			SessionId:  acp.SessionId(remoteID),
			Cwd:        s.cwd,
			McpServers: mcp,
		})
		if err != nil {
			return "", err
		}
		_ = resp
		return remoteID, nil
	case remoteID != "" && caps.LoadSession:
		resp, err := s.acp.LoadSession(ctx, acp.LoadSessionRequest{
			SessionId:  acp.SessionId(remoteID),
			Cwd:        s.cwd,
			McpServers: mcp,
		})
		if err != nil {
			return "", err
		}
		_ = resp
		return remoteID, nil
	default:
		resp, err := s.acp.NewSession(ctx, acp.NewSessionRequest{Cwd: s.cwd, McpServers: mcp})
		if err != nil {
			return "", err
		}
		return string(resp.SessionId), nil
	}
}

// Prompt starts a turn. It returns once the turn is handed to the agent;
// progress arrives on Events.
func (c *Connector) Prompt(ctx context.Context, id domain.SessionID, text string) error {
	s, err := c.get(id)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return &problemErr{text: "That session is closed."}
	}
	if s.prompting {
		s.mu.Unlock()
		return &problemErr{text: "This session is still working."}
	}
	s.prompting = true
	s.agentText = chunkState{}
	s.thought = chunkState{}
	s.userText = chunkState{}
	remote := s.remote
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.prompting = false
			s.mu.Unlock()
		}()
		resp, err := s.acp.Prompt(s.ctx, acp.PromptRequest{
			SessionId: remote,
			Prompt:    []acp.ContentBlock{acp.TextBlock(text)},
		})
		if s.isClosed() {
			return
		}
		if err != nil {
			s.emit(application.AgentEvent{Kind: application.AgentFailed, Err: asProblem(err)})
			return
		}
		s.emit(application.AgentEvent{Kind: application.AgentTurnEnded, StopReason: string(resp.StopReason)})
	}()
	return nil
}

// Cancel stops the turn in flight and answers any open permission with cancelled.
func (c *Connector) Cancel(id domain.SessionID) error {
	s, err := c.get(id)
	if err != nil {
		return err
	}
	s.cancelPerms()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.mu.Lock()
	remote := s.remote
	s.mu.Unlock()
	if err := s.acp.Cancel(ctx, acp.CancelNotification{SessionId: remote}); err != nil {
		return asProblem(err)
	}
	return nil
}

// Answer selects one option of an open or queued permission request.
func (c *Connector) Answer(id domain.SessionID, requestID, optionID string) error {
	s, err := c.get(id)
	if err != nil {
		return err
	}
	return s.answer(requestID, optionID)
}

// Close kills the session's process group.
func (c *Connector) Close(id domain.SessionID) error {
	c.mu.Lock()
	s := c.sessions[id]
	delete(c.sessions, id)
	c.mu.Unlock()
	if s == nil {
		return &problemErr{text: "That session is not open."}
	}
	s.shutdown()
	return nil
}

func (c *Connector) get(id domain.SessionID) (*running, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sessions[id]
	if s == nil {
		return nil, &problemErr{text: "That session is not open."}
	}
	return s, nil
}

func (c *Connector) commandOf(agent domain.Agent) ([]string, error) {
	argv := agent.Command
	if len(argv) == 0 {
		argv = catalogArgv(agent.ID)
	}
	// A test double supplies the process. The command does not have to exist.
	if c.spawn != nil {
		if len(argv) == 0 {
			return nil, errMissing
		}
		return append([]string{}, argv...), nil
	}
	return c.resolveArgv(argv)
}

func (c *Connector) boot(ctx context.Context, agent domain.Agent, dir string, probe bool) (*running, error) {
	argv, err := c.commandOf(agent)
	if err != nil {
		return nil, err
	}
	env := c.baseEnv
	if env == nil {
		env = os.Environ()
	}
	spawn := c.spawn
	if spawn == nil {
		spawn = startChild
	}
	proc, err := spawn(ctx, argv, dir, c.childEnv(env))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, &problemErr{text: didntAnswer, cause: err}
		}
		return nil, err
	}
	s := newRunning(agent, dir, probe, proc, c.bus)
	initCtx, cancel := context.WithTimeout(ctx, c.initializeTimeout)
	defer cancel()
	resp, err := s.acp.Initialize(initCtx, initRequest())
	if err != nil {
		timedOut := errors.Is(initCtx.Err(), context.DeadlineExceeded)
		stderr := proc.stderrText()
		s.shutdown()
		if timedOut || errors.Is(err, context.DeadlineExceeded) {
			return nil, &problemErr{text: didntAnswer, cause: err}
		}
		if line := firstLine(stderr); line != "" && (errors.Is(err, io.EOF) || genericRPC(readable(err))) {
			return nil, &problemErr{text: line, cause: err}
		}
		return nil, err
	}
	if resp.ProtocolVersion != acp.ProtocolVersionNumber {
		s.shutdown()
		return nil, &problemErr{text: "This agent speaks a different protocol."}
	}
	s.init = resp
	s.agent.Version = versionOf(resp)
	s.agent.CanLoadSession = resp.AgentCapabilities.LoadSession
	return s, nil
}

func newRunning(agent domain.Agent, dir string, probe bool, proc process, b *bus) *running {
	ctx, cancel := context.WithCancel(context.Background())
	s := &running{
		agent:  agent,
		cwd:    dir,
		probe:  probe,
		proc:   proc,
		bus:    b,
		ctx:    ctx,
		cancel: cancel,
		tools:  map[string]*domain.ToolCall{},
		terms:  map[string]*terminal{},
	}
	s.out = &respGate{w: proc.stdin()}
	conn := acp.NewClientSideConnection(&client{s: s}, s.out, proc.stdout())
	conn.SetLogger(slog.New(slog.DiscardHandler))
	s.acp = conn
	return s
}

func versionOf(resp acp.InitializeResponse) string {
	if resp.AgentInfo == nil {
		return ""
	}
	return resp.AgentInfo.Version
}
