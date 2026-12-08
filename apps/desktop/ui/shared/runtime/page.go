package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"orb.local/core/domain"
)

// PageAction is a tool the open page offers Orb, with what carries it out:
// its summary goes back to the agent (ADR 013, AG-UI's frontend tools).
// Run changes the window and runs on the main thread; Work talks to Orb or
// the surfaces and runs off it, as a click's change does. Set one.
type PageAction struct {
	Tool domain.PageTool
	Run  func(args json.RawMessage) (summary string, err error)
	Work func(args json.RawMessage) (summary string, err error)
}

// PageDecl is what the open page tells Orb each frame: its title, what it
// shows (any JSON-able value, compact and free of secrets) and its tools.
type PageDecl struct {
	Title   string
	Context any
	Actions []PageAction
}

// page is the store's record of the open page. Main thread.
type pageRecord struct {
	page    domain.Page
	actions map[string]PageAction
	sent    []byte
}

// ErrPageMoved means the page changed between Orb's look and its call.
var ErrPageMoved = errors.New("the page has changed; look at it again")

// DeclarePage records the open page at path and tells Orb when it changed.
// Call it on the main thread, once per frame, for the page shown.
func (s *Store) DeclarePage(path string, d PageDecl) {
	ctx, _ := json.Marshal(d.Context)
	if string(ctx) == "null" {
		ctx = nil
	}
	p := domain.Page{Path: path, Title: d.Title, Context: ctx}
	actions := make(map[string]PageAction, len(d.Actions))
	for _, a := range d.Actions {
		if a.Tool.Name == "" || (a.Run == nil) == (a.Work == nil) {
			continue
		}
		if a.Tool.Parameters == nil {
			a.Tool.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		p.Tools = append(p.Tools, a.Tool)
		actions[a.Tool.Name] = a
	}
	sig, _ := json.Marshal(p)
	r := &s.page
	r.actions = actions
	if bytes.Equal(sig, r.sent) {
		return
	}
	r.sent = sig
	p.Version = r.page.Version + 1
	r.page = p
	if s.Orb != nil {
		s.Orb.SetPage(p)
	}
}

// Page returns the open page as last declared. Main thread.
func (s *Store) Page() domain.Page { return s.page.page }

// PreparePageTool finds the tool a call names on the open page. Call it on
// the main thread; a call made against an older version of the page, or
// naming no tool of it, gets the result to answer with instead.
func (s *Store) PreparePageTool(call domain.PageToolCall) (PageAction, *domain.PageToolResult) {
	r := &s.page
	if call.Version != 0 && call.Version != r.page.Version {
		return PageAction{}, &domain.PageToolResult{Error: ErrPageMoved.Error(), Page: pagePtr(r.page)}
	}
	a, ok := r.actions[call.Name]
	if !ok {
		return PageAction{}, &domain.PageToolResult{Error: fmt.Sprintf("%q is not a tool of this page", call.Name), Page: pagePtr(r.page)}
	}
	return a, nil
}

// Result turns what a tool came to into the answer for the agent.
func Result(summary string, err error) domain.PageToolResult {
	if err != nil {
		return domain.PageToolResult{Error: err.Error()}
	}
	return domain.PageToolResult{OK: true, Summary: summary}
}

// RunPageTool runs a call entirely on the calling goroutine, the main
// thread: for tests and the headless window.
func (s *Store) RunPageTool(call domain.PageToolCall) domain.PageToolResult {
	a, refused := s.PreparePageTool(call)
	if refused != nil {
		return *refused
	}
	args := call.Args
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if a.Run != nil {
		return Result(a.Run(args))
	}
	return Result(a.Work(args))
}

func pagePtr(p domain.Page) *domain.Page { return &p }

// Args decodes a page tool's arguments into v, with a plain error.
func Args(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("the arguments do not fit: %w", err)
	}
	return nil
}

// Schema builds a JSON Schema object from properties and required names.
func Schema(required []string, properties map[string]any) json.RawMessage {
	if properties == nil {
		properties = map[string]any{}
	}
	out, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required})
	return out
}

// Str is a string property for Schema; values, when given, are its enum.
func Str(description string, values ...string) map[string]any {
	p := map[string]any{"type": "string", "description": description}
	if len(values) > 0 {
		p["enum"] = values
	}
	return p
}
