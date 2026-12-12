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
	if text, failed := callTool(t, server, "orb_surface_open", map[string]any{"kind": "post", "goal_id": "goal-a"}); failed || !strings.Contains(text, opened.Target.ID) {
		t.Fatal("goal-only lookup lost the custom topic")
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

func TestInteractiveDeliveryAndRevisionSafety(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	server := &MCPServer{Store: store, Token: "agent-token"}
	for _, kind := range []contract.Kind{contract.Goal, contract.Post} {
		target := Target{Kind: kind, ID: "pricing"}
		source := goalXML
		if kind == contract.Post {
			source = postXML
		}
		original := create(t, store, target, source)
		call := func(name string, fields map[string]any, wantError bool) string {
			t.Helper()
			fields["kind"], fields["id"] = kind, target.ID
			text, failed := callTool(t, server, "orb_surface_"+name, fields)
			if failed != wantError {
				t.Fatalf("%s failed=%v: %s", name, failed, text)
			}
			return text
		}
		if !strings.Contains(call("open", map[string]any{"writing_spec": true}, false), "orb_surface_asset") {
			t.Fatal("missing writing instructions")
		}
		call("asset", map[string]any{"html": "<script src='external.js'></script>"}, true)
		html := `<label>Seats<input type="range" min="1" max="50" value="2" oninput="this.nextElementSibling.value=this.value*5"><output>10</output></label>`
		var asset struct{ Src string }
		if err := json.Unmarshal([]byte(call("asset", map[string]any{"html": html}, false)), &asset); err != nil {
			t.Fatal(err)
		}
		block := `<dynamic id="cost" title="Monthly cost" src="` + asset.Src + `"/>`
		appendView := map[string]any{"append": []string{block}}
		call("patch", appendView, false)
		call("patch", appendView, true)
		call("patch", map[string]any{"append": []string{"<p>missing id</p>"}}, true)
		call("patch", map[string]any{"append": []string{`<p id="extra">Extra</p>`, `<dynamic id="broken" src="assets/missing.html"/>`}}, true)
		current, err := store.Detail(target)
		if err != nil || len(current.Document.Blocks) != len(original.Blocks)+1 || current.Document.Blocks[0].Revision() != original.Blocks[0].Revision() {
			t.Fatalf("non-atomic change: %v", err)
		}
		if !strings.Contains(call("open", map[string]any{"block_id": "cost"}, false), asset.Src) {
			t.Fatal("view not persisted")
		}
		title := "Seats & \"plans\""
		direct := map[string]any{"html": html, "title": title, "block_id": "calculator"}
		if !strings.Contains(call("asset", direct, false), `"saved":"calculator"`) {
			t.Fatal("direct publish not acknowledged")
		}
		call("asset", direct, true)
		updated, err := store.Detail(target)
		saved, ok := updated.Document.Block("calculator")
		if err != nil || !ok || saved.Attrs["title"] != title || saved.Attrs["src"] != asset.Src {
			t.Fatalf("bad direct publish: %+v %v", saved, err)
		}
		path := "/surface/sandbox/" + string(kind) + "s/pricing/" + strings.TrimPrefix(asset.Src, "assets/")
		host := &Server{Store: store, Token: "host"}
		query := "?token=" + contract.SandboxToken(host.Token, path)
		out := serve(host, "GET", path+query, "", "")
		if out.Code != 200 || out.Body.String() != html || !strings.Contains(out.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
			t.Fatalf("sandbox: %d", out.Code)
		}
		for _, other := range []string{"/surface/goals", path + "x"} {
			if serve(host, "GET", other+query, "", "").Code != 401 {
				t.Fatal("asset signature escaped its scope")
			}
		}
	}
}
