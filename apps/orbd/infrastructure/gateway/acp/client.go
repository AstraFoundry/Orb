package acp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"unicode/utf8"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
)

type client struct {
	adapter *Adapter
	mu      sync.Mutex
	prompts map[sdk.SessionId]*prompt
}

type question struct {
	kind     gateway.EventKind
	options  []gateway.Option
	validate func(string) bool
	answer   chan string
}

var _ sdk.Client = (*client)(nil)

func (c *client) setPrompt(id sdk.SessionId, run *prompt) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if run == nil {
		delete(c.prompts, id)
	} else {
		c.prompts[id] = run
	}
}

func (c *client) prompt(id sdk.SessionId) *prompt {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.prompts[id]
}

func (c *client) SessionUpdate(_ context.Context, n sdk.SessionNotification) error {
	p := c.prompt(n.SessionId)
	if p == nil {
		return nil
	}
	u := n.Update
	ev := gateway.Event{}
	p.mu.Lock()
	if p.done {
		p.mu.Unlock()
		return nil
	}
	switch {
	case u.AgentMessageChunk != nil:
		content := u.AgentMessageChunk.Content
		switch {
		case content.Text != nil:
			if p.text.Len()+len(content.Text.Text) <= 1<<20 {
				p.text.WriteString(content.Text.Text)
			}
			ev.Kind, ev.Text = gateway.EvText, p.text.String()
		case content.ResourceLink != nil:
			p.artifacts = append(p.artifacts, content.ResourceLink.Uri)
		case content.Image != nil:
			p.artifacts = append(p.artifacts, "data:"+content.Image.MimeType+";base64,"+content.Image.Data)
		case content.Audio != nil:
			p.artifacts = append(p.artifacts, "data:"+content.Audio.MimeType+";base64,"+content.Audio.Data)
		}
	case u.AgentThoughtChunk != nil:
		ev.Kind = gateway.EvThought
	case u.ToolCall != nil:
		call := u.ToolCall
		ev = gateway.Event{Kind: gateway.EvTool, ToolID: string(call.ToolCallId), ToolTitle: gateway.SafeDetail(call.Title, 160),
			ToolKind: string(call.Kind), ToolState: string(call.Status), Diffs: toolDiffs(call.Content)}
	case u.ToolCallUpdate != nil:
		call := u.ToolCallUpdate
		title, _ := call.Title.Value()
		kind, _ := call.Kind.Value()
		state, _ := call.Status.Value()
		var diffs []gateway.FileDiff
		if content, ok := call.Content.Value(); ok {
			diffs = toolDiffs(content)
		}
		ev = gateway.Event{Kind: gateway.EvTool, ToolID: string(call.ToolCallId), ToolTitle: gateway.SafeDetail(title, 160), ToolKind: string(kind), ToolState: string(state), Diffs: diffs}
	case u.Plan != nil:
		ev.Kind = gateway.EvPlan
		for _, step := range u.Plan.Entries {
			ev.Plan = append(ev.Plan, gateway.PlanStep{Text: gateway.SafeDetail(step.Content, 160), Status: string(step.Status)})
		}
	case u.SessionInfoUpdate != nil:
		if title, ok := u.SessionInfoUpdate.Title.Value(); ok {
			p.title = gateway.SafeDetail(title, 160)
			ev.Kind, ev.Text = gateway.EvRenamed, p.title
		}
	}
	p.mu.Unlock()
	if ev.Kind != "" {
		p.publish(ev)
	}
	return nil
}

