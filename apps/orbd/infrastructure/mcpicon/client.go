package mcpicon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	protocolVersion   = "2025-11-25"
	initializeTimeout = 15 * time.Second
	maxInitBytes      = 2 << 20
)

var errStop = errors.New("stop")

var mcpClient = &http.Client{
	Timeout: initializeTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// Initialize performs MCP initialize and returns serverInfo.icons.
// Errors stay generic so a command line or URL with a secret is not returned.
// A connector that is already connected should be registered on Registry
// instead of calling Initialize again.
func Initialize(ctx context.Context, ep Endpoint) ([]Declared, error) {
	switch strings.ToLower(strings.TrimSpace(ep.Transport)) {
	case "http", "remote":
		return initializeStreamable(ctx, ep)
	case "sse":
		return initializeSSE(ctx, ep)
	default:
		return initializeStdio(ctx, ep)
	}
}

func initBody() ([]byte, error) {
	return json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "orb", "version": "0.1.0"},
		},
	})
}

var initializedBody = []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

func initializeStreamable(ctx context.Context, ep Endpoint) ([]Declared, error) {
	if strings.TrimSpace(ep.URL) == "" {
		return nil, errors.New("mcp initialize: server did not start")
	}
	body, err := initBody()
	if err != nil {
		return nil, err
	}
	resp, err := postJSON(ctx, ep.URL, ep.Headers, "", body)
	if err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("mcp initialize: server did not start")
	}
	icons, err := readInitBody(resp)
	if err != nil {
		return nil, err
	}
	session := resp.Header.Get("Mcp-Session-Id")
	note, err := postJSON(ctx, ep.URL, ep.Headers, session, initializedBody)
	if note != nil && note.Body != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(note.Body, 4096))
		_ = note.Body.Close()
	}
	_ = err
	return icons, nil
}

func initializeSSE(ctx context.Context, ep Endpoint) ([]Declared, error) {
	if strings.TrimSpace(ep.URL) == "" {
		return nil, errors.New("mcp initialize: server did not start")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.URL, nil)
	if err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("MCP-Protocol-Version", protocolVersion)
	applyHeaders(req, ep.Headers)
	resp, err := mcpClient.Do(req)
	if err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("mcp initialize: server did not start")
	}
	var postURL string
	var icons []Declared
	found := false
	err = readSSE(resp.Body, func(ev sseEvent) error {
		if postURL == "" && ev.Event == "endpoint" && strings.TrimSpace(ev.Data) != "" {
			postURL = resolveEndpoint(ep.URL, ev.Data)
			body, mErr := initBody()
			if mErr != nil {
				return mErr
			}
			note, pErr := postJSON(ctx, postURL, ep.Headers, "", body)
			if note != nil && note.Body != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(note.Body, 4096))
				_ = note.Body.Close()
			}
			return pErr
		}
		got, ok, pErr := iconsFromPayload(json.RawMessage(ev.Data))
		if pErr != nil || !ok {
			return nil
		}
		icons = got
		found = true
		return errStop
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	if err != nil || !found {
		return nil, errors.New("mcp initialize: server did not start")
	}
	if postURL != "" {
		note, nErr := postJSON(ctx, postURL, ep.Headers, "", initializedBody)
		if note != nil && note.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(note.Body, 4096))
			_ = note.Body.Close()
		}
		_ = nErr
	}
	return icons, nil
}

func postJSON(ctx context.Context, endpoint string, headers map[string]string, session string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	applyHeaders(req, headers)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", protocolVersion)
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	return mcpClient.Do(req)
}

func applyHeaders(req *http.Request, headers map[string]string) {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := headers[key]
		if !safeHeader(key, value) {
			continue
		}
		req.Header.Set(key, value)
	}
}

func safeHeader(key, value string) bool {
	if key == "" || strings.ContainsAny(key, " \r\n\x00") || strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	return true
}

