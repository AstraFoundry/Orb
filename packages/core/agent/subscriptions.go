package agent

import (
	"context"
	"errors"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/llm"
)

// subscribeTool lets the Main Agent arm a schedule or event for itself
// (ADR 024).
var subscribeTool = llm.Tool{
	Name: "subscribe",
	Description: "Subscribe yourself to a schedule or an event, so you report to the user when it fires: a daily digest, a session finishing, a folder or page changing. " +
		"When it fires you get its instruction as a request. Unsubscribe when its reason is gone.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"kind", "spec", "name", "instruction"},
		"properties": map[string]any{
			"kind":        map[string]any{"type": "string", "enum": []string{"schedule", "session", "watch-path", "watch-url"}},
			"spec":        map[string]string{"type": "string", "description": "schedule: five-field cron in local time; session: finished, waiting or failed (optional :agent); watch-path: absolute path; watch-url: https URL."},
			"name":        map[string]string{"type": "string", "description": "Short name the user sees on the Triggers page, in their language."},
			"instruction": map[string]string{"type": "string", "description": "What to do when it fires, as a self-contained request."},
		},
	},
}

var unsubscribeTool = llm.Tool{
	Name:        "unsubscribe",
	Description: "Cancel one of your subscriptions by id, when its reason is gone.",
	Parameters: map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"id"},
		"properties": map[string]any{
			"id": map[string]string{"type": "string", "description": "Subscription id from subscriptions."},
		},
	},
}

type subscriptionView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Spec        string `json:"spec"`
	Instruction string `json:"instruction"`
	LastFired   string `json:"last_fired,omitempty"`
	LastOutcome string `json:"last_outcome,omitempty"`
}

func subscriptionViews(subs Subscriptions) []subscriptionView {
	if subs == nil {
		return nil
	}
	var out []subscriptionView
	for _, tr := range subs.Subscriptions() {
		v := subscriptionView{ID: string(tr.ID), Name: tr.Name, Kind: string(tr.Kind), Spec: tr.Spec,
			Instruction: limit(tr.Instruction, 300), LastOutcome: limit(tr.LastOutcome, 160)}
		if !tr.LastFired.IsZero() {
			v.LastFired = tr.LastFired.Format("2006-01-02 15:04")
		}
		out = append(out, v)
	}
	return out
}

func (r *run) execSubscription(ctx context.Context, call llm.ToolCall) string {
	reply := func(payload any) string {
		text, _ := encodeTool(payload)
		return text
	}
	if call.Name == subscribeTool.Name {
		var input struct {
			Kind, Spec, Name, Instruction string
		}
		if err := decodeObject(call.Arguments, &input); err != nil {
			return reply(map[string]string{"error": "Invalid subscription."})
		}
		tr, err := r.subs.Subscribe(ctx, domain.TriggerKind(input.Kind), input.Spec, input.Name, input.Instruction)
		if err != nil {
			return reply(map[string]string{"error": lastSentence(err)})
		}
		return reply(map[string]any{"id": string(tr.ID), "next": tr.NextFire})
	}
	var input struct{ ID string }
	if err := decodeObject(call.Arguments, &input); err != nil || strings.TrimSpace(input.ID) == "" {
		return reply(map[string]string{"error": "Name the subscription."})
	}
	if err := r.subs.Unsubscribe(ctx, domain.TriggerID(strings.TrimSpace(input.ID))); err != nil {
		return reply(map[string]string{"error": lastSentence(err)})
	}
	return reply(map[string]any{"unsubscribed": true})
}

// lastSentence is the joined error's last part, which says what to fix.
func lastSentence(err error) string {
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		errs := joined.Unwrap()
		return errs[len(errs)-1].Error()
	}
	return err.Error()
}
