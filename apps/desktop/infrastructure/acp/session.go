package acp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/coder/acp-go-sdk"
	"orb.local/core/application"
	"orb.local/core/domain"
)

// running is one Orb session and the ACP process that serves it.
type running struct {
	id    domain.SessionID
	agent domain.Agent
	cwd   string
	probe bool

	acp  *acp.ClientSideConnection
	proc process
	bus  *bus
	out  *respGate
	init acp.InitializeResponse

	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	closed    bool
	prompting bool
	remote    acp.SessionId
	tools     map[string]*domain.ToolCall
	agentText chunkState
	thought   chunkState
	userText  chunkState
	nextPerm  int
	nextTerm  int

	permMu  sync.Mutex
	permCur *permWait
	permQ   []*permWait
	grants  []grant

	termMu sync.Mutex
	terms  map[string]*terminal
}

type permWait struct {
	req    domain.PermissionRequest
	tool   string
	kind   string
	detail string
	once   sync.Once
	done   chan struct{}
	option string
	cancel bool
}

func (p *permWait) finish(option string, cancel bool) {
	p.once.Do(func() {
		p.option = option
		p.cancel = cancel
		close(p.done)
	})
}

type grant struct {
	toolKind string
	detail   string
	always   bool
}

type terminal struct {
	cmd    *exec.Cmd
	buf    *capBuf
	done   chan struct{}
	mu     sync.Mutex
	code   *int64
	signal *string
	exited bool
}

type capBuf struct {
	mu    sync.Mutex
	buf   []byte
	max   int
	trunc bool
}

func (b *capBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if b.max > 0 && len(b.buf) > b.max {
		b.trunc = true
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.max:]...)
		for len(b.buf) > 0 && !utf8.RuneStart(b.buf[0]) {
			b.buf = b.buf[1:]
		}
	}
	return len(p), nil
}

func (b *capBuf) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf), b.trunc
}

type client struct{ s *running }

func (c *client) SessionUpdate(ctx context.Context, params acp.SessionNotification) error {
	if c.s.probe {
		return nil
	}
	c.s.onUpdate(params.Update)
	return nil
}

func (c *client) RequestPermission(ctx context.Context, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	if c.s.probe || c.s.isClosed() {
		return permissionCancelled(), nil
	}
	return c.s.requestPermission(ctx, params)
}

func (c *client) ReadTextFile(ctx context.Context, params acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	path, err := inside(c.s.cwd, params.Path)
	if err != nil {
		return acp.ReadTextFileResponse{}, acp.NewInvalidParams(map[string]any{"error": err.Error()})
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return acp.ReadTextFileResponse{}, acp.NewInvalidParams(map[string]any{"error": err.Error()})
	}
	if len(b) > 8<<20 {
		return acp.ReadTextFileResponse{}, acp.NewRequestError(-32603, "file is too large", nil)
	}
	return acp.ReadTextFileResponse{Content: sliceLines(string(b), params.Line, params.Limit)}, nil
}

func (c *client) WriteTextFile(ctx context.Context, params acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	path, err := inside(c.s.cwd, params.Path)
	if err != nil {
		return acp.WriteTextFileResponse{}, acp.NewInvalidParams(map[string]any{"error": err.Error()})
	}
	if !c.s.consume(true, path, "") {
		return acp.WriteTextFileResponse{}, acp.NewRequestError(-32603, "permission required", nil)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return acp.WriteTextFileResponse{}, acp.NewInternalError(map[string]any{"error": err.Error()})
	}
	if err := os.WriteFile(path, []byte(params.Content), 0o644); err != nil {
		return acp.WriteTextFileResponse{}, acp.NewInternalError(map[string]any{"error": err.Error()})
	}
	return acp.WriteTextFileResponse{}, nil
}

