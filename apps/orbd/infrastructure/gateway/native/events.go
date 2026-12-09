package native

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/gateway/internal/transport"
)

type promptReceipt struct {
	PromptID, EventEpoch string
	LastEventID          int64
}

type envelope struct {
	ID             int64
	V              int
	Type, PromptID string
	Data           json.RawMessage
}

type content struct{ Type, Text, URI, Data, MimeType string }

type update struct {
	SessionUpdate, Title, ToolCallID, Kind, Status string
	Content                                        content
	Entries                                        []struct{ Content, Status string }
}

type projection struct {
	text      strings.Builder
	artifacts []string
	stop      string
	tools     map[string]string
}

func (q *Qwen) await(ctx context.Context, run *turn, receipt promptReceipt) (gateway.Outcome, error) {
	cursor := receipt.LastEventID
	view := &projection{tools: make(map[string]string)}
	for attempt := 0; ; attempt++ {
		headers := clientHeaders(run.clientID)
		headers.Set("Accept", "text/event-stream")
		headers.Set("Last-Event-ID", strconv.FormatInt(cursor, 10))
		if receipt.EventEpoch != "" {
			headers.Set("X-Qwen-Event-Epoch", receipt.EventEpoch)
		}
		res, err := q.http.Open(ctx, http.MethodGet, q.base+sessionPath(run.remoteID, "/events"), headers, nil)
		if err == nil {
			err = q.readEvents(res, receipt, run, view, &cursor)
			res.Body.Close()
		}
		if err == nil {
			return gateway.Outcome{SessionID: run.event.SessionID, StopReason: view.stop,
				Text: strings.TrimSpace(view.text.String()), Artifacts: view.artifacts}, nil
		}
		if ctx.Err() != nil {
			return gateway.Outcome{}, ctx.Err()
		}
		if !errors.Is(err, io.ErrUnexpectedEOF) || attempt == 2 {
			return gateway.Outcome{}, err
		}
		// Replay from the last consumed event. Never submit the prompt again.
		select {
		case <-ctx.Done():
			return gateway.Outcome{}, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
		}
	}
}

func (q *Qwen) readEvents(res *http.Response, receipt promptReceipt, run *turn, view *projection, cursor *int64) error {
	if epoch := res.Header.Get("X-Qwen-Event-Epoch"); receipt.EventEpoch != "" && epoch != "" && epoch != receipt.EventEpoch {
		return errors.New("the Qwen Serve session restarted during the turn")
	}
	return transport.SSE(res.Body, func(sseID string, raw []byte) (bool, error) {
		var event envelope
		if err := json.Unmarshal(raw, &event); err != nil {
			return false, fmt.Errorf("decode Qwen Serve event: %w", err)
		}
		if event.V != 1 {
			return false, errors.New("Qwen Serve returned an unsupported event version")
		}
		if event.ID == 0 {
			event.ID, _ = strconv.ParseInt(sseID, 10, 64)
		}
		if event.ID != 0 {
			if event.ID <= *cursor {
				return false, nil
			}
			*cursor = event.ID
		}
		switch event.Type {
		case "replay_gap", "stream_reset":
			return false, errors.New("Qwen Serve could not replay this turn")
		case "session_died", "session_closed":
			q.mu.Lock()
			delete(q.clients, run.event.SessionID)
			q.mu.Unlock()
			return false, errors.New("the Qwen Serve session ended during the turn")
		}
		if event.PromptID != receipt.PromptID {
			// Resolution may be anonymous when a second host cast the vote.
			// Only clear requests Orb actually saw for this prompt.
			if event.PromptID == "" && (event.Type == "permission_resolved" || event.Type == "permission_already_resolved") {
				q.permissionEvent(run, event)
			}
			return false, nil
		}
		switch event.Type {
		case "turn_complete":
			var result struct{ StopReason string }
			if len(event.Data) != 0 && string(event.Data) != "null" {
				if err := json.Unmarshal(event.Data, &result); err != nil {
					return false, err
				}
			}
			// Qwen-Live-Harness treats an omitted stop reason as a finished
			// turn and only stopReason "cancelled" as a failed turn.
			if result.StopReason == "" {
				result.StopReason = "end_turn"
			}
			view.stop = result.StopReason
			return true, nil
		case "prompt_cancelled":
			view.stop = "cancelled"
			return true, nil
		case "turn_error":
			return false, errors.New("Qwen Serve could not complete the turn")
		case "session_update":
			var data struct{ Update update }
			if err := json.Unmarshal(event.Data, &data); err != nil {
				return false, err
			}
			if out := view.apply(data.Update); out.Kind != "" {
				q.publish(run, out)
			}
		case "permission_request", "permission_resolved", "permission_already_resolved":
			q.permissionEvent(run, event)
		}
		return false, nil
	})
}

