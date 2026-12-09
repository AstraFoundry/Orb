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

// Scene: Orb is speaking while an agent session is still working.
// Goal: Barging in stops playback and keeps the session.
// Flow:
// 1. Start the facade and open a listening session. Expected: the session is working and one prompt was sent.
// 2. Finish the greeting so Orb is speaking.
// 3. Barge in with "stop that now". Expected: playback flushes, the phase is hearing, the Orb turn is interrupted, and the session stays working.
// Value: Talking over Orb stops the voice without cancelling the agent.
func TestBargeInStopsSpeechAndKeepsSession(t *testing.T) {
	catalog.Bind(t, "facade.barge-in-stops-speech")
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30

	qt.Step(t, "Start the facade and open a listening session.")
	app := startQTA(t, w)
	listenQTA(t, app)
	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "fix the upload test", Title: "Fix upload"})
	qt.NoError(t, "OpenSession", err)
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Status == domain.SessionWorking && w.Agents.PromptCount() == 1
	})
	prompts := w.Agents.PromptCount()
	qt.Equal(t, "one prompt was sent", prompts, 1)
	s, ok := findSession(app, id)
	qt.True(t, "the session is working", ok && s.Status == domain.SessionWorking)

	qt.Step(t, "Finish the greeting so Orb is speaking.")
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "hello"})
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceSpeaking
	})

	qt.Step(t, "Barge in with \"stop that now\".")
	flushes := w.Audio.FlushCount()
	bargeQTA(t, w, "stop that now")
	poll(t, 2*time.Second, func() bool {
		st := app.Snapshot()
		if w.Audio.FlushCount() <= flushes || st.Voice.Phase != domain.VoiceHearing {
			return false
		}
		for _, turn := range st.Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Interrupted {
				return true
			}
		}
		return false
	})
	qt.True(t, "playback flushes", w.Audio.FlushCount() > flushes)
	qt.Equal(t, "the phase is hearing", app.Snapshot().Voice.Phase, domain.VoiceHearing)
	interrupted := false
	for _, turn := range app.Snapshot().Conversation {
		if turn.Speaker == domain.SpeakerOrb && turn.Interrupted {
			interrupted = true
		}
	}
	qt.True(t, "the Orb turn is interrupted", interrupted)
	qt.Equal(t, "the session stays working", w.Agents.CancelCount(), 0)
	qt.Equal(t, "the session stays working", w.Agents.PromptCount(), prompts)
	s, ok = findSession(app, id)
	qt.True(t, "the session stays working", ok && s.Status == domain.SessionWorking)
}
