package runtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/internal/server"
)

const (
	toolLookAtPage   = "look_at_page"
	toolUsePage      = "use_page"
	pageConfirmTTL   = 2 * time.Minute
	pageActionWait   = 10 * time.Second
	pageContextRunes = 600
)

// pageHost is the desktop lease the page tools call. Server.Action is the
// production implementation; tests substitute a fake.
type pageHost interface {
	Action(ctx context.Context, name string, args any) (json.RawMessage, error)
	Connected() bool
}

type pageConfirm struct {
	turn uint64
	at   time.Time
}

// pageTools is the daemon side of ADR 013: what the open page is, and the
// two voice tools that read it and ask the window to run one of its tools.
type pageTools struct {
	mu             sync.Mutex
	page           domain.Page
	seen           int64
	haveSeen       bool
	navigationOnly bool
	pending        map[string]pageConfirm
	host           pageHost
	apply          func(domain.Page)
	now            func() time.Time
}

func newPageTools() *pageTools { return &pageTools{} }

func (p *pageTools) clock() time.Time {
	if p != nil && p.now != nil {
		return p.now()
	}
	return time.Now()
}

func (p *pageTools) handlers(host pageHost) map[string]realtime.ToolHandler {
	p.host = host
	lookParams := map[string]any{"type": "object", "properties": map[string]any{
		"navigation_only": map[string]any{"type": "boolean", "description": "List only go_to destinations, without page content."},
	}, "additionalProperties": false}
	return map[string]realtime.ToolHandler{
		toolLookAtPage: {
			Tool: realtime.Tool{
				Name:        toolLookAtPage,
				Description: "Read Orb's selected page and its controls. It may be hidden. This does not inspect the Mac desktop or other apps.",
				Parameters:  lookParams,
			},
			Run: p.look,
		},
		toolUsePage: {
			Tool: realtime.Tool{
				Name:        toolUsePage,
				Description: "Run one tool on the page the user has open in Orb's window.",
				Parameters: map[string]any{
					"type": "object", "additionalProperties": false, "required": []string{"tool"},
					"properties": map[string]any{
						"tool": map[string]any{"type": "string", "description": "The page tool's name."},
						"args": map[string]any{"type": "object", "description": "Arguments for that page tool."},
					},
				},
			},
			Run: p.use,
		},
	}
}

