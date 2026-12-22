// Package orbclient implements the desktop facade over the local daemon
// connection. Like Qwen-Live-Harness's daemon-connection.ts, it rediscovers
// the daemon on reconnect and waits for a fresh state before sending controls.
package orbclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"orb.local/core/application"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

var errDisconnected = errors.New("Orb is connecting to its daemon.")

type Options struct {
	Dir string
	// Start launches a detached daemon if no daemon can be reached.
	Start    func() error
	NewAudio func() application.AudioDuplex
	Action   func(context.Context, protocol.Action) (any, error)
	Logger   *slog.Logger
	// Packaged is true when this host is an app bundle. Development hosts
	// leave it false and never replace a running daemon.
	Packaged bool
	// Bundled is the orbd this host would start. BundledKnown is false when
	// that file could not be stated; the host then keeps whatever is running.
	Bundled      protocol.Build
	BundledKnown bool
	// Recheck is how often a stale daemon that still has live work is asked
	// again. Zero uses the default of five minutes.
	Recheck time.Duration
	// Retire overrides the lifecycle request. Tests use it. Production leaves it nil.
	Retire func(protocol.Endpoint) retireResult
}

type Client struct {
	opts   Options
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	first  chan struct{}
	next   atomic.Uint64

	mu       sync.Mutex
	peer     *connection
	endpoint protocol.Endpoint
	state    application.State
	levels   application.Levels
	subs     map[uint64]func()
	listen   *bool
}

type connection struct {
	ctx     context.Context
	conn    *websocket.Conn
	pending map[string]chan protocol.Envelope
	audio   hostAudio
}

var _ application.Orb = (*Client)(nil)

func New(opts Options) *Client {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		opts: opts, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		first: make(chan struct{}), subs: make(map[uint64]func()),
		state: application.State{Daemon: application.Dependency{State: application.Preparing, Progress: -1}},
	}
	go c.run()
	return c
}

func (c *Client) WaitReady(ctx context.Context) error {
	select {
	case <-c.first:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.ctx.Done():
		return errDisconnected
	}
}

func (c *Client) Disconnect() {
	c.cancel()
	<-c.done
}

func (c *Client) Snapshot() application.State {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Snapshots are replaced atomically. Like the remote State, published
	// slices belong to the snapshot and are read-only to callers.
	return c.state
}

// SurfaceEndpoint returns the base URL and token of the connected daemon's
// /surface routes, and false while disconnected.
func (c *Client) SurfaceEndpoint() (baseURL string, token string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peer == nil || c.endpoint.Port == 0 {
		return "", "", false
	}
	return "http://127.0.0.1:" + strconv.Itoa(c.endpoint.Port), c.endpoint.Token, true
}

func (c *Client) Levels() application.Levels {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.levels
}

func (c *Client) Subscribe(fn func()) func() {
	id := c.next.Add(1)
	c.mu.Lock()
	c.subs[id] = fn
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.subs, id)
		c.mu.Unlock()
	}
}

func (c *Client) changed() {
	c.mu.Lock()
	callbacks := make([]func(), 0, len(c.subs))
	for _, fn := range c.subs {
		callbacks = append(callbacks, fn)
	}
	c.mu.Unlock()
	for _, fn := range callbacks {
		fn()
	}
}

func (c *Client) run() {
	defer close(c.done)
	backoff := 100 * time.Millisecond
	var lastStart time.Time
	var reported bool
	for c.ctx.Err() == nil {
		err := c.connect()
		if err != nil && c.ctx.Err() == nil {
			if !reported {
				c.opts.Logger.Warn("daemon connection unavailable", "err", err)
				reported = true
			}
			// A live daemon can reject a lease or protocol version. Startup
			// only follows discovery or transport failure before authentication.
			var connectErr *unreachable
			if c.opts.Start != nil && errors.As(err, &connectErr) && time.Since(lastStart) >= 5*time.Second {
				lastStart = time.Now()
				if err := c.opts.Start(); err != nil {
					c.opts.Logger.Warn("daemon could not start", "err", err)
				}
			}
		} else {
			backoff = 100 * time.Millisecond
			reported = false
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(backoff):
			backoff = min(backoff*2, 2*time.Second)
		}
	}
}

type unreachable struct{ error }

