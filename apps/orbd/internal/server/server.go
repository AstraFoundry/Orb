// Package server hosts the Orb Client Protocol. The private discovery record
// follows Qwen-Live-Harness/src/daemon.ts. The authenticated single-owner
// lease and correlated actions follow qwen-audio-agent's Gateway Client Protocol.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"orb.local/core/application"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

var ErrNoHost = errors.New("Orb is waiting for the desktop app.")

// ShutdownGate is how a packaged host retires a stale daemon. PrepareShutdown
// reports whether the daemon is idle. Exit runs only after that response is written.
type ShutdownGate interface {
	PrepareShutdown() bool
	Exit()
}

type Server struct {
	Orb      application.Orb
	Audio    *Audio
	Surface  http.Handler
	Shutdown ShutdownGate
	Token    string
	Context  context.Context

	mu       sync.Mutex
	host     *peer
	closed   bool
	handlers sync.WaitGroup
	seq      atomic.Uint64
}

type peer struct {
	ctx          context.Context
	conn         *websocket.Conn
	capabilities []string
	mu           sync.Mutex
	writeMu      sync.Mutex
	pending      map[string]chan protocol.Envelope
	timings      map[string]pendingTiming
}

// Close prevents new connections and waits for handlers after Context is cancelled.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.handlers.Wait()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	s.handlers.Add(1)
	s.mu.Unlock()
	defer s.handlers.Done()
	if r.URL.Path == protocol.LifecycleShutdown {
		s.shutdownIfIdle(w, r)
		return
	}
	if s.Surface != nil && strings.HasPrefix(r.URL.Path, "/surface/") {
		s.Surface.ServeHTTP(w, r)
		return
	}
	if r.URL.Path != protocol.Path {
		http.NotFound(w, r)
		return
	}
	// The desktop client has no Origin. Web pages cannot use this endpoint.
	if r.Header.Get("Origin") != "" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(protocol.MaxMessage)
	ctx, cancel := context.WithCancel(s.Context)
	defer cancel()

	auth, stop := context.WithTimeout(ctx, 3*time.Second)
	var hello protocol.Envelope
	err = wsjson.Read(auth, conn, &hello)
	stop()
	greeting, decodeErr := protocol.Decode[protocol.Greeting](hello)
	if err != nil || decodeErr != nil || hello.Type != protocol.Hello ||
		s.Token == "" || subtle.ConstantTimeCompare([]byte(s.Token), []byte(greeting.Token)) != 1 {
		_ = conn.Close(websocket.StatusPolicyViolation, "Unauthorized")
		return
	}
	if greeting.Version != protocol.Version {
		_ = conn.Close(websocket.StatusPolicyViolation, "Unsupported Orb protocol version")
		return
	}
	p := &peer{ctx: ctx, conn: conn, pending: make(map[string]chan protocol.Envelope)}
	for _, cap := range []string{protocol.CapabilityAudio, protocol.CapabilityReceipts, protocol.CapabilityActions, protocol.CapabilityInputGate} {
		if slices.Contains(greeting.Capabilities, cap) {
			p.capabilities = append(p.capabilities, cap)
		}
	}

	// Reserve one controlling host until its lease ends, including cleanup.
	s.mu.Lock()
	if s.host != nil {
		s.mu.Unlock()
		_ = conn.Close(websocket.StatusPolicyViolation, "Orb already has a connected host")
		return
	}
	if err := p.send(protocol.Welcome, "", protocol.Greeting{
		Version: protocol.Version, Daemon: "orbd", Capabilities: p.capabilities,
	}); err != nil {
		s.mu.Unlock()
		return
	}
	changes := make(chan struct{}, 1)
	unsub := s.Orb.Subscribe(func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	})
	defer unsub()
	if err := p.send(protocol.StateSnapshot, "", s.Orb.Snapshot()); err != nil {
		s.mu.Unlock()
		return
	}
	s.host = p
	s.mu.Unlock()

	commands := make(chan protocol.Envelope, 64)
	var workers sync.WaitGroup
	workers.Go(func() { s.commands(p, commands) })
	workers.Go(func() {
		if err := s.publish(p, changes); err != nil {
			cancel()
		}
	})
	if s.Audio != nil {
		workers.Go(func() { s.Audio.attach(p) })
	}
	s.read(p, commands)
	cancel()
	if s.Audio != nil {
		s.Audio.detached(p)
	}
	workers.Wait()
	s.mu.Lock()
	s.host = nil
	s.mu.Unlock()
}

func (s *Server) read(p *peer, commands chan<- protocol.Envelope) {
	for {
		kind, data, err := p.conn.Read(p.ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			pcm, err := protocol.DecodePCM(data, protocol.AudioIn)
			if err != nil || len(pcm) != 320 || !p.has(protocol.CapabilityAudio) {
				return
			}
			if s.Audio != nil {
				s.Audio.capture(pcm)
			}
			continue
		}
		var e protocol.Envelope
		if err := json.Unmarshal(data, &e); err != nil {
			return
		}
		switch e.Type {
		case protocol.Command:
			if e.ID == "" {
				return
			}
			select {
			case commands <- e:
			default:
				return
			}
		case protocol.ActionResult, protocol.ActionReady:
			p.mu.Lock()
			waiter := p.pending[e.ID]
			var entry pendingTiming
			if e.Type == protocol.ActionResult {
				entry = p.timings[e.ID]
				delete(p.timings, e.ID)
			}
			p.mu.Unlock()
			entry.report(e.Payload, waiter == nil)
			if waiter != nil {
				select {
				case waiter <- e:
				default:
				}
			}
		case protocol.PlaybackStarted, protocol.PlaybackCompleted, protocol.PlaybackCancelled:
			if s.Audio != nil && p.has(protocol.CapabilityReceipts) {
				if receipt, err := protocol.Decode[protocol.Playback](e); err == nil {
					s.Audio.receipt(p, receipt, e.Type)
				}
			}
		case protocol.HostLevels:
			if s.Audio != nil && p.has(protocol.CapabilityAudio) {
				if levels, err := protocol.Decode[application.Levels](e); err == nil {
					s.Audio.setLevels(levels)
				}
			}
		default:
			return
		}
	}
}