func (p *projection) apply(u update) gateway.Event {
	out := gateway.Event{}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		switch u.Content.Type {
		case "text":
			if p.text.Len()+len(u.Content.Text) <= 1<<20 {
				p.text.WriteString(u.Content.Text)
			}
			out.Kind, out.Text = gateway.EvText, p.text.String()
		case "resource_link":
			p.artifacts = append(p.artifacts, u.Content.URI)
		case "image", "audio":
			p.artifacts = append(p.artifacts, "data:"+u.Content.MimeType+";base64,"+u.Content.Data)
		}
	case "agent_thought_chunk":
		out.Kind = gateway.EvThought
	case "tool_call", "tool_call_update":
		title := gateway.SafeDetail(u.Title, 160)
		if title != "" {
			p.tools[u.ToolCallID] = title
		}
		out = gateway.Event{Kind: gateway.EvTool, ToolTitle: p.tools[u.ToolCallID], ToolID: u.ToolCallID, ToolKind: u.Kind, ToolState: u.Status}
	case "plan":
		out.Kind = gateway.EvPlan
		for _, step := range u.Entries {
			out.Plan = append(out.Plan, gateway.PlanStep{Text: gateway.SafeDetail(step.Content, 160), Status: step.Status})
		}
	case "session_info_update":
		out.Kind, out.Text = gateway.EvRenamed, gateway.SafeDetail(u.Title, 160)
	}
	return out
}

func (q *Qwen) permissionEvent(run *turn, event envelope) {
	var data struct {
		RequestID string
		OptionID  string
		Selected  string
		Options   []struct{ OptionID, Name, Kind string }
		ToolCall  struct {
			Title, ToolCallID string
			RawInput          struct{ Description, Command, Path, FilePath, URL string }
		}
	}
	if json.Unmarshal(event.Data, &data) != nil || data.RequestID == "" {
		return
	}
	out := gateway.Event{RequestID: data.RequestID}
	q.mu.Lock()
	_, exists := run.permissions[data.RequestID]
	if event.Type == "permission_request" && !exists {
		out.Kind, out.ToolID = gateway.EvPermission, data.ToolCall.ToolCallID
		out.ToolTitle = gateway.SafeDetail(data.ToolCall.Title, 160)
		input := data.ToolCall.RawInput
		out.Text = gateway.SafeDetail(strings.Join([]string{input.Description, input.Command, input.Path, input.FilePath, input.URL}, " "), 500)
		for _, option := range data.Options {
			out.Options = append(out.Options, gateway.Option{ID: option.OptionID, Name: gateway.SafeDetail(option.Name, 80), Kind: option.Kind})
		}
		run.permissions[data.RequestID] = out.Options
	} else if event.Type != "permission_request" && exists {
		out.Kind = gateway.EvPermissionResolved
		out.Text = data.OptionID
		if out.Text == "" {
			out.Text = data.Selected
		}
		delete(run.permissions, data.RequestID)
	}
	q.mu.Unlock()
	if out.Kind != "" {
		q.publish(run, out)
	}
}