func (c *Client) connect() error {
	endpoint, err := protocol.ReadEndpoint(c.opts.Dir)
	if err != nil {
		return &unreachable{err}
	}
	recheck := false
	switch protocol.DecideRecycle(c.opts.Packaged, endpoint.Build, c.opts.Bundled, c.opts.BundledKnown) {
	case protocol.RecycleStale:
		switch c.retire(endpoint) {
		case retireGone:
			c.opts.Logger.Info("replaced a stale daemon")
			return &unreachable{errors.New("replaced a stale Orb daemon")}
		case retireBusy:
			c.opts.Logger.Info("stale daemon still has live work")
			recheck = true
		default:
			c.opts.Logger.Info("keeping a stale daemon whose idle state could not be verified")
		}
	case protocol.RecycleUnverified:
		c.opts.Logger.Info("keeping the running daemon; its build could not be compared")
	}
	setup, cancelSetup := context.WithTimeout(c.ctx, 3*time.Second)
	defer cancelSetup()
	// The local endpoint must bypass proxy environment variables.
	dial := websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{}}}
	conn, _, err := websocket.Dial(setup, endpoint.URL(), &dial)
	if err != nil {
		return &unreachable{err}
	}
	defer conn.CloseNow()
	conn.SetReadLimit(protocol.MaxMessage)
	hello, err := protocol.Pack(protocol.Hello, "", protocol.Greeting{
		Version: protocol.Version, Token: endpoint.Token, Client: "orb-desktop",
		Capabilities: []string{protocol.CapabilityAudio, protocol.CapabilityReceipts, protocol.CapabilityActions, protocol.CapabilityInputGate},
	})
	if err != nil {
		return err
	}
	if err := wsjson.Write(setup, conn, hello); err != nil {
		return err
	}
	var welcome, snapshot protocol.Envelope
	if err := wsjson.Read(setup, conn, &welcome); err != nil {
		return err
	}
	greeting, err := protocol.Decode[protocol.Greeting](welcome)
	if err != nil || welcome.Type != protocol.Welcome || greeting.Version != protocol.Version {
		return fmt.Errorf("incompatible Orb daemon")
	}
	if err := wsjson.Read(setup, conn, &snapshot); err != nil {
		return err
	}
	state, err := protocol.Decode[application.State](snapshot)
	if err != nil || snapshot.Type != protocol.StateSnapshot {
		return fmt.Errorf("missing initial Orb state")
	}
	cancelSetup()
	ctx, cancel := context.WithCancel(c.ctx)
	p := &connection{ctx: ctx, conn: conn, pending: make(map[string]chan protocol.Envelope)}
	p.audio.peer = p
	p.audio.newAudio = c.opts.NewAudio

	c.mu.Lock()
	c.peer = p
	c.endpoint = endpoint
	state.Daemon = application.Dependency{State: application.Ready, Progress: -1}
	c.state = state
	listen := c.listen
	c.mu.Unlock()
	if listen != nil {
		// Preserve this host's explicit microphone selection across restart,
		// before callers observe readiness.
		if err := p.send(protocol.Command, c.id(), protocol.Call{Method: "listen", Args: protocol.Args{On: *listen}}); err != nil {
			cancel()
			c.mu.Lock()
			if c.peer == p {
				c.peer = nil
			}
			c.mu.Unlock()
			return err
		}
	}
	select {
	case <-c.first:
	default:
		close(c.first)
	}
	c.changed()
	if recheck {
		go c.watchStale(ctx, cancel, endpoint)
	}
	var workers sync.WaitGroup
	workers.Go(p.audio.publishLevels)
	c.read(p, &workers)
	cancel()
	_ = conn.CloseNow()
	workers.Wait()
	p.audio.stop()
	c.mu.Lock()
	c.peer = nil
	c.endpoint = protocol.Endpoint{}
	c.levels = application.Levels{}
	c.state.Daemon = application.Dependency{State: application.NotReady, Progress: -1}
	c.mu.Unlock()
	c.changed()
	return nil
}

