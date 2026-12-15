package realtime

import (
	"context"
	"strings"
	"time"

	"orb.local/core/task"
)

// ReturnBrief is an optional, already prepared summary for one explicit
// activation. Eligible runs on the conversation goroutine and must not
// re-enter the runtime. The receipt remains owned by the task manager.
type ReturnBrief struct {
	TaskID    task.ID
	UpdatedAt time.Time
	Text      string
	Eligible  func() bool
}

type opening struct {
	ReturnBrief
	ready time.Time
}

// OfferReturn is called after capture starts. Keep this out of syncTasks:
// reconnects, reminder wakes and background ticks must never recreate it.
func (r *Runtime) OfferReturn(brief ReturnBrief) error {
	return r.invoke(func(c *conversation) error {
		if c.textOnly || c.tasks == nil || !c.options.RecoverOlder || c.offered || c.turn != 0 || brief.Eligible == nil || strings.TrimSpace(brief.Text) == "" {
			return nil
		}
		c.offered = true
		c.opening = &opening{ReturnBrief: brief, ready: time.Now().Add(650 * time.Millisecond)}
		return nil
	})
}

// tryOpening discards a tentative opening permanently if another turn wins.
// Ordinary queued announcements retain their existing deferral policy.
func (c *conversation) tryOpening(now time.Time) {
	b := c.opening
	if b == nil {
		return
	}
	if c.turn != 0 || c.spoke || c.speaking || c.current != nil || len(c.queue) > 0 ||
		!c.pendingUntil.IsZero() || c.deferAnnouncements || c.inputSuspended(now) || c.yielding() || now.After(b.ready.Add(time.Second)) {
		c.opening = nil
		return
	}
	if now.Before(b.ready) {
		return
	}
	c.opening = nil
	t, ok := c.tasks.Get(b.TaskID)
	if !ok || t.Owner != c.options.Owner || !t.UpdatedAt.Equal(b.UpdatedAt) ||
		t.State != task.Completed || len(t.Audiences) > 1 || !t.UpdatedAt.Before(c.options.ResultsSince) ||
		(t.Origin != task.FromTyped && t.Origin != task.FromVoice && t.Origin != task.FromClient) {
		return
	}
	d, ok := notice(t, c.options.Profile.Language)
	if !ok || c.deliveries[d.ID] != nil || !b.Eligible() {
		return
	}
	d.Text = b.Text
	c.enqueue(d)
	item := c.deliveries[d.ID]
	item.ready, item.taskNotice, item.result, item.opening = now, true, true, true
}

// A cascade can synthesize a verified line directly without a second
// model round trip. Native speech-to-speech sessions still use Speak.
type preparedSpeaker interface {
	SpeakPrepared(context.Context, string) (string, error)
}

func (c *conversation) speakDelivery(ctx context.Context, d *announcement) (string, error) {
	if d.opening {
		if speaker, ok := c.session.(preparedSpeaker); ok {
			return speaker.SpeakPrepared(ctx, d.Text)
		}
	}
	return c.session.Speak(ctx, announcementInstructions(c.options.Profile.Language, d))
}