func (c *client) RequestPermission(ctx context.Context, r sdk.RequestPermissionRequest) (sdk.RequestPermissionResponse, error) {
	cancel := sdk.RequestPermissionResponse{Outcome: sdk.RequestPermissionOutcome{Cancelled: &sdk.RequestPermissionOutcomeCancelled{Outcome: "cancelled"}}}
	p := c.prompt(r.SessionId)
	if p == nil {
		return cancel, nil
	}
	ev := gateway.Event{Kind: gateway.EvPermission, ToolID: string(r.ToolCall.ToolCallId)}
	title, _ := r.ToolCall.Title.Value()
	kind, _ := r.ToolCall.Kind.Value()
	ev.ToolTitle = gateway.SafeDetail(title, 160)
	ev.ToolKind = string(kind)
	raw, _ := r.ToolCall.RawInput.Value()
	var input map[string]json.RawMessage
	if json.Unmarshal(raw, &input) == nil {
		var details []string
		for _, key := range []string{"description", "command", "path", "filePath", "file_path", "url", "query"} {
			var detail string
			if json.Unmarshal(input[key], &detail) == nil && detail != "" {
				details = append(details, detail)
			}
		}
		ev.Text = gateway.SafeDetail(strings.Join(details, " "), 500)
	}
	for _, option := range r.Options {
		ev.Options = append(ev.Options, gateway.Option{ID: string(option.OptionId), Name: gateway.SafeDetail(option.Name, 80), Kind: string(option.Kind)})
	}
	answer, accepted := p.ask(ctx, ev, nil)
	if !accepted || answer == "" {
		return cancel, nil
	}
	return sdk.RequestPermissionResponse{Outcome: sdk.RequestPermissionOutcome{Selected: &sdk.RequestPermissionOutcomeSelected{Outcome: "selected", OptionId: sdk.PermissionOptionId(answer)}}}, nil
}

func (c *client) CreateElicitation(ctx context.Context, r sdk.CreateElicitationRequest) (sdk.CreateElicitationResponse, error) {
	cancel := sdk.CreateElicitationResponse{Cancel: &sdk.CreateElicitationCancel{Action: "cancel"}}
	if r.Form == nil || r.Form.Session == nil || len(r.Form.RequestedSchema.Properties) != 1 {
		return cancel, nil
	}
	p := c.prompt(r.Form.Session.SessionId)
	if p == nil {
		return cancel, nil
	}
	for key, property := range r.Form.RequestedSchema.Properties {
		if property.String == nil {
			return cancel, nil
		}
		ev := gateway.Event{Kind: gateway.EvInput, Text: gateway.SafeDetail(r.Form.Message, 500)}
		for _, item := range property.String.Enum {
			ev.Options = append(ev.Options, gateway.Option{ID: item, Name: gateway.SafeDetail(item, 100)})
		}
		validate := func(value string) bool {
			if strings.TrimSpace(value) == "" {
				return false
			}
			if len(ev.Options) == 0 {
				return true
			}
			for _, option := range ev.Options {
				if option.ID == value {
					return true
				}
			}
			return false
		}
		answer, ok := p.ask(ctx, ev, validate)
		if ok {
			var content sdk.ElicitationContentValue
			bytes, _ := json.Marshal(answer)
			if err := json.Unmarshal(bytes, &content); err != nil {
				return cancel, err
			}
			return sdk.CreateElicitationResponse{Accept: &sdk.CreateElicitationAccept{Action: "accept", Content: map[string]sdk.ElicitationContentValue{key: content}}}, nil
		}
	}
	return cancel, nil
}

func (p *prompt) ask(ctx context.Context, ev gateway.Event, validate func(string) bool) (string, bool) {
	ev.RequestID = rand.Text()
	var chosen string
	req := &question{kind: ev.Kind, options: ev.Options, validate: validate, answer: make(chan string, 1)}
	p.mu.Lock()
	if p.done || p.ctx.Err() != nil {
		p.mu.Unlock()
		return "", false
	}
	p.requests[ev.RequestID] = req
	p.mu.Unlock()
	p.publish(ev)
	defer func() {
		p.mu.Lock()
		delete(p.requests, ev.RequestID)
		p.mu.Unlock()
		resolved := gateway.EvPermissionResolved
		if ev.Kind != gateway.EvPermission {
			resolved = gateway.EvInputResolved
		}
		p.publish(gateway.Event{Kind: resolved, RequestID: ev.RequestID, Text: chosen})
	}()
	select {
	case answer := <-req.answer:
		chosen = answer
		return answer, true
	case <-p.ctx.Done():
	case <-ctx.Done():
	}
	return "", false
}