func (c *client) CreateTerminal(ctx context.Context, params acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	dir := c.s.cwd
	if params.Cwd != nil && *params.Cwd != "" {
		var err error
		dir, err = inside(c.s.cwd, *params.Cwd)
		if err != nil {
			return acp.CreateTerminalResponse{}, acp.NewInvalidParams(map[string]any{"error": err.Error()})
		}
	}
	if !c.s.consume(false, "", params.Command) {
		return acp.CreateTerminalResponse{}, acp.NewRequestError(-32603, "permission required", nil)
	}
	id, err := c.s.startTerm(params, dir)
	if err != nil {
		return acp.CreateTerminalResponse{}, acp.NewInternalError(map[string]any{"error": err.Error()})
	}
	return acp.CreateTerminalResponse{TerminalId: acp.TerminalId(id)}, nil
}

func (c *client) TerminalOutput(ctx context.Context, params acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	t := c.s.term(string(params.TerminalId))
	if t == nil {
		return acp.TerminalOutputResponse{}, acp.NewInvalidParams(map[string]any{"error": "unknown terminal"})
	}
	out, trunc := t.buf.snapshot()
	resp := acp.TerminalOutputResponse{Output: out, Truncated: trunc}
	t.mu.Lock()
	if t.exited {
		resp.ExitStatus = &acp.TerminalExitStatus{ExitCode: t.code, Signal: t.signal}
	}
	t.mu.Unlock()
	return resp, nil
}

func (c *client) WaitForTerminalExit(ctx context.Context, params acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	t := c.s.term(string(params.TerminalId))
	if t == nil {
		return acp.WaitForTerminalExitResponse{}, acp.NewInvalidParams(map[string]any{"error": "unknown terminal"})
	}
	select {
	case <-t.done:
	case <-ctx.Done():
		return acp.WaitForTerminalExitResponse{}, ctx.Err()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return acp.WaitForTerminalExitResponse{ExitCode: t.code, Signal: t.signal}, nil
}

func (c *client) KillTerminal(ctx context.Context, params acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	c.s.killTerm(string(params.TerminalId))
	return acp.KillTerminalResponse{}, nil
}

func (c *client) ReleaseTerminal(ctx context.Context, params acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	c.s.releaseTerm(string(params.TerminalId))
	return acp.ReleaseTerminalResponse{}, nil
}

func (c *client) CreateElicitation(ctx context.Context, params acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{Cancel: &acp.CreateElicitationCancel{Action: "cancel"}}, nil
}

func (c *client) CompleteElicitation(ctx context.Context, params acp.CompleteElicitationNotification) error {
	return nil
}

func permissionCancelled() acp.RequestPermissionResponse {
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}
}

func permissionSelected(id string) acp.RequestPermissionResponse {
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(acp.PermissionOptionId(id))}
}

func (s *running) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *running) emit(ev application.AgentEvent) {
	ev.Session = s.id
	if s.bus != nil && !s.probe {
		s.bus.push(ev)
	}
}

func (s *running) onUpdate(u acp.SessionUpdate) {
	switch {
	case u.AgentMessageChunk != nil:
		s.onChunk(domain.EntryAgent, u.AgentMessageChunk.Content, u.AgentMessageChunk.MessageId)
	case u.AgentThoughtChunk != nil:
		s.onChunk(domain.EntryThought, u.AgentThoughtChunk.Content, u.AgentThoughtChunk.MessageId)
	case u.UserMessageChunk != nil:
		s.onChunk(domain.EntryUser, u.UserMessageChunk.Content, u.UserMessageChunk.MessageId)
	case u.ToolCall != nil:
		s.onTool(*u.ToolCall)
	case u.ToolCallUpdate != nil:
		s.onToolUpdate(*u.ToolCallUpdate)
	case u.Plan != nil:
		s.emit(application.AgentEvent{
			Kind:  application.AgentEntry,
			Entry: domain.Entry{At: time.Now(), Kind: domain.EntryPlan, Plan: planSteps(u.Plan.Entries)},
		})
	case u.SessionInfoUpdate != nil:
		if title, ok := u.SessionInfoUpdate.Title.Value(); ok && strings.TrimSpace(title) != "" {
			s.emit(application.AgentEvent{
				Kind:  application.AgentRenamed,
				Entry: domain.Entry{At: time.Now(), Kind: domain.EntryStatus, Text: title},
			})
		}
	}
}