func (c *Client) read(p *connection, workers *sync.WaitGroup) {
	// A permission prompt can take minutes. Keep a blocked capture off the
	// microphone queue and never let it delay withdrawal of a preview.
	// Neither operation owns the pending input review or its dispatch gate.
	queue := func(size int) chan<- protocol.Envelope {
		ch := make(chan protocol.Envelope, size)
		workers.Go(func() { c.actions(p, ch) })
		return ch
	}
	actions, pictures, discards := queue(16), queue(1), queue(4)
	// Reviews cannot block the mic lane. Keep cancellation ordered with requests
	// even when speech interrupts before the worker goroutine starts.
	var activeID string
	var activeGrant chan bool
	var cancelStep context.CancelFunc
	defer func() {
		if cancelStep != nil {
			cancelStep()
		}
	}()

	for {
		kind, data, err := p.conn.Read(p.ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			pcm, err := protocol.DecodePCM(data, protocol.AudioOut)
			if err != nil {
				return
			}
			p.audio.play(pcm)
			continue
		}
		var e protocol.Envelope
		if err := json.Unmarshal(data, &e); err != nil {
			return
		}
		switch e.Type {
		case protocol.StateSnapshot:
			state, err := protocol.Decode[application.State](e)
			if err != nil {
				return
			}
			state.Daemon = application.Dependency{State: application.Ready, Progress: -1}
			c.mu.Lock()
			c.state = state
			c.mu.Unlock()
			c.changed()
		case protocol.Levels:
			levels, err := protocol.Decode[application.Levels](e)
			if err != nil {
				return
			}
			c.mu.Lock()
			c.levels = levels
			c.mu.Unlock()
		case protocol.Result:
			c.mu.Lock()
			waiter := p.pending[e.ID]
			c.mu.Unlock()
			if waiter != nil {
				select {
				case waiter <- e:
				default:
				}
			}
		case protocol.ActionCommit, protocol.ActionRecheck:
			if e.ID == activeID && activeGrant != nil {
				select {
				case activeGrant <- e.Type == protocol.ActionRecheck:
				default:
				}
			}
		case protocol.ActionCancel:
			if e.ID == activeID && cancelStep != nil {
				cancelStep()
			}
		case protocol.ActionRequest:
			a, err := protocol.Decode[protocol.Action](e)
			if err == nil && (a.Name == protocol.ActionComputer || a.Name == protocol.ActionWindowPreview) && c.opts.Action != nil {
				if cancelStep != nil {
					cancelStep()
				}
				stepCtx, cancel := context.WithTimeout(p.ctx, protocol.HostActionTimeout(a.Name))
				grant := make(chan bool, 1)
				activeID, cancelStep, activeGrant = e.ID, cancel, grant
				go func(id string) {
					stepCtx = inputgate.With(stepCtx, func(ctx context.Context) (bool, error) {
						ready, err := protocol.Pack(protocol.ActionReady, id, nil)
						if err != nil {
							return false, err
						}
						if err := p.write(ready); err != nil {
							return false, err
						}
						select {
						case again := <-grant:
							return again, ctx.Err()
						case <-ctx.Done():
							return false, ctx.Err()
						}
					})
					defer cancel()
					result, err := c.opts.Action(stepCtx, a)
					reply, packErr := protocol.Pack(protocol.ActionResult, id, result)
					if err != nil || packErr != nil {
						reply = protocol.Envelope{Type: protocol.ActionResult, ID: id, Error: "Computer step unavailable."}
					}
					if p.write(reply) != nil {
						_ = p.conn.CloseNow()
					}
				}(e.ID)
				continue
			}
			dst := actions
			switch a.Name {
			case protocol.ActionWarmWindow, protocol.ActionComputerFrame:
				dst = pictures
			case protocol.ActionDiscardInk:
				dst = discards
			}
			select {
			case dst <- e:
			default:
				return
			}
		case protocol.PlaybackBegin, protocol.PlaybackEnd, protocol.PlaybackFlush:
			meta, err := protocol.Decode[protocol.Playback](e)
			if err != nil {
				return
			}
			p.audio.control(e.Type, meta)
		case protocol.PlaybackGain:
			level, err := protocol.Decode[protocol.PlaybackLevel](e)
			if err != nil {
				return
			}
			p.audio.setGain(level.Gain)
		}
	}
}

func (c *Client) actions(p *connection, actions <-chan protocol.Envelope) {
	for {
		select {
		case <-p.ctx.Done():
			return
		case e := <-actions:
			if p.ctx.Err() != nil {
				return
			}
			a, err := protocol.Decode[protocol.Action](e)
			var result any
			if err == nil {
				ctx, cancel := context.WithTimeout(p.ctx, protocol.HostActionTimeout(a.Name))
				switch a.Name {
				case "mic.start":
					err = p.audio.start(ctx)
				case "mic.stop":
					p.audio.stop()
				case "mic.request":
					err = p.audio.request(ctx)
				default:
					if c.opts.Action == nil {
						err = fmt.Errorf("unsupported host action")
					} else {
						result, err = c.opts.Action(ctx, a)
					}
				}
				cancel()
			}
			reply, packErr := protocol.Pack(protocol.ActionResult, e.ID, result)
			if packErr != nil {
				err = packErr
			}
			if err != nil {
				reply.Error = err.Error()
			}
			if err := p.write(reply); err != nil {
				_ = p.conn.CloseNow()
				return
			}
		}
	}
}

func (c *Client) id() string { return strconv.FormatUint(c.next.Add(1), 10) }

func (c *Client) call(ctx context.Context, method string, args protocol.Args, result any) error {
	return c.callTimeout(ctx, 30*time.Second, method, args, result)
}

func (c *Client) callTimeout(ctx context.Context, timeout time.Duration, method string, args protocol.Args, result any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	id := c.id()
	waiter := make(chan protocol.Envelope, 1)
	c.mu.Lock()
	p := c.peer
	if p == nil {
		c.mu.Unlock()
		return errDisconnected
	}
	p.pending[id] = waiter
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(p.pending, id)
		c.mu.Unlock()
	}()
	if err := p.send(protocol.Command, id, protocol.Call{Method: method, Args: args}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.ctx.Done():
		return errDisconnected
	case reply := <-waiter:
		if reply.Error != "" {
			return errors.New(reply.Error)
		}
		if result != nil {
			return json.Unmarshal(reply.Payload, result)
		}
		return nil
	}
}

func (p *connection) send(kind, id string, value any) error {
	e, err := protocol.Pack(kind, id, value)
	if err != nil {
		return err
	}
	return p.write(e)
}

func (p *connection) write(e protocol.Envelope) error {
	ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
	defer cancel()
	return wsjson.Write(ctx, p.conn, e)
}
