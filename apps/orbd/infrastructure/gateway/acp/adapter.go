// Package acp ports qwen-audio-agent's ACP process client, coordinator queue,
// and project-session lifecycle. One process multiplexes the native sessions
// of a mounted backend. Orb's Main Agent owns cross-backend planning.
package acp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/gateway/worktree"
)

const controlTimeout = 15 * time.Second

// probeTimeout bounds one health probe: boot, initialize and a disposable
// session/new. Codex's installed adapter can spend most of this window on
// session/new; see sessionTimeout.
const probeTimeout = 45 * time.Second

type Config struct {
	Command
	DefaultCwd, Home string
	Env              []string
	Sessions         *gateway.SessionRegistry
	Worktree         *worktree.Manager
	ExtraMCP         []sdk.McpServer
}

type Adapter struct {
	cfg       Config
	sessions  *gateway.SessionRegistry
	worktrees *worktree.Manager
	events    gateway.Events
	startMu   sync.Mutex
	openMu    sync.Mutex
	mu        sync.Mutex
	desc      gateway.Descriptor
	peer      *peer
	closed    bool
	loaded    map[string]*peer
	active    map[string]*prompt
	queues    map[string]*fifo
	tools     *sessionTools
	spawn     func(context.Context, []string, string, []string) (process, error)
}

type peer struct {
	*client
	conn *sdk.ClientSideConnection
	proc process
	init sdk.InitializeResponse
}

var _ gateway.Port = (*Adapter)(nil)

func New(cfg Config) (*Adapter, error) {
	if cfg.ID == "" || len(cfg.Argv) == 0 {
		return nil, errors.New("ACP requires an agent ID and command")
	}
	if cfg.Name == "" {
		cfg.Name = cfg.ID
	}
	if cfg.DefaultCwd == "" {
		var err error
		cfg.DefaultCwd, err = os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find ACP working directory: %w", err)
		}
	}
	dir, err := filepath.Abs(cfg.DefaultCwd)
	if err != nil {
		return nil, fmt.Errorf("resolve ACP working directory: %w", err)
	}
	cfg.DefaultCwd, cfg.Argv, cfg.Env = dir, slices.Clone(cfg.Argv), slices.Clone(cfg.Env)
	if cfg.Sessions == nil {
		cfg.Sessions, _ = gateway.NewSessionRegistry(context.Background(), nil)
	}
	if cfg.Worktree == nil {
		cfg.Worktree = &worktree.Manager{}
	}
	return &Adapter{cfg: cfg, sessions: cfg.Sessions, worktrees: cfg.Worktree, loaded: make(map[string]*peer), active: make(map[string]*prompt),
		queues: make(map[string]*fifo), spawn: startChild,
		desc: gateway.Descriptor{ID: cfg.ID, Name: cfg.Name, Protocol: gateway.ACP}}, nil
}

func (a *Adapter) Describe() gateway.Descriptor {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := a.desc
	d.Capabilities.Modes = slices.Clone(d.Capabilities.Modes)
	d.Capabilities.Models = slices.Clone(d.Capabilities.Models)
	return d
}

func (a *Adapter) Start(ctx context.Context) error {
	_, err := a.connect(ctx)
	return err
}

func (a *Adapter) Health(ctx context.Context) gateway.Descriptor {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	// Probe on a disposable process and directory. Catalog refresh never
	// interrupts or creates a session in the live ACP process.
	dir, err := os.MkdirTemp("", "orb-acp-probe-")
	if err == nil {
		defer os.RemoveAll(dir)
		var p *peer
		p, err = a.boot(ctx, dir)
		if err == nil {
			defer p.proc.kill()
			var session sdk.NewSessionResponse
			session, err = p.conn.NewSession(ctx, sdk.NewSessionRequest{Cwd: dir})
			if err == nil {
				a.setHealth(p, &session, nil)
			}
		}
	}
	if err != nil {
		a.setHealth(nil, nil, err)
	}
	return a.Describe()
}

