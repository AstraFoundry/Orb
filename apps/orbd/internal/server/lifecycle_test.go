package server_test

import (
	"io"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"orb.local/core/protocol"
)

type shutdownGate struct {
	mu    sync.Mutex
	busy  bool
	exits chan struct{}
	once  sync.Once
}

func (g *shutdownGate) PrepareShutdown() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.busy
}

func (g *shutdownGate) Exit() {
	g.once.Do(func() { close(g.exits) })
}

func TestShutdownIfIdleAuthAndBusyBoundaries(t *testing.T) {
	dir := t.TempDir()
	srv, _ := start(t, dir, "voice")
	gate := &shutdownGate{busy: true, exits: make(chan struct{})}
	srv.Shutdown = gate
	url := shutdownURL(t, dir)

	if status := postShutdown(t, url, ""); status != http.StatusUnauthorized {
		t.Fatalf("missing token status %d", status)
	}
	if status := postShutdown(t, url, srv.Token+"nope"); status != http.StatusUnauthorized {
		t.Fatalf("wrong token status %d", status)
	}
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+srv.Token)
	req.Header.Set("Origin", "https://evil.example")
	response, err := lifecycleClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("origin status %d", response.StatusCode)
	}
	get, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	get.Header.Set("Authorization", "Bearer "+srv.Token)
	response, err = lifecycleClient().Do(get)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("method status %d", response.StatusCode)
	}

	body := postShutdownBody(t, url, srv.Token)
	if body != "{\"shutdown\":false}\n" {
		t.Fatalf("busy body %q", body)
	}
	select {
	case <-gate.exits:
		t.Fatal("busy daemon exited")
	case <-time.After(50 * time.Millisecond):
	}

	gate.mu.Lock()
	gate.busy = false
	gate.mu.Unlock()
	body = postShutdownBody(t, url, srv.Token)
	if body != "{\"shutdown\":true}\n" {
		t.Fatalf("idle body %q", body)
	}
	select {
	case <-gate.exits:
	case <-time.After(time.Second):
		t.Fatal("idle daemon did not exit")
	}

	plainDir := t.TempDir()
	plain, _ := start(t, plainDir, "plain")
	if status := postShutdown(t, shutdownURL(t, plainDir), plain.Token); status != http.StatusNotFound {
		t.Fatalf("legacy status %d", status)
	}
}

func shutdownURL(t *testing.T, dir string) string {
	t.Helper()
	endpoint, err := protocol.ReadEndpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	return "http://127.0.0.1:" + strconv.Itoa(endpoint.Port) + protocol.LifecycleShutdown
}

func lifecycleClient() *http.Client {
	return &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
}

func postShutdown(t *testing.T, url, token string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := lifecycleClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

func postShutdownBody(t *testing.T, url, token string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := lifecycleClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %s", response.StatusCode, body)
	}
	return string(body)
}
