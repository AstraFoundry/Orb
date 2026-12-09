package facade

import (
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/domain"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: The user asks Orb to set a morning brief.
// Goal: The trigger Orb creates starts disabled and does not fire.
// Flow:
// 1. Ask for a morning brief. Expected: the created trigger is a disabled schedule owned by Orb.
// 2. Advance a day. Expected: the trigger does not fire and does not arm itself.
// Value: Orb cannot arm a schedule the user has not switched on.
func TestOrbTriggerStartsDisabled(t *testing.T) {
	catalog.Bind(t, "facade.orb-trigger-starts-disabled")
	w := fakes.NewWorld()
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		if len(tools) > 0 && strings.Contains(lastUser(msgs), "morning") && !hasTool(msgs) {
			return []application.BrainDelta{{
				ToolCalls: []application.ToolCall{{
					ID: "t", Name: "create_trigger",
					Arguments: `{"name":"Morning","kind":"schedule","spec":"0 9 * * 1-5","instruction":"Give me a short brief"}`,
				}},
			}}, nil
		}
		return []application.BrainDelta{{Text: "I left that switched off.", Done: true}}, nil
	}
	app := startQTA(t, w)

	qt.Step(t, "Ask for a morning brief.")
	app.Say("set a morning brief")
	var created domain.Trigger
	poll(t, 2*time.Second, func() bool {
		for _, tr := range app.Snapshot().Triggers {
			if tr.Name == "Morning" {
				created = tr
				return true
			}
		}
		return false
	})
	qt.True(t, "a disabled schedule owned by Orb", !created.Enabled && created.ByOrb && created.Kind == domain.TriggerSchedule)
	saved, ok := w.Store.Trigger(created.ID)
	qt.True(t, "a disabled schedule owned by Orb", ok && !saved.Enabled && saved.ByOrb)

	qt.Step(t, "Advance a day.")
	calls := w.Brain.CallCount()
	w.Clock.Advance(24 * time.Hour)
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		qt.Equal(t, "the trigger does not fire", w.Brain.CallCount(), calls)
		time.Sleep(10 * time.Millisecond)
	}
	for _, tr := range app.Snapshot().Triggers {
		if tr.ID == created.ID {
			qt.True(t, "the trigger does not arm itself", !tr.Enabled)
		}
	}
}
