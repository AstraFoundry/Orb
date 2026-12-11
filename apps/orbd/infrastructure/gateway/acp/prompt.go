package acp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/gateway"
)

type prompt struct {
	adapter   *Adapter
	peer      *peer
	binding   gateway.SessionBinding
	taskID    string
	ctx       context.Context
	mu        sync.Mutex
	cancelMu  sync.Mutex
	cancelled bool
	done      bool
	text      strings.Builder
	title     string
	artifacts []string
	requests  map[string]*question
}

func (a *Adapter) run(ctx context.Context, work gateway.Work, binding gateway.SessionBinding, synthesis bool) (out gateway.Outcome, err error) {
	p, binding, err := a.bind(ctx, binding)
	if err != nil {
		return out, err
	}
	return a.runPrompt(ctx, work, p, binding, synthesis)
}

func (a *Adapter) runPrompt(ctx context.Context, work gateway.Work, p *peer, binding gateway.SessionBinding, synthesis bool) (out gateway.Outcome, err error) {
	if len(work.Images) != 0 && !p.init.AgentCapabilities.PromptCapabilities.Image {
		return out, gateway.ErrUnsupported
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	run := &prompt{adapter: a, peer: p, binding: binding, taskID: work.TaskID, ctx: ctx, requests: make(map[string]*question)}
	a.openMu.Lock()
	if a.isArchived(binding) {
		a.openMu.Unlock()
		return out, gateway.ErrSession
	}
	a.mu.Lock()
	if a.closed || a.active[binding.ID] != nil {
		err := gateway.ErrBusy
		if a.closed {
			err = gateway.ErrClosed
		}
		a.mu.Unlock()
		a.openMu.Unlock()
		return out, err
	}
	a.active[binding.ID] = run
	a.mu.Unlock()
	a.openMu.Unlock()
	p.setPrompt(sdk.SessionId(binding.RemoteID), run)
	defer func() {
		p.setPrompt(sdk.SessionId(binding.RemoteID), nil)
		a.mu.Lock()
		delete(a.active, binding.ID)
		a.mu.Unlock()
		run.publish(gateway.EndTurn(out.StopReason, err))
	}()
	run.publish(gateway.Event{Kind: gateway.EvSession})
	if synthesis {
		run.publish(gateway.Event{Kind: gateway.EvFinalizing})
	}
	if binding.Role == gateway.Coordinator {
		if current, ok := a.sessions.Get(a.cfg.ID, binding.Owner, binding.ID); ok {
			binding.PromptTurns = current.PromptTurns
		}
		// Rounds 1, 21, 41, … carry the standing prefix. A missing count is zero.
		if binding.PromptTurns%coordinatorRefreshInterval == 0 {
			work.Instruction = coordinatorPrefix(p.init.AgentCapabilities.McpCapabilities.Http) + "\n\n" + work.Instruction
		}
	}

	// A cancelled caller cannot release the session while its old prompt
	// can still emit updates. Wait for the ACP stop response after cancelling.
	requestCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	type response struct {
		prompt sdk.PromptResponse
		err    error
	}
	done := make(chan response, 1)
	go func() {
		value, err := p.conn.Prompt(requestCtx, sdk.PromptRequest{SessionId: sdk.SessionId(binding.RemoteID), Prompt: blocks(work)})
		done <- response{prompt: value, err: err}
	}()
	var result response
	select {
	case result = <-done:
	case <-ctx.Done():
		cancelCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = run.cancel(cancelCtx)
		select {
		case <-done:
		case <-cancelCtx.Done():
			// The peer cannot safely associate future updates after an
			// unacknowledged cancellation. Reinitialize before the next turn.
			p.proc.kill()
		}
		release()
		return out, ctx.Err()
	}
	run.mu.Lock()
	run.done = true
	out = gateway.Outcome{SessionID: binding.ID, StopReason: string(result.prompt.StopReason),
		Text: run.text.String(), Artifacts: run.artifacts}
	if run.title != "" {
		binding.Title = run.title
	}
	run.mu.Unlock()
	if result.err != nil {
		return out, fmt.Errorf("run ACP prompt: %w", result.err)
	}
	if binding.Role == gateway.Coordinator {
		binding.PromptTurns++
	}
	binding.UpdatedAt = time.Now()
	if err := a.sessions.Save(context.WithoutCancel(ctx), binding); err != nil {
		return out, err
	}
	return out, nil
}

func (p *prompt) cancel(ctx context.Context) error {
	p.cancelMu.Lock()
	defer p.cancelMu.Unlock()
	if p.cancelled {
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	err := p.peer.conn.Cancel(ctx, sdk.CancelNotification{SessionId: sdk.SessionId(p.binding.RemoteID)})
	p.cancelled = err == nil
	return err
}

func (p *prompt) publish(event gateway.Event) {
	event.Agent, event.TaskID, event.SessionID = p.binding.AgentID, p.taskID, p.binding.ID
	p.adapter.events.Publish(event)
}

func encode(bytes []byte) string { return base64.StdEncoding.EncodeToString(bytes) }

func steeringResult(raw json.RawMessage, err error) error {
	if err != nil {
		return fmt.Errorf("steer ACP turn: %w", err)
	}
	var result struct {
		Accepted        bool
		Status, Outcome string
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if result.Accepted || result.Status == "accepted" || result.Outcome == "accepted" {
		return nil
	}
	return errors.New("the ACP agent did not accept the update")
}
