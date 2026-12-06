package proactive

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/realtime"
)

const ReminderToolName = "schedule_reminder"

// ReminderTool is for sessions authorized to accept explicit reminder requests.
// Automated proposals use Create and need a separate host Enable command.
func (s *Scheduler) ReminderTool() realtime.ToolHandler {
	return realtime.ToolHandler{
		Tool: realtime.Tool{
			Name:        ReminderToolName,
			Description: "Schedule an explicitly requested reminder in the user's language. Use an absolute RFC 3339 time and the IANA time zone for a recurring reminder. Ask for clarification if its time is ambiguous.",
			Parameters: map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"at", "message"},
				"properties": map[string]any{
					"at":         map[string]any{"type": "string", "description": "First reminder date and time as RFC 3339 with offset."},
					"message":    map[string]any{"type": "string", "description": "The reminder to say at the requested time."},
					"recurrence": map[string]any{"type": "string", "enum": []string{"once", "daily", "weekly", "weekdays"}},
					"time_zone":  map[string]any{"type": "string", "description": "IANA time-zone name, used for daylight saving transitions."},
				},
			},
		},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var req struct {
				At         string     `json:"at"`
				Message    string     `json:"message"`
				Recurrence Recurrence `json:"recurrence"`
				TimeZone   string     `json:"time_zone"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				return nil, err
			}
			return s.scheduleReminder(ctx, req.At, req.Message, req.TimeZone, req.Recurrence)
		},
	}
}

type reminderReceipt struct {
	ID domain.TriggerID `json:"reminder_id"`
	At time.Time        `json:"scheduled_at"`
}

func (s *Scheduler) scheduleReminder(ctx context.Context, when, message, zone string, repeat Recurrence) (reminderReceipt, error) {
	at, err := time.Parse(time.RFC3339Nano, when)
	if err != nil {
		return reminderReceipt{}, err
	}
	if !at.After(s.Now()) {
		return reminderReceipt{}, errors.New("the reminder time must be in the future")
	}
	message = strings.TrimSpace(message)
	if len([]rune(message)) > 500 {
		return reminderReceipt{}, errors.New("the reminder exceeds the size limit")
	}
	rule := Rule{
		Trigger: domain.Trigger{
			Kind: domain.TriggerReminder, Name: clip(message, 60), Spec: when,
			Instruction: message, ByOrb: true,
		},
		Repeat: repeat, TimeZone: zone,
	}
	tr, err := s.create(ctx, rule, true)
	if err != nil {
		return reminderReceipt{}, err
	}
	return reminderReceipt{ID: tr.ID, At: tr.NextFire}, nil
}