func (p *pageTools) look(_ context.Context, raw json.RawMessage) (any, error) {
	if p.host == nil || !p.host.Connected() {
		return pageError("The window is closed."), nil
	}
	var args struct {
		NavigationOnly bool `json:"navigation_only"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &args) != nil {
		return pageError("Invalid tool arguments."), nil
	}
	p.mu.Lock()
	p.seen, p.haveSeen, p.navigationOnly = p.page.Version, true, args.NavigationOnly
	if args.NavigationOnly {
		tool, ok := findPageTool(p.page.Tools, "go_to")
		p.mu.Unlock()
		if !ok || tool.Risk != domain.PageRead {
			return pageError("Navigation is unavailable."), nil
		}
		// A desktop prerequisite only needs destinations. Never send
		// page content or unrelated actions to the caller or tool hooks.
		return pageView(domain.Page{Tools: []domain.PageTool{tool}}), nil
	}
	page := clonePage(p.page)
	p.mu.Unlock()
	return pageView(page), nil
}

func (p *pageTools) use(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Tool string          `json:"tool"`
		Args json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return pageError("Invalid tool arguments."), nil
	}
	name := strings.TrimSpace(in.Tool)
	if name == "" {
		return pageError("Name the page tool to run."), nil
	}
	args, err := canonicalObject(in.Args)
	if err != nil {
		return pageError("Invalid tool arguments."), nil
	}
	if p.host == nil || !p.host.Connected() {
		return pageError("The window is closed."), nil
	}

	p.mu.Lock()
	page := clonePage(p.page)
	tool, ok := findPageTool(page.Tools, name)
	if !ok {
		p.mu.Unlock()
		return pageError("That tool is missing from this page. Look at it again."), nil
	}
	if !p.haveSeen || p.seen != page.Version || p.navigationOnly && (name != "go_to" || tool.Risk != domain.PageRead) {
		p.mu.Unlock()
		return pageError("The page changed. Look at it again."), nil
	}
	turn, _ := realtime.ToolTurnFrom(ctx)
	switch tool.Risk {
	case domain.PageRead:
	case domain.PageWrite:
		if !turn.User {
			p.mu.Unlock()
			return pageError("That changes the page, so it only runs while answering the user."), nil
		}
	case domain.PageDestructive:
		if !turn.User {
			p.mu.Unlock()
			return pageError("That removes something, so it only runs while answering the user."), nil
		}
		if resumed := p.takeConfirm(name, args, turn.ID); !resumed {
			p.mu.Unlock()
			return map[string]any{
				"ok": false, "needs_confirmation": true,
				"summary": "Ask the user to confirm aloud first.",
			}, nil
		}
	default:
		p.mu.Unlock()
		return pageError("That page tool needs a risk before it can run."), nil
	}
	version := page.Version
	p.mu.Unlock()

	result, errText := p.callHost(ctx, domain.PageToolCall{
		CallID: rand.Text(), Name: name, Args: args, Version: version,
	})
	if errText != "" {
		return pageError(errText), nil
	}
	if result.OK && result.Page != nil && p.apply != nil {
		p.apply(*result.Page)
	}
	if !result.OK {
		msg := strings.TrimSpace(result.Error)
		if msg == "" {
			msg = "The page tool did not run."
		}
		return pageError(msg), nil
	}
	return map[string]any{"ok": true, "summary": result.Summary}, nil
}

// takeConfirm reports whether this call is the confirming repeat of a
// destructive tool. The caller holds p.mu. A first call, a repeat in the
// same user turn, or an expired one records the ask and returns false.
func (p *pageTools) takeConfirm(name string, args json.RawMessage, turn uint64) bool {
	key := name + "\x00" + string(args)
	now := p.clock()
	pend, waiting := p.pending[key]
	expired := waiting && now.Sub(pend.at) >= pageConfirmTTL
	if !waiting || pend.turn == turn || expired {
		if p.pending == nil {
			p.pending = map[string]pageConfirm{}
		}
		if !waiting || expired {
			p.pending[key] = pageConfirm{turn: turn, at: now}
		}
		return false
	}
	delete(p.pending, key)
	return true
}

func (p *pageTools) callHost(ctx context.Context, call domain.PageToolCall) (domain.PageToolResult, string) {
	ctx, cancel := context.WithTimeout(ctx, pageActionWait)
	defer cancel()
	raw, err := p.host.Action(ctx, protocol.ActionPageTool, call)
	if err != nil {
		switch {
		case errors.Is(err, server.ErrNoHost):
			return domain.PageToolResult{}, "The window is closed."
		case errors.Is(err, context.DeadlineExceeded):
			return domain.PageToolResult{}, "The window did not answer in time."
		default:
			return domain.PageToolResult{}, "The window could not run that."
		}
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return domain.PageToolResult{}, "The window did not answer."
	}
	var result domain.PageToolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return domain.PageToolResult{}, "The window did not answer."
	}
	return result, ""
}

// store keeps the page the window last declared. A new version or path
// drops confirmations that named the previous page.
func (p *pageTools) store(page domain.Page) {
	page = clonePage(page)
	p.mu.Lock()
	defer p.mu.Unlock()
	if page.Version != p.page.Version || page.Path != p.page.Path {
		p.pending = nil
	}
	p.page = page
}

func (p *pageTools) note(version int64) {
	p.mu.Lock()
	p.seen = version
	p.haveSeen, p.navigationOnly = true, false
	p.mu.Unlock()
}

func (p *pageTools) lineAndVersion() (string, int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return pageSummary(p.page), p.page.Version
}

// currentLine is the cascade turn line. Seeing it counts as the agent
// having looked, because that line is the turn's context.
func (p *pageTools) currentLine(see bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if see {
		p.seen = p.page.Version
		p.haveSeen, p.navigationOnly = true, false
	}
	return pageSummary(p.page)
}

func pageError(text string) any { return map[string]string{"error": text} }

func pageView(page domain.Page) map[string]any {
	tools := make([]map[string]any, 0, len(page.Tools))
	for _, tool := range page.Tools {
		item := map[string]any{
			"name":        tool.Name,
			"description": tool.Description,
			"risk":        string(tool.Risk),
		}
		if len(strings.TrimSpace(string(tool.Parameters))) > 0 {
			item["parameters"] = append(json.RawMessage(nil), tool.Parameters...)
		}
		tools = append(tools, item)
	}
	out := map[string]any{"path": page.Path, "title": page.Title, "tools": tools}
	if ctx := strings.TrimSpace(string(page.Context)); ctx != "" && ctx != "null" {
		out["context"] = append(json.RawMessage(nil), page.Context...)
	}
	return out
}

func pageSummary(page domain.Page) string {
	if page.Path == "" && page.Title == "" && len(page.Tools) == 0 && strings.TrimSpace(string(page.Context)) == "" {
		return "No page is open in Orb's window."
	}
	names := "none"
	if len(page.Tools) > 0 {
		parts := make([]string, len(page.Tools))
		for i, tool := range page.Tools {
			parts[i] = tool.Name
		}
		names = strings.Join(parts, ", ")
	}
	line := "Internal Orb page (visibility unknown): " + strings.TrimSpace(page.Title) + " (" + strings.TrimSpace(page.Path) + "). Tools: " + names + "."
	if ctx := compactPageContext(page.Context, pageContextRunes); ctx != "" {
		line += " Context: " + ctx
	}
	return strings.Join(strings.Fields(line), " ")
}

func compactPageContext(raw json.RawMessage, limit int) string {
	text := strings.Join(strings.Fields(string(raw)), " ")
	if text == "" || text == "null" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes)
}

func findPageTool(tools []domain.PageTool, name string) (domain.PageTool, bool) {
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return domain.PageTool{}, false
}

func canonicalObject(raw json.RawMessage) (json.RawMessage, error) {
	if strings.TrimSpace(string(raw)) == "" || strings.TrimSpace(string(raw)) == "null" {
		return json.RawMessage("{}"), nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, errors.New("args must be an object")
	}
	out, err := json.Marshal(value)
	return out, err
}

func clonePage(page domain.Page) domain.Page {
	if page.Context != nil {
		page.Context = append(json.RawMessage(nil), page.Context...)
	}
	if page.Tools != nil {
		tools := make([]domain.PageTool, len(page.Tools))
		for i, tool := range page.Tools {
			if tool.Parameters != nil {
				tool.Parameters = append(json.RawMessage(nil), tool.Parameters...)
			}
			tools[i] = tool
		}
		page.Tools = tools
	}
	return page
}

func (e *engine) SetPage(page domain.Page) {
	if e.Orb != nil {
		e.Orb.SetPage(page)
	}
	if e.pages == nil {
		e.pages = newPageTools()
	}
	e.pages.store(page)
	e.mu.Lock()
	call := e.live
	e.mu.Unlock()
	e.injectPage(call, false)
}

func (e *engine) bindPage(provider realtime.Provider) {
	setter, ok := provider.(interface{ SetPageLine(func() string) })
	if !ok || e.pages == nil {
		return
	}
	setter.SetPageLine(func() string { return e.pages.currentLine(true) })
}

// setLive records the open voice session. A call is refused while a packaged
// host is asking the daemon to exit, so a session cannot open after that
// check has already observed an idle daemon. Clearing the session always succeeds.
func (e *engine) setLive(call *voiceRun) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if call != nil && (e.held || e.shutting) {
		return false
	}
	e.live = call
	return true
}

func (e *engine) pageTurnBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch e.voice.Phase {
	case domain.VoiceHearing, domain.VoiceThinking, domain.VoiceSpeaking:
		return true
	default:
		return false
	}
}

// injectPage pushes the open-page line into a realtime session that accepts
// silent context. Cascade rebuilds the line on each turn instead, so a
// change cannot pile up as stale context items.
func (e *engine) injectPage(call *voiceRun, see bool) {
	if e.pages == nil || call == nil || call.cascade {
		return
	}
	if !call.Capabilities().ContextOnlyItems {
		return
	}
	line, version := e.pages.lineAndVersion()
	e.mu.Lock()
	same := line == e.pageShown
	e.mu.Unlock()
	if !same {
		if err := call.InjectContext(line); err != nil {
			if e.log != nil {
				e.log.Warn("refresh page context", "err", err)
			}
			return
		}
		e.mu.Lock()
		e.pageShown = line
		e.mu.Unlock()
	}
	if see || !e.pageTurnBusy() {
		if _, now := e.pages.lineAndVersion(); now == version {
			e.pages.note(version)
		}
	}
}
