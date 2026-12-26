//go:build rustinterop

// Package interop_test exercises the production daemon using the shipping Go
// protocol and desktop facade. Run from apps/orbd after cargo build via
// go test -tags=rustinterop -count=1 ./tests/interop.
package interop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/orbclient"
)

type daemon struct {
	protocol.Endpoint
	exited  chan struct{}
	waitErr error
	stderr  bytes.Buffer
	dir     string
}

func newDaemonCommand(t *testing.T, home string) *exec.Cmd {
	t.Helper()
	exe, err := filepath.Abs("../../target/debug/orbd")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-data-dir", filepath.Join(home, "data"))
	cmd.Dir = home
	// No inherited credentials, provider configuration, user data, agents,
	// proxy, or fallback path. The tests never activate actual audio hardware.
	cmd.Env = []string{"HOME=" + home, "PATH=" + filepath.Join(home, "empty"), "TMPDIR=" + home, "LANG=en_US.UTF-8"}
	return cmd
}

func start(t *testing.T, home string) *daemon {
	t.Helper()
	d := &daemon{exited: make(chan struct{}), dir: filepath.Join(home, "data")}
	cmd := newDaemonCommand(t, home)
	cmd.Stderr = &d.stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("build target/debug/orbd before running the desktop protocol tests: %v", err)
	}
	go func() { d.waitErr = cmd.Wait(); close(d.exited) }()
	t.Cleanup(func() {
		select {
		case <-d.exited:
		default:
			_ = cmd.Process.Kill()
			<-d.exited
		}
		if t.Failed() {
			t.Logf("orbd stderr: %s", d.stderr.String())
		}
	})
	timeout := time.After(10 * time.Second)
	for {
		e, err := protocol.ReadEndpoint(d.dir)
		if err == nil && e.PID == cmd.Process.Pid {
			d.Endpoint = e
			break
		}
		select {
		case <-d.exited:
			t.Fatalf("orbd exited before discovery: %v", d.waitErr)
		case <-timeout:
			t.Fatalf("waiting for discovery: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	for path, perm := range map[string]os.FileMode{"": 0700, "orbd.lock": 0600, protocol.DiscoveryFile: 0600, "orb.db": 0600} {
		info, err := os.Lstat(filepath.Join(d.dir, path))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != perm || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("insecure mode for %q: %v", path, info.Mode())
		}
	}
	if d.Build.Path == "" || d.Build.Ino == 0 || d.Build.Size == 0 || d.Build.Mtime == 0 {
		t.Fatal("incomplete build identity")
	}
	return d
}

func (d *daemon) retire(t *testing.T, token, origin string, want int) bool {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", d.Port, protocol.LifecycleShutdown), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("retire: %d, want %d", resp.StatusCode, want)
	}
	if want != 200 {
		return false
	}
	var answer struct{ Shutdown *bool }
	if err = json.NewDecoder(resp.Body).Decode(&answer); err != nil || answer.Shutdown == nil {
		t.Fatalf("missing shutdown response: %v", err)
	}
	return *answer.Shutdown
}