func (a *Adapter) setHealth(p *peer, session *sdk.NewSessionResponse, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	a.desc.ProbedAt = time.Now()
	var rpcErr *sdk.RequestError
	switch {
	case errors.Is(err, errMissing):
		a.desc.Availability, a.desc.Problem = gateway.Missing, ""
	case errors.As(err, &rpcErr) && rpcErr.Code == sdk.NewAuthRequired(nil).Code:
		a.desc.Availability, a.desc.Problem = gateway.NeedsAuth, "Sign in to this agent before using it."
	case err != nil:
		slog.Warn("acp probe failed", "agent", a.desc.ID, "err", err)
		a.desc.Availability, a.desc.Problem = gateway.Broken, "The ACP agent could not start a session."
	default:
		a.desc.Availability, a.desc.Problem = gateway.Ready, ""
		if p.init.AgentInfo != nil {
			a.desc.Version = p.init.AgentInfo.Version
		}
		caps := p.init.AgentCapabilities
		a.desc.Capabilities = gateway.Capabilities{
			LoadSession: caps.LoadSession, ResumeSession: caps.SessionCapabilities.Resume != nil,
			ListSessions: true, Images: caps.PromptCapabilities.Image,
			Delegation: caps.McpCapabilities.Http, WorkUpdates: p.canSteer(),
		}
		if session != nil {
			a.desc.Capabilities.Modes, a.desc.Capabilities.Models = modesAndModels(session.Modes, session.ConfigOptions)
		}

	}
}