func (s *running) onChunk(kind domain.EntryKind, block acp.ContentBlock, id *acp.MessageId) {
	s.mu.Lock()
	var text string
	switch kind {
	case domain.EntryAgent:
		text = s.agentText.add(id, blockText(block))
	case domain.EntryThought:
		text = s.thought.add(id, blockText(block))
	default:
		text = s.userText.add(id, blockText(block))
	}
	s.mu.Unlock()
	entry := domain.Entry{At: time.Now(), Kind: kind, Text: text}
	if kind == domain.EntryUser {
		entry.By = "you"
	}
	s.emit(application.AgentEvent{Kind: application.AgentEntry, Entry: entry})
}

func (s *running) onTool(call acp.SessionUpdateToolCall) {
	text, diffs := toolBody(call.Content)
	tool := &domain.ToolCall{
		ID:        string(call.ToolCallId),
		Title:     call.Title,
		Kind:      string(call.Kind),
		Status:    domain.ToolStatus(call.Status),
		Locations: locPaths(call.Locations),
		Output:    text,
		Diffs:     diffs,
	}
	s.mu.Lock()
	if s.tools == nil {
		s.tools = map[string]*domain.ToolCall{}
	}
	s.tools[tool.ID] = tool
	cp := cloneTool(*tool)
	s.mu.Unlock()
	s.emit(application.AgentEvent{
		Kind:  application.AgentEntry,
		Entry: domain.Entry{At: time.Now(), Kind: domain.EntryTool, Tool: &cp},
	})
}

func (s *running) onToolUpdate(up acp.SessionToolCallUpdate) {
	id := string(up.ToolCallId)
	s.mu.Lock()
	if s.tools == nil {
		s.tools = map[string]*domain.ToolCall{}
	}
	tool := s.tools[id]
	if tool == nil {
		tool = &domain.ToolCall{ID: id}
		s.tools[id] = tool
	}
	if title, ok := up.Title.Value(); ok {
		tool.Title = title
	}
	if kind, ok := up.Kind.Value(); ok {
		tool.Kind = string(kind)
	}
	if status, ok := up.Status.Value(); ok {
		tool.Status = domain.ToolStatus(status)
	}
	if locs, ok := up.Locations.Value(); ok {
		tool.Locations = locPaths(locs)
	}
	if content, ok := up.Content.Value(); ok {
		text, diffs := toolBody(content)
		tool.Output = text
		tool.Diffs = diffs
	}
	cp := cloneTool(*tool)
	s.mu.Unlock()
	s.emit(application.AgentEvent{
		Kind:  application.AgentEntry,
		Entry: domain.Entry{At: time.Now(), Kind: domain.EntryTool, Tool: &cp},
	})
}

func (s *running) requestPermission(ctx context.Context, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	title, _ := params.ToolCall.Title.Value()
	kind, _ := params.ToolCall.Kind.Value()
	raw, _ := params.ToolCall.RawInput.Value()
	s.mu.Lock()
	s.nextPerm++
	n := s.nextPerm
	s.mu.Unlock()
	pw := &permWait{
		req: domain.PermissionRequest{
			ID:      permID(n),
			Title:   title,
			Kind:    string(kind),
			Detail:  detailFromRaw(raw),
			Options: permissionOptions(params.Options),
			At:      time.Now(),
		},
		tool:   string(params.ToolCall.ToolCallId),
		kind:   string(kind),
		detail: detailFromRaw(raw),
		done:   make(chan struct{}),
	}
	s.permMu.Lock()
	if s.permCur == nil {
		s.permCur = pw
		s.permMu.Unlock()
		s.emitPerm(pw)
	} else {
		s.permQ = append(s.permQ, pw)
		s.permMu.Unlock()
	}
	select {
	case <-pw.done:
	case <-ctx.Done():
		pw.finish("", true)
	case <-s.ctx.Done():
		pw.finish("", true)
	}
	if next := s.advance(pw); next != nil {
		s.emitPerm(next)
	}
	if pw.cancel || pw.option == "" {
		return permissionCancelled(), nil
	}
	if k, ok := optionKind(pw.req.Options, pw.option); ok && (k == domain.AllowOnce || k == domain.AllowAlways) {
		s.permMu.Lock()
		s.grants = append(s.grants, grant{
			toolKind: pw.kind,
			detail:   pw.detail,
			always:   k == domain.AllowAlways,
		})
		s.permMu.Unlock()
	}
	return permissionSelected(pw.option), nil
}