func (a *Adapter) RespondAuthorization(ctx context.Context, id, requestID, optionID string) error {
	return a.answer(ctx, id, requestID, optionID, gateway.EvPermission)
}

func (a *Adapter) RespondInput(ctx context.Context, id, requestID, answer string) error {
	return a.answer(ctx, id, requestID, answer, gateway.EvInput)
}

func (a *Adapter) answer(ctx context.Context, id, requestID, answer string, kind gateway.EventKind) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p := a.running(id)
	if p == nil {
		return gateway.ErrSession
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	req := p.requests[requestID]
	if req == nil || req.kind != kind || p.done || p.ctx.Err() != nil {
		return gateway.ErrSession
	}
	if kind == gateway.EvPermission && answer != "" {
		valid := false
		for _, option := range req.options {
			if option.ID == answer && (option.Kind == "allow_once" || option.Kind == "reject_once") {
				valid = true
			}
		}
		if !valid {
			return gateway.ErrUnsupported
		}
	}
	if req.validate != nil && !req.validate(answer) {
		return errors.New("the answer does not match the agent's input request")
	}
	delete(p.requests, requestID)
	req.answer <- answer
	return nil
}

// As in qwen-audio-agent, the mounted process owns tools and local I/O.
// Orb advertises no host filesystem or terminal capability.
func (*client) ReadTextFile(context.Context, sdk.ReadTextFileRequest) (sdk.ReadTextFileResponse, error) {
	return sdk.ReadTextFileResponse{}, sdk.NewMethodNotFound("fs/read_text_file")
}
func (*client) WriteTextFile(context.Context, sdk.WriteTextFileRequest) (sdk.WriteTextFileResponse, error) {
	return sdk.WriteTextFileResponse{}, sdk.NewMethodNotFound("fs/write_text_file")
}
func (*client) CreateTerminal(context.Context, sdk.CreateTerminalRequest) (sdk.CreateTerminalResponse, error) {
	return sdk.CreateTerminalResponse{}, sdk.NewMethodNotFound("terminal/create")
}
func (*client) KillTerminal(context.Context, sdk.KillTerminalRequest) (sdk.KillTerminalResponse, error) {
	return sdk.KillTerminalResponse{}, sdk.NewMethodNotFound("terminal/kill")
}
func (*client) TerminalOutput(context.Context, sdk.TerminalOutputRequest) (sdk.TerminalOutputResponse, error) {
	return sdk.TerminalOutputResponse{}, sdk.NewMethodNotFound("terminal/output")
}
func (*client) ReleaseTerminal(context.Context, sdk.ReleaseTerminalRequest) (sdk.ReleaseTerminalResponse, error) {
	return sdk.ReleaseTerminalResponse{}, sdk.NewMethodNotFound("terminal/release")
}
func (*client) WaitForTerminalExit(context.Context, sdk.WaitForTerminalExitRequest) (sdk.WaitForTerminalExitResponse, error) {
	return sdk.WaitForTerminalExitResponse{}, sdk.NewMethodNotFound("terminal/wait_for_exit")
}
func (*client) CompleteElicitation(context.Context, sdk.CompleteElicitationNotification) error {
	return nil
}

func toolDiffs(content []sdk.ToolCallContent) []gateway.FileDiff {
	var diffs []gateway.FileDiff
	for _, item := range content {
		if item.Diff == nil {
			continue
		}
		old := ""
		if item.Diff.OldText != nil {
			old = *item.Diff.OldText
		}
		diffs = append(diffs, gateway.FileDiff{Path: item.Diff.Path, OldText: clipDiff(old), NewText: clipDiff(item.Diff.NewText)})
	}
	return diffs
}

func clipDiff(text string) string {
	const limit = 4 << 10
	if len(text) <= limit {
		return text
	}
	text = text[:limit]
	for len(text) > 0 && !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text
}