func (a *Adapter) connect(ctx context.Context) (*peer, error) {
	a.startMu.Lock()
	defer a.startMu.Unlock()
	a.mu.Lock()
	p, closed := a.peer, a.closed
	a.mu.Unlock()
	if closed {
		return nil, gateway.ErrClosed
	}
	if p != nil {
		select {
		case <-p.conn.Done():
			p.proc.kill()
		default:
			return p, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	p, err := a.boot(ctx, a.cfg.DefaultCwd)
	a.setHealth(p, nil, err)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.peer = p
	clear(a.loaded)
	a.mu.Unlock()
	return p, nil
}

func (a *Adapter) boot(ctx context.Context, dir string) (*peer, error) {
	argv, err := a.resolveArgv(a.cfg.Argv)
	if err != nil {
		return nil, err
	}
	proc, err := a.spawn(ctx, argv, dir, a.childEnv(a.cfg.Env))
	if err != nil {
		return nil, fmt.Errorf("start ACP process: %w", err)
	}
	callback := &client{adapter: a, prompts: make(map[sdk.SessionId]*prompt)}
	conn := sdk.NewClientSideConnection(callback, proc.stdin(), proc.stdout())
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	init, err := conn.Initialize(ctx, sdk.InitializeRequest{
		ProtocolVersion: sdk.ProtocolVersionNumber, ClientInfo: &sdk.Implementation{Name: "Orb", Version: "1"},
		ClientCapabilities: sdk.ClientCapabilities{Elicitation: &sdk.ElicitationCapabilities{Form: &sdk.ElicitationFormCapabilities{}}},
	})
	if err != nil {
		proc.kill()
		return nil, fmt.Errorf("initialize ACP: %w", err)
	}
	if init.ProtocolVersion != sdk.ProtocolVersionNumber {
		proc.kill()
		return nil, errors.New("the ACP agent uses an unsupported protocol version")
	}
	return &peer{client: callback, conn: conn, proc: proc, init: init}, nil
}

func (p *peer) canSteer() bool {
	var meta struct{ Supported bool }
	return json.Unmarshal(p.init.Meta["steering"], &meta) == nil && meta.Supported
}

func (a *Adapter) Submit(ctx context.Context, work gateway.Work) (gateway.Outcome, error) {
	if len(work.Continuation) != 0 {
		return a.continueWork(ctx, work)
	}
	cwd := a.cfg.DefaultCwd
	if work.Cwd != "" {
		var err error
		cwd, err = filepath.Abs(work.Cwd)
		if err != nil {
			return gateway.Outcome{}, fmt.Errorf("resolve ACP project directory: %w", err)
		}
	}
	if work.SessionID != "" {
		binding, ok := a.sessions.Get(a.cfg.ID, work.Owner, work.SessionID)
		if !ok || (work.Cwd != "" && cwd != binding.Cwd) {
			return gateway.Outcome{}, gateway.ErrSession
		}
		if binding.Role == gateway.Project {
			return a.run(ctx, work, binding, false)
		}
		return a.coordinate(ctx, work, binding.Cwd)
	}
	if binding, exists := a.sessions.Coordinator(a.cfg.ID, work.Owner); exists && binding.Cwd != cwd {
		return a.newProject(ctx, work, cwd, "")
	}
	return a.coordinate(ctx, work, cwd)
}

// sessionTimeout is how long session/new, session/load and session/resume may
// take. Codex's adapter answers initialize at once, then spends the rest of
// the probe window recovering from a models-cache decode error before
// session/new returns. Other agents keep the short control budget.
func (a *Adapter) sessionTimeout() time.Duration {
	if a.cfg.ID == "codex" {
		return probeTimeout
	}
	return controlTimeout
}

func (a *Adapter) bind(ctx context.Context, binding gateway.SessionBinding) (*peer, gateway.SessionBinding, error) {
	a.openMu.Lock()
	defer a.openMu.Unlock()
	if a.isArchived(binding) {
		return nil, binding, gateway.ErrSession
	}
	p, err := a.connect(ctx)
	if err != nil {
		return nil, binding, err
	}
	ctx, cancel := context.WithTimeout(ctx, a.sessionTimeout())
	defer cancel()
	servers := []sdk.McpServer{}
	if p.init.AgentCapabilities.McpCapabilities.Http {
		if binding.Role == gateway.Coordinator {
			server, err := a.toolServer()
			if err != nil {
				return nil, binding, err
			}
			servers = append(servers, server.registration(binding.ID))
		}
		servers = append(servers, a.cfg.ExtraMCP...)
	}
	a.mu.Lock()
	loaded := a.loaded[binding.ID] == p
	a.mu.Unlock()
	sid := sdk.SessionId(binding.RemoteID)
	switch {
	case loaded:
		return p, binding, nil
	case sid == "":
		session, e := p.conn.NewSession(ctx, sdk.NewSessionRequest{Cwd: binding.Cwd, McpServers: servers})
		err, sid = e, session.SessionId
	case p.init.AgentCapabilities.SessionCapabilities.Resume != nil:
		_, err = p.conn.ResumeSession(ctx, sdk.ResumeSessionRequest{SessionId: sid, Cwd: binding.Cwd, McpServers: servers})
	case p.init.AgentCapabilities.LoadSession:
		_, err = p.conn.LoadSession(ctx, sdk.LoadSessionRequest{SessionId: sid, Cwd: binding.Cwd, McpServers: servers})
	default:
		err = gateway.ErrUnsupported
	}
	if err != nil {
		return nil, binding, fmt.Errorf("open ACP session: %w", err)
	}
	binding.RemoteID, binding.UpdatedAt = string(sid), time.Now()
	if err := a.sessions.Save(ctx, binding); err != nil {
		return nil, binding, err
	}
	a.mu.Lock()
	a.loaded[binding.ID] = p
	a.mu.Unlock()
	return p, binding, nil
}

func (a *Adapter) newBinding(work gateway.Work, cwd, title string, role gateway.SessionRole) gateway.SessionBinding {
	return gateway.SessionBinding{AgentID: a.cfg.ID, Owner: work.Owner, Role: role,
		SessionInfo: gateway.SessionInfo{ID: rand.Text(), Cwd: cwd, Title: title}}
}

func (a *Adapter) newProject(ctx context.Context, work gateway.Work, cwd, title string) (gateway.Outcome, error) {
	binding, err := a.openProject(ctx, work, cwd, title)
	if err != nil {
		return gateway.Outcome{}, err
	}
	return a.run(ctx, work, binding, false)
}

func (a *Adapter) openProject(ctx context.Context, work gateway.Work, cwd, title string) (gateway.SessionBinding, error) {
	binding := a.newBinding(work, cwd, title, gateway.Project)
	var alloc worktree.Allocation
	if !work.ReadOnly {
		slug := title
		if slug == "" {
			slug = filepath.Base(cwd)
		}
		var err error
		alloc, err = a.worktrees.Ensure(ctx, cwd, slug, binding.ID)
		if err != nil {
			return gateway.SessionBinding{}, fmt.Errorf("isolate ACP project: %w", err)
		}
		binding.Cwd = alloc.Path
		if alloc.Isolated {
			binding.WorktreePath, binding.WorktreeBranch = alloc.Path, alloc.Branch
		}
	}
	_, binding, err := a.bind(ctx, binding)
	if err != nil && alloc.Isolated {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), controlTimeout)
		defer cancel()
		err = errors.Join(err, a.worktrees.Remove(cleanup, alloc))
	}
	return binding, err
}