func permID(n int) string {
	return "perm-" + itoa(n)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func (s *running) emitPerm(pw *permWait) {
	req := pw.req
	req.Options = append([]domain.PermissionOption(nil), pw.req.Options...)
	s.emit(application.AgentEvent{Kind: application.AgentPermission, Permission: &req})
}

func (s *running) advance(finished *permWait) *permWait {
	s.permMu.Lock()
	defer s.permMu.Unlock()
	if s.permCur != finished {
		filtered := s.permQ[:0]
		for _, q := range s.permQ {
			if q != finished {
				filtered = append(filtered, q)
			}
		}
		s.permQ = filtered
		return nil
	}
	s.permCur = nil
	if len(s.permQ) == 0 {
		return nil
	}
	next := s.permQ[0]
	s.permQ = s.permQ[1:]
	s.permCur = next
	return next
}

func (s *running) answer(requestID, optionID string) error {
	s.permMu.Lock()
	pw := s.findPerm(requestID)
	s.permMu.Unlock()
	if pw == nil {
		return &problemErr{text: "That permission request is no longer open."}
	}
	if _, ok := optionKind(pw.req.Options, optionID); !ok {
		return &problemErr{text: "That is not one of the offered answers."}
	}
	pw.finish(optionID, false)
	return nil
}

func (s *running) findPerm(id string) *permWait {
	if s.permCur != nil && s.permCur.req.ID == id {
		return s.permCur
	}
	for _, q := range s.permQ {
		if q.req.ID == id {
			return q
		}
	}
	return nil
}

func (s *running) cancelPerms() {
	s.permMu.Lock()
	var open []*permWait
	if s.permCur != nil {
		open = append(open, s.permCur)
	}
	open = append(open, s.permQ...)
	s.permCur = nil
	s.permQ = nil
	s.permMu.Unlock()
	if len(open) == 0 {
		return
	}
	// The answer has to be on the wire before session/cancel. Agents read
	// stdin in order, and a cancel that arrives first aborts the permission
	// call instead of delivering outcome "cancelled".
	done := s.out.arm(len(open))
	for _, pw := range open {
		pw.finish("", true)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// respGate wraps the agent's stdin. arm waits until n permission responses
// whose outcome is cancelled have been written.
type respGate struct {
	w    io.Writer
	mu   sync.Mutex
	need int
	seen int
	ch   chan struct{}
}

func (g *respGate) Write(p []byte) (int, error) {
	n, err := g.w.Write(p)
	if bytes.Contains(p, []byte(`"cancelled"`)) {
		g.note()
	}
	return n, err
}

func (g *respGate) note() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ch == nil {
		return
	}
	g.seen++
	if g.seen >= g.need {
		close(g.ch)
		g.ch = nil
	}
}

func (g *respGate) arm(n int) <-chan struct{} {
	ch := make(chan struct{})
	if n <= 0 {
		close(ch)
		return ch
	}
	g.mu.Lock()
	g.need = n
	g.seen = 0
	g.ch = ch
	g.mu.Unlock()
	return ch
}

func (s *running) consume(write bool, path, command string) bool {
	s.permMu.Lock()
	defer s.permMu.Unlock()
	for i, g := range s.grants {
		if !covers(g, write, path, command) {
			continue
		}
		if !g.always {
			s.grants = append(s.grants[:i], s.grants[i+1:]...)
		}
		return true
	}
	return false
}

func covers(g grant, write bool, path, command string) bool {
	if write {
		switch g.toolKind {
		case "edit", "delete", "move":
			return true
		default:
			return path != "" && (g.detail == path || strings.Contains(g.detail, path))
		}
	}
	if g.toolKind == "execute" || g.toolKind == "other" || g.toolKind == "" {
		return true
	}
	return command != "" && g.detail != "" && strings.Contains(g.detail, command)
}

func (s *running) startTerm(params acp.CreateTerminalRequest, dir string) (string, error) {
	limit := 1 << 20
	if params.OutputByteLimit != nil && *params.OutputByteLimit > 0 {
		limit = int(*params.OutputByteLimit)
	}
	env := s.envOverlay(params.Env)
	bin := params.Command
	if !strings.Contains(bin, "/") {
		if found, ok := lookPathEnv(env, bin); ok {
			bin = found
		}
	}
	cmd := exec.Command(bin, params.Args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	buf := &capBuf{max: limit}
	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		return "", err
	}
	t := &terminal{cmd: cmd, buf: buf, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		code, sig := exitOf(err)
		t.mu.Lock()
		t.code = code
		t.signal = sig
		t.exited = true
		t.mu.Unlock()
		close(t.done)
	}()
	s.termMu.Lock()
	if s.terms == nil {
		s.terms = map[string]*terminal{}
	}
	s.nextTerm++
	id := "term-" + itoa(s.nextTerm)
	s.terms[id] = t
	s.termMu.Unlock()
	return id, nil
}

func (s *running) envOverlay(extra []acp.EnvVariable) []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+len(extra))
	skip := map[string]struct{}{}
	for _, e := range extra {
		skip[e.Name] = struct{}{}
	}
	for _, e := range base {
		k, _, ok := strings.Cut(e, "=")
		if !ok || scrubKey(k) {
			continue
		}
		if _, drop := skip[k]; drop {
			continue
		}
		env = append(env, e)
	}
	for _, e := range extra {
		env = append(env, e.Name+"="+e.Value)
	}
	return env
}

