package wire

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/llm"
)

func TestSSEFraming(t *testing.T) {
	var events []string
	err := SSE(strings.NewReader(": keepalive\r\nevent: value\r\ndata: first\r\ndata: second\r\n\r\ndata: finish"), func(data []byte) (bool, error) {
		events = append(events, string(data))
		return string(data) == "finish", nil
	})
	if err != nil || len(events) != 2 || events[0] != "first\nsecond" {
		t.Fatalf("SSE framing = %q, %v", events, err)
	}
}

type testSecrets struct{}

func (testSecrets) Lookup(context.Context, string) (string, error) { return "fake-credential", nil }

func TestStreamCancelsHTTPAndClosesChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exited := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(exited)
		fmt.Fprint(w, "data: start\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	url, err := Endpoint(srv.URL, "", "", "/stream")
	if err != nil {
		t.Fatal(err)
	}
	out, err := (Client{HTTP: srv.Client()}).Stream(ctx, llm.Profile{}, url, nil, "Authorization", nil, func(reader io.Reader, send func(llm.Delta) bool) error {
		return SSE(reader, func(data []byte) (bool, error) { return !send(llm.Delta{Text: string(data)}), nil })
	})
	if err != nil {
		t.Fatal(err)
	}
	if first := <-out; first.Text != "start" {
		t.Fatalf("first stream event: %+v", first)
	}
	cancel()
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("provider request kept running after cancellation")
	}
	if _, ok := <-out; ok {
		t.Fatal("cancelled model stream emitted another delta")
	}
}

func TestHTTPFailuresDoNotExposeCredentialsOrFollowRedirects(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Store(true)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, r.Header.Get("x-api-key"))
		}
	}))
	defer server.Close()
	c := Client{HTTP: server.Client(), Secrets: testSecrets{}}
	for _, path := range []string{"/redirect", "/unauthorized"} {
		u, err := Endpoint(server.URL, "", "", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Stream(context.Background(), llm.Profile{KeyRef: "known"}, u, nil, "x-api-key", nil,
			func(io.Reader, func(llm.Delta) bool) error { return errors.New("unexpected decoding") })
		if err == nil || strings.Contains(err.Error(), "fake-credential") || followed.Load() {
			t.Fatalf("unexpected HTTP failure for %s: %v", path, err)
		}
	}
}