func (a *Adapter) isArchived(binding gateway.SessionBinding) bool {
	current, ok := a.sessions.Get(binding.AgentID, binding.Owner, binding.ID)
	return ok && current.Archived
}

// ArchiveSession closes an idle project for further prompts and removes its
// checkout. The archived binding is kept so cleanup can be retried.
func (a *Adapter) ArchiveSession(ctx context.Context, owner, sessionID string) error {
	a.openMu.Lock()
	defer a.openMu.Unlock()
	binding, ok := a.sessions.Get(a.cfg.ID, owner, sessionID)
	if !ok || binding.Role != gateway.Project {
		return gateway.ErrSession
	}
	if a.running(sessionID) != nil {
		return gateway.ErrBusy
	}
	if !binding.Archived {
		binding.Archived, binding.UpdatedAt = true, time.Now()
		if err := a.sessions.Save(ctx, binding); err != nil {
			return err
		}
	}
	a.mu.Lock()
	delete(a.loaded, sessionID)
	a.mu.Unlock()
	return a.worktrees.Remove(ctx, worktree.Allocation{
		Path: binding.WorktreePath, Branch: binding.WorktreeBranch, Isolated: binding.WorktreePath != "",
	})
}

func (a *Adapter) Sessions(ctx context.Context) ([]gateway.SessionInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var sessions []gateway.SessionInfo
	for _, binding := range a.sessions.Sessions(a.cfg.ID) {
		sessions = append(sessions, binding.SessionInfo)
	}
	return sessions, nil
}

func (a *Adapter) Subscribe(fn func(gateway.Event)) func() { return a.events.Subscribe(fn) }

func (a *Adapter) Close() error {
	a.startMu.Lock()
	defer a.startMu.Unlock()
	a.mu.Lock()
	a.closed = true
	p, server := a.peer, a.tools
	a.mu.Unlock()
	if p != nil {
		p.proc.kill()
	}
	if server != nil {
		return server.server.Close()
	}
	return nil
}

func (a *Adapter) toolServer() (*sessionTools, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, gateway.ErrClosed
	}
	if a.tools == nil {
		tools, err := newSessionTools()
		if err != nil {
			return nil, err
		}
		a.tools = tools
	}
	return a.tools, nil
}

func blocks(work gateway.Work) []sdk.ContentBlock {
	content := []sdk.ContentBlock{sdk.TextBlock(gateway.Instruction(work))}
	for _, image := range work.Images {
		content = append(content, sdk.ImageBlock(encode(image), http.DetectContentType(image)))
	}
	return content
}

func (a *Adapter) Update(ctx context.Context, id, instruction string) error {
	run := a.running(id)
	if run == nil {
		return gateway.ErrSession
	}
	if !run.peer.canSteer() || strings.TrimSpace(instruction) == "" {
		return gateway.ErrUnsupported
	}
	// Standard ACP prompt preempts. Only steer when the agent advertises
	// the non-preemptive extension used by qwen-audio-agent.
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	raw, err := run.peer.conn.CallExtension(ctx, "_session/steering", map[string]any{
		"sessionId": run.binding.RemoteID, "prompt": []sdk.ContentBlock{sdk.TextBlock(instruction)},
		"_meta": map[string]any{"steering": map[string]string{"idleBehavior": "promptRequired"}},
	})
	return steeringResult(raw, err)
}

func (a *Adapter) Cancel(ctx context.Context, id string) error {
	run := a.running(id)
	if run == nil {
		return gateway.ErrSession
	}
	return run.cancel(ctx)
}

func (a *Adapter) running(id string) *prompt {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active[id]
}