func lookPathEnv(env []string, name string) (string, bool) {
	var path string
	for _, e := range env {
		k, v, ok := strings.Cut(e, "=")
		if ok && k == "PATH" {
			path = v
			break
		}
	}
	for _, dir := range filepathSplit(path) {
		p := dir + string(os.PathSeparator) + name
		if executable(p) {
			return p, true
		}
	}
	return "", false
}

func (s *running) term(id string) *terminal {
	s.termMu.Lock()
	defer s.termMu.Unlock()
	return s.terms[id]
}

func (s *running) killTerm(id string) {
	t := s.term(id)
	if t == nil || t.cmd.Process == nil {
		return
	}
	if pid := t.cmd.Process.Pid; pid > 1 {
		_ = syscall.Kill(-pid, syscall.SIGTERM)
	}
}

func (s *running) releaseTerm(id string) {
	s.killTerm(id)
	s.termMu.Lock()
	delete(s.terms, id)
	s.termMu.Unlock()
}

func (s *running) killTerms() {
	s.termMu.Lock()
	ids := make([]string, 0, len(s.terms))
	for id := range s.terms {
		ids = append(ids, id)
	}
	s.termMu.Unlock()
	for _, id := range ids {
		s.releaseTerm(id)
	}
}

func (s *running) shutdown() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.cancelPerms()
	if s.cancel != nil {
		s.cancel()
	}
	s.killTerms()
	if s.proc != nil {
		s.proc.kill()
	}
}

func exitOf(err error) (*int64, *string) {
	if err == nil {
		z := int64(0)
		return &z, nil
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return nil, nil
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
		if ws.Signaled() {
			sig := ws.Signal().String()
			return nil, &sig
		}
		c := int64(ws.ExitStatus())
		return &c, nil
	}
	c := int64(ee.ExitCode())
	return &c, nil
}

func sliceLines(content string, line, limit *int64) string {
	if line == nil && limit == nil {
		return content
	}
	lines := strings.Split(content, "\n")
	start := 0
	if line != nil && *line > 1 {
		start = int(*line - 1)
		if start > len(lines) {
			start = len(lines)
		}
	}
	end := len(lines)
	if limit != nil && *limit >= 0 {
		n := int(*limit)
		if n < end-start {
			end = start + n
		}
	}
	if start > end {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

func filepathSplit(path string) []string {
	if path == "" {
		return nil
	}
	return strings.Split(path, string(os.PathListSeparator))
}
