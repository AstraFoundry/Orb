package orbclient

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/application"
	"orb.local/core/protocol"
)

func appBuild(ino uint64) protocol.Build {
	return protocol.Build{
		Version: "0.1.0",
		Path:    "/Applications/Orb.app/Contents/Resources/orbd",
		Dev:     1, Ino: ino, Size: 100, Mtime: 50,
	}
}

func scriptedDaemon(t *testing.T, build protocol.Build) string {
	t.Helper()
	token := strings.Repeat("ab", 32)
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.Path {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		var hello protocol.Envelope
		err = wsjson.Read(ctx, conn, &hello)
		cancel()
		if err != nil {
			return
		}
		welcome, err := protocol.Pack(protocol.Welcome, "", protocol.Greeting{
			Version: protocol.Version, Daemon: "orbd", Capabilities: []string{},
		})
		if err != nil || wsjson.Write(r.Context(), conn, welcome) != nil {
			return
		}
		snap, err := protocol.Pack(protocol.StateSnapshot, "", application.State{})
		if err != nil || wsjson.Write(r.Context(), conn, snap) != nil {
			return
		}
		<-hold
	}))
	t.Cleanup(func() {
		close(hold)
		srv.Close()
	})
	dir := t.TempDir()
	endpoint := protocol.Endpoint{
		Port: srv.Listener.Addr().(*net.TCPAddr).Port, Token: token, PID: os.Getpid(), Build: build,
	}
	if err := endpoint.Publish(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func host(t *testing.T, dir string, opts Options) *Client {
	t.Helper()
	if opts.Dir == "" {
		opts.Dir = dir
	}
	client := New(opts)
	t.Cleanup(client.Disconnect)
	return client
}

func waitReady(t *testing.T, client *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentPackagedDaemonBecomesReady(t *testing.T) {
	build := appBuild(7)
	dir := scriptedDaemon(t, build)
	client := host(t, dir, Options{
		Packaged: true, Bundled: build, BundledKnown: true,
		Retire: func(protocol.Endpoint) retireResult {
			t.Error("retired the current daemon")
			return retireGone
		},
		Start: func() error {
			t.Error("started a second daemon")
			return nil
		},
	})
	waitReady(t, client)
}

func TestUnpackagedHostDoesNotReplaceADifferentBinary(t *testing.T) {
	dir := scriptedDaemon(t, appBuild(7))
	client := host(t, dir, Options{
		Packaged: false, Bundled: appBuild(8), BundledKnown: true,
		Retire: func(protocol.Endpoint) retireResult {
			t.Error("development host retired a daemon")
			return retireGone
		},
	})
	waitReady(t, client)
}

func TestPartialStampIsKept(t *testing.T) {
	running := appBuild(7)
	running.Ino = 0
	dir := scriptedDaemon(t, running)
	client := host(t, dir, Options{
		Packaged: true, Bundled: appBuild(8), BundledKnown: true,
		Retire: func(protocol.Endpoint) retireResult {
			t.Error("retired a daemon with a partial stamp")
			return retireGone
		},
	})
	waitReady(t, client)
}

func TestUnstatedBundleIsKept(t *testing.T) {
	dir := scriptedDaemon(t, appBuild(7))
	client := host(t, dir, Options{
		Packaged: true, BundledKnown: false,
		Retire: func(protocol.Endpoint) retireResult {
			t.Error("retired a daemon without a bundled file to compare")
			return retireGone
		},
	})
	waitReady(t, client)
}

func TestLegacyDaemonThatCannotReportIdleIsAdopted(t *testing.T) {
	dir := scriptedDaemon(t, protocol.Build{})
	var asked atomic.Int32
	client := host(t, dir, Options{
		Packaged: true, Bundled: appBuild(8), BundledKnown: true,
		Retire: func(protocol.Endpoint) retireResult {
			asked.Add(1)
			return retireUnknown
		},
		Start: func() error {
			t.Error("started a second daemon while the legacy one was still serving")
			return nil
		},
	})
	waitReady(t, client)
	if asked.Load() != 1 {
		t.Fatalf("retire calls = %d", asked.Load())
	}
}

func TestStaleIdleDaemonIsReplacedBeforeUse(t *testing.T) {
	dir := scriptedDaemon(t, appBuild(7))
	started := make(chan struct{}, 1)
	client := host(t, dir, Options{
		Packaged: true, Bundled: appBuild(8), BundledKnown: true,
		Retire: func(protocol.Endpoint) retireResult { return retireGone },
		Start: func() error {
			select {
			case started <- struct{}{}:
			default:
			}
			return nil
		},
	})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stale idle daemon was not replaced")
	}
	_ = client
}

func TestStaleBusyDaemonIsKeptThenReplaced(t *testing.T) {
	dir := scriptedDaemon(t, appBuild(7))
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	client := host(t, dir, Options{
		Packaged: true, Bundled: appBuild(9), BundledKnown: true,
		Recheck: 20 * time.Millisecond,
		Retire: func(protocol.Endpoint) retireResult {
			if calls.Add(1) == 1 {
				return retireBusy
			}
			return retireGone
		},
		Start: func() error {
			select {
			case started <- struct{}{}:
			default:
			}
			return nil
		},
	})
	waitReady(t, client)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("busy daemon was not replaced after it became idle")
	}
	if calls.Load() < 2 {
		t.Fatalf("retire calls = %d", calls.Load())
	}
}

func TestRetireLiveBoundaries(t *testing.T) {
	previous := retireWait
	retireWait = 40 * time.Millisecond
	t.Cleanup(func() { retireWait = previous })

	token := strings.Repeat("cd", 32)
	var mode atomic.Value
	mode.Store("missing")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.LifecycleShutdown {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		switch mode.Load() {
		case "missing":
			http.NotFound(w, r)
		case "busy":
			_ = json.NewEncoder(w).Encode(map[string]bool{"shutdown": false})
		case "idle":
			_ = json.NewEncoder(w).Encode(map[string]bool{"shutdown": true})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	endpoint := protocol.Endpoint{
		Port: srv.Listener.Addr().(*net.TCPAddr).Port, Token: token, PID: os.Getpid(),
	}
	if err := endpoint.Publish(dir); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	client := &Client{opts: Options{Dir: dir}, ctx: ctx}

	if got := client.retireLive(endpoint); got != retireUnknown {
		t.Fatalf("missing route = %v", got)
	}
	mode.Store("busy")
	if got := client.retireLive(endpoint); got != retireBusy {
		t.Fatalf("busy = %v", got)
	}
	mode.Store("idle")
	started := time.Now()
	if got := client.retireLive(endpoint); got != retireUnknown {
		t.Fatalf("daemon that stayed up = %v", got)
	}
	if time.Since(started) < 30*time.Millisecond {
		t.Fatal("did not wait for a daemon that agreed to exit and stayed up")
	}
	endpoint.PID = unusedPID(t)
	if err := endpoint.Publish(dir); err != nil {
		t.Fatal(err)
	}
	if got := client.retireLive(endpoint); got != retireGone {
		t.Fatalf("exited daemon = %v", got)
	}
}

func unusedPID(t *testing.T) int {
	t.Helper()
	for pid := 1 << 20; pid < 1<<20+200; pid++ {
		if processGone(pid) {
			return pid
		}
	}
	t.Fatal("no unused pid")
	return 0
}