func (d *daemon) shutdown(t *testing.T) {
	t.Helper()
	if !d.retire(t, d.Token, "", http.StatusOK) {
		t.Fatal("idle daemon refused shutdown")
	}
	select {
	case <-d.exited:
		if d.waitErr != nil {
			t.Fatal(d.waitErr)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("shutdown did not finish")
	}
	if _, err := os.Lstat(filepath.Join(d.dir, protocol.DiscoveryFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale discovery record")
	}
}

func greeting(t *testing.T, ctx context.Context, e protocol.Endpoint, version int, token string, rejected bool) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(ctx, e.URL(), &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	c.SetReadLimit(protocol.MaxMessage)
	hello, err := protocol.Pack(protocol.Hello, "", protocol.Greeting{Version: version, Token: token, Client: "orb-desktop",
		Capabilities: []string{protocol.CapabilityActions, protocol.CapabilityInputGate, "unknown.feature"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = wsjson.Write(ctx, c, hello); err != nil {
		t.Fatal(err)
	}
	var welcome protocol.Envelope
	err = wsjson.Read(ctx, c, &welcome)
	if rejected {
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Fatalf("expected policy close, received %s, err %v", welcome.Type, err)
		}
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	g, err := protocol.Decode[protocol.Greeting](welcome)
	if err != nil || welcome.Type != protocol.Welcome || g.Version != protocol.Version || g.Token != "" ||
		!slices.Equal(g.Capabilities, []string{protocol.CapabilityActions, protocol.CapabilityInputGate}) {
		t.Fatalf("incompatible welcome: %v", err)
	}
	var snap protocol.Envelope
	if err = wsjson.Read(ctx, c, &snap); err != nil {
		t.Fatal(err)
	}
	state, err := protocol.Decode[application.State](snap)
	if err != nil || snap.Type != protocol.StateSnapshot || state.Daemon.State != application.Ready || state.Settings.Language != application.English {
		t.Fatalf("missing initial desktop snapshot (%s): %v", snap.Type, err)
	}
	return c
}

func TestLeaseAuthAndBusyLifecycle(t *testing.T) {
	home := t.TempDir()
	d := start(t, home)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	second := newDaemonCommand(t, home)
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	duplicate := make(chan error, 1)
	go func() { duplicate <- second.Wait() }()
	select {
	case err := <-duplicate:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		_ = second.Process.Kill()
		<-duplicate
		t.Fatal("second process did not release the occupied directory")
	}
	if next, err := protocol.ReadEndpoint(d.dir); err != nil || next != d.Endpoint {
		t.Fatal("duplicate process displaced the lock holder")
	}
	d.retire(t, "invalid", "", http.StatusUnauthorized)
	d.retire(t, d.Token, "https://example.invalid", http.StatusForbidden)
	greeting(t, ctx, d.Endpoint, protocol.Version, "invalid", true)
	greeting(t, ctx, d.Endpoint, protocol.Version+1, d.Token, true)
	c := greeting(t, ctx, d.Endpoint, protocol.Version, d.Token, false)
	greeting(t, ctx, d.Endpoint, protocol.Version, d.Token, true)
	next := func(kind string) protocol.Envelope {
		t.Helper()
		for {
			var env protocol.Envelope
			if err := wsjson.Read(ctx, c, &env); err != nil {
				t.Fatal(err)
			}
			switch env.Type {
			case protocol.StateSnapshot, protocol.Levels:
				continue
			case kind:
				return env
			default:
				t.Fatalf("unexpected %s (waiting for %s)", env.Type, kind)
			}
		}
	}
	send := func(kind, id string, value any) {
		t.Helper()
		env, err := protocol.Pack(kind, id, value)
		if err != nil {
			t.Fatal(err)
		}
		if err = wsjson.Write(ctx, c, env); err != nil {
			t.Fatal(err)
		}
	}
	send(protocol.Command, "bad", protocol.Call{Method: "unknown"})
	if env := next(protocol.Result); env.ID != "bad" || env.Error == "" {
		t.Fatal("unknown command accepted or miscorrelated")
	}
	send(protocol.Command, "mic", protocol.Call{Method: "requestMicrophone"})
	req := next(protocol.ActionRequest)
	action, err := protocol.Decode[protocol.Action](req)
	if err != nil || req.ID == "" || action.Name != "mic.request" {
		t.Fatal("unexpected host action")
	}
	if d.retire(t, d.Token, "", http.StatusOK) {
		t.Fatal("retired during active host action")
	}
	send(protocol.ActionResult, "stale", nil)
	send(protocol.ActionResult, req.ID, nil)
	if env := next(protocol.Result); env.ID != "mic" || env.Error != "" {
		t.Fatalf("bad action completion: %v", env.Error)
	}
	d.shutdown(t)
}

func eventually(t *testing.T, fn func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", description)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestDesktopUpdatesReconnectAndPersistence(t *testing.T) {
	home := t.TempDir()
	d := start(t, home)
	client := orbclient.New(orbclient.Options{Dir: d.dir})
	defer client.Disconnect()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	if err := client.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	if _, token, ok := client.SurfaceEndpoint(); !ok || token != d.Token {
		t.Fatal("desktop endpoint does not match discovery")
	}
	if err := client.UpdateSettings(func(s *application.Settings) {
		s.Language = application.SimplifiedChinese
		s.Visual = "off"
		s.Proactivity = application.Quiet
		s.Suggestions = []string{"Plan", "Notes"}
	}); err != nil {
		t.Fatal(err)
	}
	client.CompleteOnboarding()
	if err := client.EnablePlugin("orb.approval", false); err == nil {
		t.Fatal("disabled the approval gate")
	}
	if err := client.EnablePlugin("orb.lookout", false); err != nil {
		t.Fatal(err)
	}
	if err := client.ConfigurePlugin("orb.voice", json.RawMessage(`{"onset_ms":150}`)); err != nil {
		t.Fatal(err)
	}
	check := func() bool {
		snap := client.Snapshot()
		settings := snap.Settings
		if snap.Daemon.State != application.Ready || !snap.Onboarded || settings.Language != application.SimplifiedChinese ||
			settings.Visual != "off" || settings.Proactivity != application.Quiet || !slices.Equal(settings.Suggestions, []string{"Plan", "Notes"}) {
			return false
		}
		var voice, lookout bool
		for _, p := range snap.Plugins {
			if p.ID == "orb.lookout" {
				lookout = p.Status == domain.PluginOff
			}
			if p.ID == "orb.voice" && p.Settings != nil {
				var values map[string]any
				voice = json.Unmarshal(p.Settings.Values, &values) == nil && values["onset_ms"] == float64(150)
			}
		}
		return voice && lookout
	}
	eventually(t, check, "published settings and plugin changes")
	d.shutdown(t)
	d2 := start(t, home)
	if d2.Token == d.Token {
		t.Fatal("restart reused daemon token")
	}
	eventually(t, func() bool { _, token, ok := client.SurfaceEndpoint(); return ok && token == d2.Token }, "automatic reconnect")
	eventually(t, check, "restored settings, onboarding and built-in plugin state")
	d2.shutdown(t)
}
