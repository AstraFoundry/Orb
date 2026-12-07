package surface

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	contract "orb.local/core/surface"
)

type mcpTestResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Text string
	}
	Instructions string
}

func callMCP(t *testing.T, handler http.Handler, method string, params any) mcpTestResult {
	t.Helper()
	data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	out := serve(handler, "POST", "/surface-mcp", string(data), "agent-token")
	var response struct{ Result mcpTestResult }
	if err := json.Unmarshal(out.Body.Bytes(), &response); err != nil || out.Code != http.StatusOK {
		t.Fatalf("MCP %s: %d %s, %v", method, out.Code, out.Body, err)
	}
	return response.Result
}

func callTool(t *testing.T, handler http.Handler, tool string, args map[string]any) (string, bool) {
	t.Helper()
	result := callMCP(t, handler, "tools/call", map[string]any{"name": tool, "arguments": args})
	if len(result.Content) != 1 {
		t.Fatalf("%s returned no content: %+v", tool, result)
	}
	return result.Content[0].Text, result.IsError
}

func TestMCPOpenProgressiveInjection(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	server := &MCPServer{Store: store, Token: "agent-token", AgentID: "codex"}
	if out := serve(server, "POST", "/surface-mcp", "{}", "host-token"); out.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized MCP: %d %s", out.Code, out.Body)
	}
	init := callMCP(t, server, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "acp-agent", "version": "1"},
	})
	if init.Instructions != contract.Layer2MCPInstructions() || len(init.Instructions) > 2048 {
		t.Fatalf("bad initialize instructions: %q", init.Instructions)
	}
	args := map[string]any{"kind": "post", "topic": "checks", "goal_id": "goal-a"}
	text, failed := callTool(t, server, "orb_surface_open", args)
	var opened struct {
		Content     string
		Target      Target
		WritingSpec string
	}
	if err := json.Unmarshal([]byte(text), &opened); err != nil || failed || opened.Content != "missing" ||
		opened.Target.ID == "" || opened.WritingSpec != contract.Layer1WritingSpec(contract.Post) {
		t.Fatalf("missing injection: %s (%v)", text, err)
	}
	if text, failed := callTool(t, server, "orb_surface_patch", map[string]any{
		"kind": "post", "id": opened.Target.ID, "xml": postXML,
	}); failed {
		t.Fatalf("create via MCP: %s", text)
	}
	text, failed = callTool(t, server, "orb_post_comment", map[string]any{"id": opened.Target.ID, "text": "Checks passed."})
	var comment struct{ ID string }
	if err := json.Unmarshal([]byte(text), &comment); failed || err != nil || comment.ID == "" {
		t.Fatalf("add MCP comment: %s %v", text, err)
	}
	if text, failed := callTool(t, server, "orb_post_comment", map[string]any{
		"id": opened.Target.ID, "text": "Automatic reply", "parent_id": comment.ID,
	}); !failed {
		t.Fatalf("accepted automatic agent reply: %s", text)
	}
	text, failed = callTool(t, server, "orb_surface_open", args)
	var existing struct {
		Content        string
		Outline        []contract.OutlineItem
		UnreadComments contract.CommentState
	}
	if err := json.Unmarshal([]byte(text), &existing); err != nil || failed || existing.Content != "existing" ||
		strings.Contains(text, "writingSpec") || existing.Outline[0].ID != "headline" || existing.Outline[0].Revision == "" ||
		len(existing.UnreadComments.Threads) != 1 {
		t.Fatalf("existing injection: %s (%v)", text, err)
	}
	args["snapshot"] = existing.UnreadComments.Snapshot
	if text, failed := callTool(t, server, "orb_surface_open", args); failed || !strings.Contains(text, "\"threads\":[]") {
		t.Fatalf("read cursor: %s", text)
	}
	text, failed = callTool(t, server, "orb_surface_check", map[string]any{
		"kind": "post", "id": opened.Target.ID, "xml": `<post><headline>A</headline><evidence session="fake" seq="1"/></post>`,
	})
	if !failed || !strings.Contains(text, "Evidence does not exist") || !strings.Contains(text, "issues") {
		t.Fatalf("validation feedback: %s", text)
	}
}
