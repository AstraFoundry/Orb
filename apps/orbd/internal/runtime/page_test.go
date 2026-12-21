package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/internal/server"
)

func TestLookAtPageOutput(t *testing.T) {
	params := json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)
	page := domain.Page{
		Path: "/feed", Title: "Feed", Version: 4,
		Context: json.RawMessage(`{"filter":"needs-you"}`),
		Tools: []domain.PageTool{{
			Name: "open", Description: "Open one post.", Parameters: params, Risk: domain.PageRead,
		}},
	}
	tools, host := openPageTools(t, page)
	got, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	view := got.(map[string]any)
	if view["path"] != "/feed" || view["title"] != "Feed" {
		t.Fatalf("page = %#v", view)
	}
	if string(view["context"].(json.RawMessage)) != `{"filter":"needs-you"}` {
		t.Fatalf("context = %s", view["context"])
	}
	listed := view["tools"].([]map[string]any)
	if len(listed) != 1 || listed[0]["name"] != "open" || listed[0]["description"] != "Open one post." || listed[0]["risk"] != "read" {
		t.Fatalf("tools = %#v", listed)
	}
	if string(listed[0]["parameters"].(json.RawMessage)) != string(params) {
		t.Fatalf("parameters = %s", listed[0]["parameters"])
	}
	if tools[toolLookAtPage].Tool.Description != "Read Orb's selected page and its controls. It may be hidden. This does not inspect the Mac desktop or other apps." {
		t.Fatal(tools[toolLookAtPage].Tool.Description)
	}
	if len(host.calls) != 0 {
		t.Fatal("look_at_page called the host")
	}
}

