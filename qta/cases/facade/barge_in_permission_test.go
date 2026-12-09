package facade

import (
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/domain"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: Orb is speaking a permission request that asks every time.
// Goal: Barging in rejects that request once and leaves the session open.
// Flow:
// 1. Start a session that asks before running a command, and raise a permission while Orb is speaking.
// 2. Barge in with "stop that now". Expected: the only decision is reject once, the session is not cancelled, and the timeline answer is Reject.
// Value: Talking over a permission prompt is a no, not an allow and not a cancelled session.
func TestBargeInPermissionIsRejectOnce(t *testing.T) {
	catalog.Bind(t, "facade.barge-in-permission-reject-once")
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30

	qt.Step(t, "Start a session that asks before running a command, and raise a permission while Orb is speaking.")
	app := startQTA(t, w)
	qt.NoError(t, "settings", app.UpdateSettings(func(s *application.Settings) {
		s.Approval = application.AskAlways
		s.Proactivity = application.Balanced
		s.Language = application.English
	}))
	listenQTA(t, app)
	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "ship the patch", Title: "Ship"})
	qt.NoError(t, "OpenSession", err)
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Status == domain.SessionWorking
	})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentPermission,
		Permission: &domain.PermissionRequest{
			ID: "p-run", Title: "Run rm -rf build", Kind: "execute", Detail: "rm -rf build",
			Options: []domain.PermissionOption{
				{ID: "once", Name: "Allow once", Kind: domain.AllowOnce},
				{ID: "always", Name: "Always allow", Kind: domain.AllowAlways},
				{ID: "no", Name: "Reject", Kind: domain.RejectOnce},
				{ID: "never", Name: "Never", Kind: domain.RejectAlways},
			},
		},
	})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Pending != nil && app.Snapshot().Voice.Phase == domain.VoiceSpeaking
	})

	qt.Step(t, "Barge in with \"stop that now\".")
	bargeQTA(t, w, "stop that now")
	poll(t, 2*time.Second, func() bool { return w.Agents.AnswerCount() == 1 })
	got := w.Agents.AnswerCalls()
	qt.True(t, "the only decision is reject once", len(got) == 1 && got[0].ID == id && got[0].Request == "p-run" && got[0].Option == "no")
	for _, call := range got {
		qt.True(t, "the only decision is reject once", call.Option != "always" && call.Option != "once" && call.Option != "never")
	}
	qt.Equal(t, "the session is not cancelled", w.Agents.CancelCount(), 0)
	s, ok := findSession(app, id)
	qt.True(t, "the session is not cancelled", ok && s.Pending == nil && s.Status != domain.SessionClosed)
	var answered string
	for _, e := range app.Timeline(id) {
		if e.Kind == domain.EntryPermission && e.Permission != nil && e.Permission.ID == "p-run" {
			answered = e.Answer
		}
	}
	qt.Equal(t, "the timeline answer is Reject", answered, "Reject")
}
