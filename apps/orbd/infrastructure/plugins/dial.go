package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type stdioDialer struct{}

func (stdioDialer) Dial(ctx context.Context, ep Endpoint) (Session, error) {
	if strings.TrimSpace(ep.URL) != "" {
		return dialHTTP(ctx, ep)
	}
	if strings.TrimSpace(ep.Command) == "" {
		return nil, errors.New("connector")
	}
	return dialStdio(ctx, ep)
}

type rpcSession struct {
	mu     sync.Mutex
	tools  []Tool
	next   int
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	read   *bufio.Reader
	done   chan struct{}
	url    string
	bearer string
	client *http.Client
}

func (s *rpcSession) Tools() []Tool { return append([]Tool(nil), s.tools...) }

func (s *rpcSession) Close() error {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
	}
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	return nil
}

func (s *rpcSession) Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte(`{}`)
	}
	raw, err := s.roundTrip(ctx, "tools/call", map[string]any{"name": name, "arguments": json.RawMessage(args)})
	if err != nil {
		return nil, err
	}
	var out struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return raw, nil
	}
	if out.IsError {
		text := "The tool failed."
		if len(out.Content) > 0 && out.Content[0].Text != "" {
			text = out.Content[0].Text
		}
		return nil, errors.New(text)
	}
	if len(out.Content) == 1 && json.Valid([]byte(out.Content[0].Text)) {
		return json.RawMessage(out.Content[0].Text), nil
	}
	return raw, nil
}

func dialStdio(ctx context.Context, ep Endpoint) (*rpcSession, error) {
	cmd := exec.CommandContext(ctx, ep.Command, ep.Args...)
	cmd.Dir = ep.Dir
	cmd.Env = pluginEnv()
	for k, v := range ep.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &rpcSession{cmd: cmd, stdin: stdin, read: bufio.NewReader(stdout), done: make(chan struct{})}
	initCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := s.roundTrip(initCtx, "initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "orb", "version": "1.0.0"},
	}); err != nil {
		_ = s.Close()
		return nil, err
	}
	_ = s.notify("notifications/initialized", map[string]any{})
	listed, err := s.roundTrip(initCtx, "tools/list", map[string]any{})
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	s.tools = decodeTools(listed)
	return s, nil
}

func dialHTTP(ctx context.Context, ep Endpoint) (*rpcSession, error) {
	s := &rpcSession{
		url: ep.URL, bearer: ep.Bearer,
		client: &http.Client{Timeout: 15 * time.Second},
	}
	initCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := s.roundTrip(initCtx, "initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "orb", "version": "1.0.0"},
	}); err != nil {
		return nil, err
	}
	listed, err := s.roundTrip(initCtx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	s.tools = decodeTools(listed)
	return s, nil
}

func decodeTools(raw json.RawMessage) []Tool {
	var body struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	var tools []Tool
	for _, tool := range body.Tools {
		tools = append(tools, Tool{Name: tool.Name, Description: tool.Description, Input: tool.InputSchema})
	}
	return tools
}

func (s *rpcSession) notify(method string, params any) error {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(body)
}

func (s *rpcSession) roundTrip(ctx context.Context, method string, params any) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := s.next
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if s.url != "" {
		return s.post(ctx, body)
	}
	if err := s.write(body); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(8 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	for {
		if time.Now().After(deadline) {
			return nil, errors.New("the connector did not answer")
		}
		msg, err := s.readMessage(deadline)
		if err != nil {
			return nil, err
		}
		var env struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(msg, &env) != nil || env.ID != id {
			continue
		}
		if env.Error != nil {
			return nil, errors.New(env.Error.Message)
		}
		if len(env.Result) == 0 {
			return []byte(`{}`), nil
		}
		return env.Result, nil
	}
}

// write sends one message as MCP's stdio transport frames it: a line of
// JSON (json.Marshal never emits a raw newline). LSP-style Content-Length
// headers are only read, for servers that answer that way.
func (s *rpcSession) write(body []byte) error {
	_, err := s.stdin.Write(append(append([]byte(nil), body...), '\n'))
	return err
}

func (s *rpcSession) readMessage(deadline time.Time) ([]byte, error) {
	_ = s.cmd
	for {
		if time.Now().After(deadline) {
			return nil, errors.New("the connector did not answer")
		}
		line, err := s.read.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(trim), "content-length:") {
			n, err := strconv.Atoi(strings.TrimSpace(trim[len("content-length:"):]))
			if err != nil || n < 0 || n > 8<<20 {
				return nil, errors.New("the connector sent a bad frame")
			}
			if _, err := s.read.ReadString('\n'); err != nil {
				return nil, err
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(s.read, buf); err != nil {
				return nil, err
			}
			return buf, nil
		}
		if json.Valid([]byte(trim)) {
			return []byte(trim), nil
		}
	}
}

func (s *rpcSession) post(ctx context.Context, body []byte) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if s.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+s.bearer)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("the connector refused the call")
	}
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil, errors.New("the connector returned something else")
	}
	if env.Error != nil {
		return nil, errors.New(env.Error.Message)
	}
	if len(env.Result) == 0 {
		return []byte(`{}`), nil
	}
	return env.Result, nil
}

// pluginEnv is the environment a plugin's program starts with: enough to
// run (path, home, locale, temp), never orbd's own variables, which may
// carry API keys. A plugin names a Keychain entry for a secret (spec §6).
func pluginEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "TZ"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