func (s *Server) commands(p *peer, queue <-chan protocol.Envelope) {
	var async sync.WaitGroup
	defer async.Wait()
	run := func(e protocol.Envelope, call protocol.Call, err error) bool {
		var result any
		if err == nil {
			result, err = protocol.Dispatch(p.ctx, s.Orb, call)
		}
		reply, packErr := protocol.Pack(protocol.Result, e.ID, result)
		if packErr != nil {
			err = packErr
		}
		if err != nil {
			reply.Error = err.Error()
		}
		if err := p.write(reply); err != nil {
			_ = p.conn.CloseNow()
			return false
		}
		return true
	}
	for {
		select {
		case <-p.ctx.Done():
			return
		case e := <-queue:
			if p.ctx.Err() != nil {
				return
			}
			call, err := protocol.Decode[protocol.Call](e)
			if err == nil && call.Method == "connectBrain" && call.Args.Brain != nil && call.Args.Brain.Provider == "chatgpt" {
				// Browser OAuth waits for the user; run off the command loop so
				// other UI commands remain responsive while signing in.
				async.Go(func() { _ = run(e, call, nil) })
				continue
			}
			if !run(e, call, err) {
				return
			}
		}
	}
}

func (s *Server) publish(p *peer, changes <-chan struct{}) error {
	levels := time.NewTicker(time.Second / 30)
	ping := time.NewTicker(15 * time.Second)
	defer levels.Stop()
	defer ping.Stop()
	var last application.Levels
	for {
		select {
		case <-p.ctx.Done():
			return nil
		case <-changes:
			if err := p.send(protocol.StateSnapshot, "", s.Orb.Snapshot()); err != nil {
				return err
			}
		case <-levels.C:
			if now := s.Orb.Levels(); now != last {
				last = now
				if err := p.send(protocol.Levels, "", now); err != nil {
					return err
				}
			}
		case <-ping.C:
			ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
			err := p.conn.Ping(ctx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

func (s *Server) current() *peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host
}

// Connected reports whether a desktop host currently holds the session.
func (s *Server) Connected() bool {
	return s != nil && s.current() != nil
}

func (s *Server) Action(ctx context.Context, name string, args any) (json.RawMessage, error) {
	return s.actionOn(ctx, s.current(), name, args)
}

func (s *Server) actionOn(ctx context.Context, p *peer, name string, args any) (json.RawMessage, error) {
	if p == nil || !p.has(protocol.CapabilityActions) || (name == protocol.ActionComputer && !p.has(protocol.CapabilityInputGate)) {
		return nil, ErrNoHost
	}
	action := protocol.Action{Name: name}
	if args != nil {
		data, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		action.Args = data
	}
	id := strconv.FormatUint(s.seq.Add(1), 10)
	waiter := make(chan protocol.Envelope, 1)
	p.mu.Lock()
	p.pending[id] = waiter
	if name == protocol.ActionComputer {
		p.watchTiming(ctx, id)
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := p.send(protocol.ActionRequest, id, action); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, protocol.HostActionTimeout(name))
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			if name == protocol.ActionComputer || name == protocol.ActionWindowPreview {
				_ = p.send(protocol.ActionCancel, id, nil)
			}
			return nil, ctx.Err()
		case <-p.ctx.Done():
			return nil, ErrNoHost
		case e := <-waiter:
			if e.Type == protocol.ActionReady {
				if name != protocol.ActionComputer {
					return nil, errors.New("unexpected input review")
				}
				recheck, err := inputgate.BeforeDispatch(ctx)
				if err != nil {
					_ = p.send(protocol.ActionCancel, id, nil)
					return nil, err
				}
				reply := protocol.ActionCommit
				if recheck {
					reply = protocol.ActionRecheck
				}
				if err := p.send(reply, id, nil); err != nil {
					return nil, err
				}
				continue
			}
			if e.Error != "" {
				return nil, errors.New(e.Error)
			}
			return e.Payload, nil
		}
	}
}

func (p *peer) has(cap string) bool { return slices.Contains(p.capabilities, cap) }

func (p *peer) send(kind, id string, payload any) error {
	e, err := protocol.Pack(kind, id, payload)
	if err != nil {
		return fmt.Errorf("encode %s: %w", kind, err)
	}
	return p.write(e)
}

func (p *peer) write(e protocol.Envelope) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
	defer cancel()
	return wsjson.Write(ctx, p.conn, e)
}

func (p *peer) binary(data []byte) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
	defer cancel()
	return p.conn.Write(ctx, websocket.MessageBinary, data)
}
