package plugins

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"orb.local/core/domain"
)

func (m *Manager) servePluginMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/surface/plugin-mcp/")
	rest = strings.TrimPrefix(rest, "/plugin-mcp/")
	id := domain.PluginID(strings.Trim(rest, "/"))
	if strings.Contains(string(id), "/") || id == "" {
		http.NotFound(w, r)
		return
	}
	token := bearer(r)
	m.mu.Lock()
	live := m.running[id]
	ok := live != nil && live.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(live.token)) == 1
	var tools []Tool
	if ok {
		tools = append([]Tool(nil), live.tools...)
	}
	m.mu.Unlock()
	if !ok {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		ID     any             `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(body, &req) != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		result = map[string]any{
			"protocolVersion": "2025-11-25",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": string(id), "version": "1"},
		}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/list":
		listed := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			schema := tool.Input
			if len(schema) == 0 {
				schema = []byte(`{"type":"object"}`)
			}
			listed = append(listed, map[string]any{
				"name": tool.Name, "description": tool.Description, "inputSchema": json.RawMessage(schema),
			})
		}
		result = map[string]any{"tools": listed}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &params)
		m.mu.Lock()
		live = m.running[id]
		m.mu.Unlock()
		raw, callErr := m.call(r.Context(), live, params.Name, params.Arguments)
		if callErr != nil {
			writeRPC(w, req.ID, nil, callErr.Error())
			return
		}
		result = map[string]any{"content": []map[string]string{{"type": "text", "text": string(raw)}}}
	default:
		writeRPC(w, req.ID, nil, "method not found")
		return
	}
	writeRPC(w, req.ID, result, "")
}

func writeRPC(w http.ResponseWriter, id any, result any, message string) {
	env := map[string]any{"jsonrpc": "2.0", "id": id}
	if message != "" {
		env["error"] = map[string]any{"code": -32000, "message": message}
	} else {
		env["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(env)
}

func bearer(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	scheme, value, ok := strings.Cut(auth, " ")
	if ok && strings.EqualFold(scheme, "Bearer") {
		return value
	}
	return ""
}