func readInitBody(resp *http.Response) ([]Declared, error) {
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		var icons []Declared
		found := false
		err := readSSE(resp.Body, func(ev sseEvent) error {
			got, ok, pErr := iconsFromPayload(json.RawMessage(ev.Data))
			if pErr != nil || !ok {
				return nil
			}
			icons = got
			found = true
			return errStop
		})
		if errors.Is(err, errStop) {
			err = nil
		}
		if err != nil || !found {
			return nil, errors.New("mcp initialize: server did not start")
		}
		return icons, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxInitBytes+1))
	if err != nil || len(body) > maxInitBytes {
		return nil, errors.New("mcp initialize: server did not start")
	}
	icons, ok, err := iconsFromPayload(body)
	if err != nil || !ok {
		return nil, errors.New("mcp initialize: server did not start")
	}
	return icons, nil
}

type sseEvent struct {
	Event string
	Data  string
}

func readSSE(r io.Reader, fn func(sseEvent) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxInitBytes)
	var event, data strings.Builder
	n := 0
	flush := func() error {
		if data.Len() == 0 && event.Len() == 0 {
			return nil
		}
		n++
		if n > 100 {
			return errors.New("mcp initialize: too many events")
		}
		err := fn(sseEvent{Event: event.String(), Data: strings.TrimSuffix(data.String(), "\n")})
		event.Reset()
		data.Reset()
		return err
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event.Reset()
			event.WriteString(value)
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return flush()
}

func resolveEndpoint(baseRaw, data string) string {
	base, err := url.Parse(baseRaw)
	if err != nil {
		return strings.TrimSpace(data)
	}
	ref, err := url.Parse(strings.TrimSpace(data))
	if err != nil {
		return strings.TrimSpace(data)
	}
	return base.ResolveReference(ref).String()
}

func iconsFromPayload(raw json.RawMessage) ([]Declared, bool, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, false, nil
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Result struct {
			ServerInfo struct {
				Icons []Declared `json:"icons"`
			} `json:"serverInfo"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, false, nil
	}
	if !idMatches(msg.ID) {
		return nil, false, nil
	}
	if msg.Error != nil {
		return nil, false, errors.New("mcp initialize: server did not start")
	}
	return msg.Result.ServerInfo.Icons, true, nil
}

func idMatches(raw json.RawMessage) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var n int
	if json.Unmarshal(raw, &n) == nil && n == 1 {
		return true
	}
	var s string
	return json.Unmarshal(raw, &s) == nil && s == "1"
}

func initializeStdio(ctx context.Context, ep Endpoint) ([]Declared, error) {
	if strings.TrimSpace(ep.Command) == "" {
		return nil, errors.New("mcp initialize: server did not start")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, initializeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ep.Command, ep.Args...)
	cmd.Env = overlayEnv(os.Environ(), ep.Env)
	cmd.Stderr = io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	defer func() {
		_ = stdin.Close()
		_ = killGroup(cmd)
		_ = cmd.Wait()
	}()
	body, err := initBody()
	if err != nil {
		return nil, err
	}
	if _, err := stdin.Write(append(body, '\n')); err != nil {
		return nil, errors.New("mcp initialize: server did not start")
	}
	icons, err := readStdio(stdout)
	if err != nil {
		return nil, err
	}
	_, _ = stdin.Write(append(append([]byte(nil), initializedBody...), '\n'))
	return icons, nil
}

func readStdio(r io.Reader) ([]Declared, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxInitBytes)
	for sc.Scan() {
		icons, ok, err := iconsFromPayload(sc.Bytes())
		if err != nil {
			return nil, err
		}
		if ok {
			return icons, nil
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		return nil, errors.New("mcp initialize: server did not start")
	}
	return nil, errors.New("mcp initialize: server did not start")
}

func overlayEnv(base []string, extra map[string]string) []string {
	out := append([]string(nil), base...)
	keys := make([]string, 0, len(extra))
	for key := range extra {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !safeEnv(key, extra[key]) {
			continue
		}
		out = append(out, key+"="+extra[key])
	}
	return out
}

func safeEnv(key, value string) bool {
	if key == "" || strings.ContainsAny(key, "= \r\n\x00") || strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	return true
}

func killGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	return cmd.Process.Kill()
}
