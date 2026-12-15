package server_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/application"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/orbclient"
	"orb.local/orbd/internal/server"
)

func TestHostReconnectsAndRestoresListening(t *testing.T) {
	dir := t.TempDir()
	create := make(chan struct{})
	var attempts atomic.Int32
	var stopped atomic.Int32
	client := orbclient.New(orbclient.Options{
		Dir: dir,
		Start: func() error {
			attempts.Add(1)
			select {
			case create <- struct{}{}:
			default:
			}
			return nil
		},
		NewAudio: func() application.AudioDuplex { return &device{stopped: &stopped} },
	})
	t.Cleanup(client.Disconnect)
	client.Listen(true)
	await(t, create)
	first, closeFirst := start(t, dir, "first")
	wait(t, func() bool { return client.Snapshot().Settings.Voice == "first" && first.Orb.Levels().Mic.Level > 0 })
	closeFirst()
	wait(t, func() bool { return client.Snapshot().Daemon.State == application.NotReady })
	second, _ := start(t, dir, "second")
	wait(t, func() bool { return client.Snapshot().Settings.Voice == "second" && second.Orb.Levels().Mic.Level > 0 })
	if attempts.Load() < 1 || stopped.Load() < 1 {
		t.Fatalf("start requests %d, closed devices %d", attempts.Load(), stopped.Load())
	}
}

func TestReturnGestureIsNotReplayedOnReconnect(t *testing.T) {
	dir := t.TempDir()
	first, closeFirst := start(t, dir, "first")
	client := orbclient.New(orbclient.Options{Dir: dir, NewAudio: func() application.AudioDuplex { return &device{} }})
	t.Cleanup(client.Disconnect)
	wait(t, func() bool { return client.Snapshot().Settings.Voice == "first" })
	client.ListenWithBriefing()
	wait(t, func() bool { return first.Orb.Levels().Mic.Level > 0 })
	if first.Orb.(*engine).invitations.Load() != 1 {
		t.Fatal("explicit gesture missing")
	}
	closeFirst()
	wait(t, func() bool { return client.Snapshot().Daemon.State == application.NotReady })
	second, _ := start(t, dir, "second")
	wait(t, func() bool { return second.Orb.Levels().Mic.Level > 0 })
	if second.Orb.(*engine).invitations.Load() != 0 {
		t.Fatal("replayed a voice opening")
	}
}

func TestAudioRequiresDrainAndDisconnectCancels(t *testing.T) {
	dir := t.TempDir()
	s, _ := start(t, dir, "voice")
	d := &device{}
	c := orbclient.New(orbclient.Options{
		Dir:      dir,
		NewAudio: func() application.AudioDuplex { return d },
		Action: func(_ context.Context, a protocol.Action) (any, error) {
			return a.Name, nil
		},
	})
	t.Cleanup(c.Disconnect)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	c.Listen(true)
	wait(t, func() bool { return s.Orb.Levels().Mic.Level > 0 })
	raw, err := s.Action(ctx, "screen.snapshot", nil)
	var action string
	if err != nil || json.Unmarshal(raw, &action) != nil || action != "screen.snapshot" {
		t.Fatalf("screen action: %s, %v", raw, err)
	}
	s.Audio.Play([]float32{0.5, -0.5})
	done := make(chan error, 1)
	go func() { done <- s.Audio.WaitPlayback(ctx) }()
	wait(t, d.Playing)
	select {
	case err := <-done:
		t.Fatalf("acknowledged before drain: %v", err)
	case <-time.After(75 * time.Millisecond):
	}
	d.Flush()
	if err := await(t, done); err != nil {
		t.Fatal(err)
	}

	s.Audio.Play([]float32{0.25})
	go func() { done <- s.Audio.WaitPlayback(ctx) }()
	wait(t, d.Playing)
	c.Disconnect()
	if err := await(t, done); err == nil {
		t.Fatal("disconnected playback was acknowledged")
	}
}

func TestDisconnectLeavesTheDaemonPublished(t *testing.T) {
	dir := t.TempDir()
	start(t, dir, "voice")
	client := orbclient.New(orbclient.Options{Dir: dir, NewAudio: func() application.AudioDuplex { return &device{} }})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	client.Disconnect()
	if _, err := protocol.ReadEndpoint(dir); err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeRejectsForeignHosts(t *testing.T) {
	dir := t.TempDir()
	start(t, dir, "voice")
	endpoint, err := protocol.ReadEndpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, tc := range []struct {
		token   string
		version int
		origin  string
	}{
		{"invalid", protocol.Version, ""},
		{endpoint.Token, protocol.Version + 1, ""},
		{endpoint.Token, protocol.Version, "https://example.org"},
	} {
		conn, response, err := websocket.Dial(ctx, endpoint.URL(), &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": optional(tc.origin)},
		})
		if tc.origin != "" {
			if err == nil {
				conn.CloseNow()
				t.Fatal("accepted a web origin")
			}
			if response == nil || response.StatusCode != http.StatusForbidden {
				t.Fatalf("unexpected origin response: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		hello, err := protocol.Pack(protocol.Hello, "", protocol.Greeting{Token: tc.token, Version: tc.version})
		if err != nil {
			t.Fatal(err)
		}
		_ = wsjson.Write(ctx, conn, hello)
		_, _, err = conn.Read(ctx)
		_ = conn.CloseNow()
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Fatalf("expected policy rejection, got %v", err)
		}
	}
}

func optional(value string) []string {
	if value == "" {
		return nil
	}
	return []string{value}
}

func start(t *testing.T, dir, voice string) (*server.Server, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var token [32]byte
	rand.Read(token[:])
	s := &server.Server{Context: ctx, Token: hex.EncodeToString(token[:])}
	s.Audio = &server.Audio{Server: s}
	s.Orb = &engine{audio: s.Audio, voice: voice}
	http := httptest.NewServer(s)
	e := protocol.Endpoint{Port: http.Listener.Addr().(*net.TCPAddr).Port, PID: 1, Token: s.Token}
	var once sync.Once
	close := func() {
		once.Do(func() {
			cancel()
			http.Close()
			s.Close()
		})
	}
	t.Cleanup(close)
	if err := e.Publish(dir); err != nil {
		t.Fatal(err)
	}
	return s, close
}

func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(6 * time.Second):
		t.Fatal("channel timed out")
		var zero T
		return zero
	}
}

func wait(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}

type engine struct {
	application.Orb
	audio       *server.Audio
	voice       string
	invitations atomic.Int32
}

func (e *engine) Snapshot() application.State {
	return application.State{Settings: application.Settings{Voice: e.voice}}
}
func (e *engine) Subscribe(func()) func()    { return func() {} }
func (e *engine) Levels() application.Levels { return e.audio.Levels() }

func (e *engine) ListenWithBriefing() {
	e.invitations.Add(1)
	e.Listen(true)
}

func (e *engine) Listen(on bool) {
	if on {
		_ = e.audio.Start(context.Background(), func([]float32) {})
	}
}

type device struct {
	playing atomic.Bool
	stopped *atomic.Int32
}

func (d *device) Start(_ context.Context, capture func([]float32)) error {
	capture(make([]float32, 320))
	return nil
}
func (d *device) Stop() error {
	if d.stopped != nil {
		d.stopped.Add(1)
	}
	return nil
}
func (d *device) Play([]float32) { d.playing.Store(true) }
func (d *device) Flush()         { d.playing.Store(false) }
func (d *device) Playing() bool  { return d.playing.Load() }
func (d *device) Levels() application.Levels {
	return application.Levels{Mic: application.Meter{Level: 0.2}}
}
