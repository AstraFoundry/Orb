package acp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
)

// sessionTools ports qwen-audio-agent's loopback Streamable HTTP MCP
// session-tools.mjs. Each coordinator has an unguessable endpoint scoped to
// its leased turn. Project sessions receive no coordinator tools.
type sessionTools struct {
	server    *http.Server
	base, key string
	mu        sync.Mutex
	active    map[string]*coordination
}

func newSessionTools() (*sessionTools, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	t := &sessionTools{base: "http://" + listener.Addr().String(), key: rand.Text(), active: make(map[string]*coordination)}
	t.server = &http.Server{Handler: t, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second}
	go func() { _ = t.server.Serve(listener) }()
	return t, nil
}

func (t *sessionTools) signature(id string) string {
	hash := hmac.New(sha256.New, []byte(t.key))
	hash.Write([]byte(id))
	return hex.EncodeToString(hash.Sum(nil))
}

func (t *sessionTools) registration(id string) sdk.McpServer {
	return sdk.McpServer{Http: &sdk.McpServerHttpInline{Type: "http", Name: "orb-projects",
		Url: t.base + "/mcp/" + id + "/" + t.signature(id), Headers: []sdk.HttpHeader{}}}
}

func (t *sessionTools) attach(id string, run *coordination) func() {
	t.mu.Lock()
	t.active[id] = run
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		delete(t.active, id)
		t.mu.Unlock()
	}
}

type toolRequest struct {
	ID      json.RawMessage `json:"id"`
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  struct {
		Name            string
		ProtocolVersion string
		Arguments       struct {
			Prompt, Title, Query string
			SessionID            string `json:"session_id"`
			DelegationID         string `json:"delegation_id"`
			Limit                int
		}
	}
}

func (t *sessionTools) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	pieces := strings.Split(strings.TrimPrefix(req.URL.Path, "/mcp/"), "/")
	if len(pieces) != 2 || !hmac.Equal([]byte(t.signature(pieces[0])), []byte(pieces[1])) || req.Header.Get("Origin") != "" {
		http.NotFound(w, req)
		return
	}
	if req.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var call toolRequest
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(&call) != nil || call.JSONRPC != "2.0" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if call.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result := map[string]any{"id": call.ID, "jsonrpc": "2.0"}
	switch call.Method {
	case "initialize":
		version := call.Params.ProtocolVersion
		switch version {
		case "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			version = "2025-11-25"
		}
		info := map[string]any{"protocolVersion": version,
			"capabilities": map[string]any{"tools": struct{}{}},
			"serverInfo":   map[string]string{"name": "orb-projects", "version": "1"}}
		// Same text as the periodic prompt prefix, published once when it
		// fits the 2 KiB portability budget (coordinator-instructions.mjs).
		if text := coordinatorPrefix(true); len(text) <= 2048 {
			info["instructions"] = text
		}
		result["result"] = info
	case "ping":
		result["result"] = struct{}{}
	case "tools/list":
		result["result"] = map[string]any{"tools": toolDefinitions()}
	case "tools/call":
		t.mu.Lock()
		run := t.active[pieces[0]]
		t.mu.Unlock()
		var data any
		var err error
		if run == nil {
			err = errors.New("project tools are unavailable outside an active coordinator turn")
		} else {
			data, err = run.call(call)
		}
		raw, _ := json.Marshal(data)
		message := string(raw)
		if err != nil {
			message = gateway.SafeDetail(err.Error(), 240)
		}
		result["result"] = map[string]any{"isError": err != nil, "content": []map[string]string{{"type": "text", "text": message}}}
	default:
		result["error"] = map[string]any{"code": -32601, "message": "Method not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func toolDefinitions() []map[string]any {
	definition := func(name, description string, fields, required []string) map[string]any {
		props := make(map[string]any)
		for _, field := range fields {
			kind := "string"
			if field == "limit" {
				kind = "integer"
			}
			props[field] = map[string]string{"type": kind}
		}
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) != 0 {
			schema["required"] = required
		}
		return map[string]any{"name": name, "description": description, "inputSchema": schema}
	}
	return []map[string]any{
		definition("session_start", "Start independent work in a new project session for the coordinator's project.", []string{"prompt", "title"}, []string{"prompt"}),
		definition("session_send", "Continue work in a known project session, preserving its working directory.", []string{"session_id", "prompt"}, []string{"session_id", "prompt"}),
		definition("sessions_list", "Find previous project sessions owned by this user.", []string{"query", "limit"}, nil),
		definition("session_status", "Check the status of a project dispatched in this turn.", []string{"session_id", "delegation_id"}, nil),
		definition("session_cancel", "Cancel one project dispatched in this turn.", []string{"session_id", "delegation_id"}, nil),
	}
}

func (r *coordination) call(call toolRequest) (any, error) {
	args := call.Params.Arguments
	switch call.Params.Name {
	case "session_start":
		return r.dispatch("", args.Title, args.Prompt)
	case "session_send":
		if args.SessionID == "" {
			return nil, gateway.ErrSession
		}
		return r.dispatch(args.SessionID, "", args.Prompt)
	case "sessions_list":
		out := make([]map[string]string, 0)
		limit := args.Limit
		if limit <= 0 || limit > 100 {
			limit = 100
		}
		for _, binding := range r.adapter.sessions.Sessions(r.binding.AgentID) {
			if binding.Owner != r.binding.Owner || binding.Role != gateway.Project || binding.Archived || binding.BranchID != "" ||
				(r.allowed != nil && !r.allowed[binding.ID]) ||
				!strings.Contains(strings.ToLower(binding.Title+" "+binding.Cwd), strings.ToLower(args.Query)) {
				continue
			}
			out = append(out, map[string]string{"session_id": binding.ID, "title": binding.Title, "cwd": binding.Cwd})
			if len(out) == limit {
				break
			}
		}
		return out, nil
	case "session_cancel":
		id := args.SessionID
		if id == "" {
			id = args.DelegationID
		}
		if id == "" {
			return nil, errors.New("a session or delegation id is required")
		}
		r.mu.Lock()
		var project *delegation
		for _, candidate := range r.projects {
			if candidate.sessionID == id || candidate.id == id {
				project = candidate
				break
			}
		}
		r.mu.Unlock()
		if project == nil {
			return nil, gateway.ErrSession
		}
		if err := r.adapter.Cancel(r.ctx, project.sessionID); err != nil && !errors.Is(err, gateway.ErrSession) {
			return nil, err
		}
		return map[string]string{"state": "cancelling"}, nil
	case "session_status":
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, project := range r.projects {
			if (args.SessionID != "" && args.SessionID == project.sessionID) ||
				(args.DelegationID != "" && args.DelegationID == project.id) {
				select {
				case <-project.done:
					if project.err != nil || project.out.StopReason != "end_turn" {
						return map[string]string{"state": "failed"}, nil
					}
					return map[string]string{"state": "completed"}, nil
				default:
					return map[string]string{"state": "working"}, nil
				}
			}
		}
		return nil, gateway.ErrSession
	default:
		return nil, gateway.ErrUnsupported
	}
}