func TestUsePageRoundTrip(t *testing.T) {
	next := domain.Page{Path: "/feed/p-1", Title: "Post", Version: 5, Tools: []domain.PageTool{{
		Name: "open", Description: "Open one post.", Risk: domain.PageRead,
	}}}
	tools, host := openPageTools(t, domain.Page{
		Path: "/feed", Title: "Feed", Version: 4,
		Tools: []domain.PageTool{{Name: "open", Description: "Open one post.", Risk: domain.PageRead}},
	})
	host.result = domain.PageToolResult{OK: true, Summary: "Opened the post.", Page: &next}
	if _, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	got, err := tools[toolUsePage].Run(context.Background(), json.RawMessage(`{"tool":"open","args":{"b":1,"a":"p-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	out := got.(map[string]any)
	if out["ok"] != true || out["summary"] != "Opened the post." {
		t.Fatalf("result = %#v", got)
	}
	if len(host.calls) != 1 || host.calls[0].Name != "open" || host.calls[0].Version != 4 || host.calls[0].CallID == "" {
		t.Fatalf("call = %+v", host.calls)
	}
	if string(host.calls[0].Args) != `{"a":"p-1","b":1}` {
		t.Fatalf("args = %s", host.calls[0].Args)
	}
	if host.action != protocol.ActionPageTool {
		t.Fatalf("action = %s", host.action)
	}
	if host.deadline < 8*time.Second || host.deadline > 10*time.Second {
		t.Fatalf("deadline = %s", host.deadline)
	}
	if host.applied.Title != "Post" || host.applied.Version != 5 {
		t.Fatalf("applied = %+v", host.applied)
	}
}

func TestUsePageStaleVersionRefused(t *testing.T) {
	tools, host := openPageTools(t, samplePage(1))
	if _, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	host.book.store(samplePage(2))
	got, err := tools[toolUsePage].Run(context.Background(), json.RawMessage(`{"tool":"open"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pageErrText(t, got), "Look at it again") || len(host.calls) != 0 {
		t.Fatalf("stale = %#v calls=%d", got, len(host.calls))
	}
}

func TestUsePageWriteRefusedOnProactiveTurn(t *testing.T) {
	page := samplePage(1)
	page.Tools[0].Risk = domain.PageWrite
	tools, host := openPageTools(t, page)
	if _, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	ctx := realtime.WithToolTurn(context.Background(), realtime.ToolTurn{User: false, ID: 3})
	got, err := tools[toolUsePage].Run(ctx, json.RawMessage(`{"tool":"open"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pageErrText(t, got), "answering the user") || len(host.calls) != 0 {
		t.Fatalf("write = %#v", got)
	}
	allowed, err := tools[toolUsePage].Run(userPageTurn(4), json.RawMessage(`{"tool":"open"}`))
	if err != nil {
		t.Fatal(err)
	}
	if allowed.(map[string]any)["ok"] != true || len(host.calls) != 1 {
		t.Fatalf("user write = %#v calls=%d", allowed, len(host.calls))
	}
}

func TestUsePageDestructiveConfirmsThenExpires(t *testing.T) {
	page := samplePage(1)
	page.Tools[0].Risk = domain.PageDestructive
	tools, host := openPageTools(t, page)
	if _, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	now := start
	host.book.now = func() time.Time { return now }
	args := json.RawMessage(`{"tool":"open","args":{"id":"p-1"}}`)

	first := mustUse(t, tools, userPageTurn(1), args)
	if first["ok"] != false || first["needs_confirmation"] != true || first["summary"] != "Ask the user to confirm aloud first." {
		t.Fatalf("first = %#v", first)
	}
	second := mustUse(t, tools, userPageTurn(1), args)
	if second["needs_confirmation"] != true || len(host.calls) != 0 {
		t.Fatalf("same turn = %#v calls=%d", second, len(host.calls))
	}
	third := mustUse(t, tools, userPageTurn(2), args)
	if third["ok"] != true || len(host.calls) != 1 {
		t.Fatalf("confirmed = %#v calls=%d", third, len(host.calls))
	}

	asked := mustUse(t, tools, userPageTurn(3), args)
	if asked["needs_confirmation"] != true || len(host.calls) != 1 {
		t.Fatalf("second ask = %#v", asked)
	}
	now = start.Add(pageConfirmTTL + time.Second)
	expired := mustUse(t, tools, userPageTurn(4), args)
	if expired["needs_confirmation"] != true || len(host.calls) != 1 {
		t.Fatalf("expired = %#v calls=%d", expired, len(host.calls))
	}
	moved := samplePage(2)
	moved.Tools[0].Risk = domain.PageDestructive
	host.book.store(moved)
	if _, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	afterMove := mustUse(t, tools, userPageTurn(5), args)
	if afterMove["needs_confirmation"] != true || len(host.calls) != 1 {
		t.Fatalf("page change = %#v calls=%d", afterMove, len(host.calls))
	}
}

func TestPageSummaryKeepsTitleAndCapsContext(t *testing.T) {
	contextText := strings.Repeat("字", 800)
	line := pageSummary(domain.Page{
		Path: "/plugins", Title: "Plugins", Version: 2,
		Context: json.RawMessage(contextText),
		Tools:   []domain.PageTool{{Name: "switch_tab"}, {Name: "learn_skill"}},
	})
	if !strings.Contains(line, "Plugins") || !strings.Contains(line, "/plugins") || !strings.Contains(line, "switch_tab") {
		t.Fatalf("summary = %s", line)
	}
	if strings.Contains(line, "\n") {
		t.Fatal("summary wrapped")
	}
	if got := len([]rune(compactPageContext(json.RawMessage(contextText), pageContextRunes))); got != pageContextRunes {
		t.Fatalf("context runes = %d", got)
	}
	if !strings.Contains(realtime.Instructions, "look_at_page") || !strings.Contains(realtime.Instructions, "use_page") || !strings.Contains(realtime.Instructions, "Feed") {
		t.Fatalf("instructions = %s", realtime.Instructions)
	}
}

func TestPageToolsSayTheWindowIsClosed(t *testing.T) {
	e := &engine{Orb: settingsOrb{}}
	tools := e.optionalVoiceTools(&server.Server{}, idleModel{}, application.Settings{})
	for _, name := range []string{toolLookAtPage, toolUsePage} {
		handler, ok := tools[name]
		if !ok || handler.Run == nil || handler.Tool.Name != name {
			t.Fatalf("missing %s", name)
		}
		got, err := handler.Run(context.Background(), json.RawMessage(`{"tool":"open"}`))
		if err != nil {
			t.Fatal(err)
		}
		if pageErrText(t, got) != "The window is closed." {
			t.Fatalf("%s = %#v", name, got)
		}
	}
}

func TestUsePageTimesOutClearly(t *testing.T) {
	tools, host := openPageTools(t, samplePage(1))
	if _, err := tools[toolLookAtPage].Run(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	host.err = context.DeadlineExceeded
	got, err := tools[toolUsePage].Run(context.Background(), json.RawMessage(`{"tool":"open"}`))
	if err != nil {
		t.Fatal(err)
	}
	if pageErrText(t, got) != "The window did not answer in time." {
		t.Fatalf("timeout = %#v", got)
	}
}

func openPageTools(t *testing.T, page domain.Page) (map[string]realtime.ToolHandler, *fakePageHost) {
	t.Helper()
	book := newPageTools()
	host := &fakePageHost{connected: true, book: book, result: domain.PageToolResult{OK: true, Summary: "Done."}}
	book.apply = func(page domain.Page) {
		host.applied = page
		book.store(page)
	}
	book.store(page)
	return book.handlers(host), host
}

func samplePage(version int64) domain.Page {
	return domain.Page{
		Path: "/feed", Title: "Feed", Version: version,
		Tools: []domain.PageTool{{Name: "open", Description: "Open one post.", Risk: domain.PageRead}},
	}
}

func userPageTurn(id uint64) context.Context {
	return realtime.WithToolTurn(context.Background(), realtime.ToolTurn{User: true, ID: id})
}

func mustUse(t *testing.T, tools map[string]realtime.ToolHandler, ctx context.Context, raw json.RawMessage) map[string]any {
	t.Helper()
	got, err := tools[toolUsePage].Run(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	out, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v", got)
	}
	return out
}

func pageErrText(t *testing.T, got any) string {
	t.Helper()
	out, ok := got.(map[string]string)
	if !ok {
		t.Fatalf("result = %#v", got)
	}
	return out["error"]
}

type fakePageHost struct {
	connected bool
	result    domain.PageToolResult
	err       error
	action    string
	calls     []domain.PageToolCall
	deadline  time.Duration
	applied   domain.Page
	book      *pageTools
}

func (f *fakePageHost) Connected() bool { return f.connected }

func (f *fakePageHost) Action(ctx context.Context, name string, args any) (json.RawMessage, error) {
	f.action = name
	if deadline, ok := ctx.Deadline(); ok {
		f.deadline = time.Until(deadline)
	}
	call, ok := args.(domain.PageToolCall)
	if !ok {
		return nil, errors.New("arguments are not a page tool call")
	}
	f.calls = append(f.calls, call)
	if f.err != nil {
		return nil, f.err
	}
	return json.Marshal(f.result)
}

func setupPage() domain.Page {
	page := samplePage(7)
	page.Context = json.RawMessage(`{"title":"private page content"}`)
	page.Tools = append(page.Tools, domain.PageTool{
		Name: "go_to", Risk: domain.PageRead,
		Parameters: json.RawMessage(`{"type":"object","properties":{"section":{"type":"string","enum":["home","computer_use"]}}}`),
	})
	return page
}

func TestNavigationOnlyIsScopedToCurrentPage(t *testing.T) {
	tools, host := openPageTools(t, setupPage())
	ctx := userPageTurn(1)
	out, err := tools[toolLookAtPage].Run(ctx, json.RawMessage(`{"navigation_only":true}`))
	data, _ := json.Marshal(out)
	if err != nil || !strings.Contains(string(data), "computer_use") || strings.Contains(string(data), "private") || strings.Contains(string(data), "open") || strings.Contains(string(data), "Feed") {
		t.Fatalf("unexpected page data %s %v", data, err)
	}
	for _, raw := range []string{`{"tool":"open"}`, `{"tool":"go_to","args":{"section":"computer_use"}}`} {
		if strings.Contains(raw, "go_to") {
			next := setupPage()
			next.Version++
			host.book.store(next)
		}
		out, err = tools[toolUsePage].Run(ctx, json.RawMessage(raw))
		if err != nil || pageErrText(t, out) == "" || len(host.calls) != 0 {
			t.Fatal(out, err)
		}
	}
}
