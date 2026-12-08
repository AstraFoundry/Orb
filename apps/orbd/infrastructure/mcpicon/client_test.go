package mcpicon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("ORB_MCP_STDIO_HELPER") == "1" {
		runStdioHelper()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestInitializeStreamable(t *testing.T) {
	var sawSession bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("mcp auth = %q", r.Header.Get("Authorization"))
		}
		var msg struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Errorf("decode: %v", err)
			return
		}
		if msg.Method == "notifications/initialized" {
			if r.Header.Get("Mcp-Session-Id") != "sess-1" {
				t.Errorf("session = %q", r.Header.Get("Mcp-Session-Id"))
			}
			sawSession = true
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if msg.Method != "initialize" {
			t.Errorf("method %s", msg.Method)
		}
		w.Header().Set("Mcp-Session-Id", "sess-1")
		_ = json.NewEncoder(w).Encode(initResult(dataPNG(t), "light"))
	}))
	defer srv.Close()
	icons, err := Initialize(context.Background(), Endpoint{
		ID: "remote", Transport: "http", URL: srv.URL,
		Headers: map[string]string{"Authorization": "Bearer test-token"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawSession || len(icons) != 1 || icons[0].Theme != "light" || icons[0].Sizes[0] != "16x16" {
		t.Fatalf("session %v icons %+v", sawSession, icons)
	}
}

func TestInitializeSSE(t *testing.T) {
	result, err := json.Marshal(initResult(dataPNG(t), "dark"))
	if err != nil {
		t.Fatal(err)
	}
	posted := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: endpoint\ndata: /message\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-posted:
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", result)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("/message", func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&msg)
		if msg.Method == "initialize" {
			once.Do(func() { close(posted) })
		}
		w.WriteHeader(http.StatusAccepted)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	icons, err := Initialize(ctx, Endpoint{ID: "sse", Transport: "sse", URL: srv.URL + "/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(icons) != 1 || icons[0].Theme != "dark" || !strings.HasPrefix(icons[0].Src, "data:image/png;base64,") {
		t.Fatalf("icons = %+v", icons)
	}
}

func TestInitializeStdio(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	icons, err := Initialize(ctx, Endpoint{
		ID:        "stdio",
		Transport: "stdio",
		Command:   os.Args[0],
		Env:       map[string]string{"ORB_MCP_STDIO_HELPER": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(icons) != 1 || icons[0].Theme != "dark" || icons[0].MimeType != "image/png" {
		t.Fatalf("icons = %+v", icons)
	}
	got := Resolve(context.Background(), Source{Transport: "stdio"}, icons)
	if len(got) != 1 || got[0].Theme != "dark" || !strings.HasPrefix(got[0].Src, "data:image/png;base64,") {
		t.Fatalf("resolved = %+v", got)
	}
}

func initResult(src, theme string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"result": map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{},
			"serverInfo": map[string]any{
				"name": "demo", "version": "1",
				"icons": []map[string]any{{
					"src": src, "mimeType": "image/png", "sizes": []string{"16x16"}, "theme": theme,
				}},
			},
		},
	}
}

func dataPNG(t *testing.T) string {
	t.Helper()
	return dataOf("image/png", pngBytes(t, 2, 2))
}

func runStdioHelper() {
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	if err := png.Encode(&buf, img); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	payload, err := json.Marshal(initResult("data:image/png;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()), "dark"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var msg struct {
			Method string `json:"method"`
		}
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			_, _ = os.Stdout.Write(append(payload, '\n'))
			_ = os.Stdout.Sync()
		case "notifications/initialized":
			return
		}
	}
}
