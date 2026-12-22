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

// Scene: Orb is speaking a sentence and the user says "uh-huh".
// Goal: A backchannel does not flush or interrupt the utterance.
// Flow:
// 1. Start listening and finish a greeting so Orb is speaking a held sentence.
// 2. Barge in with "uh-huh" and wait out the window. Expected: playback is not flushed and the utterance is not interrupted.
// 3. Let the utterance finish. Expected: the spoken text is complete and still not flushed.
// Value: "uh-huh" does not cut Orb off.
func TestBackchannelDoesNotFlushUtterance(t *testing.T) {
	catalog.Bind(t, "facade.backchannel-does-not-flush")
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		return []application.BrainDelta{{Text: "I am speaking now. Please hold on.", Done: true}}, nil
	}

	qt.Step(t, "Start listening and finish a greeting so Orb is speaking a held sentence.")
	app := startQTA(t, w)
	listenQTA(t, app)
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "hello"})
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceSpeaking
	})

	qt.Step(t, "Barge in with \"uh-huh\" and wait out the window.")
	flushes := w.Audio.FlushCount()
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechStarted})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "uh-huh", ListenerSignal: true})
	dead := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(dead) {
		qt.Equal(t, "playback is not flushed", w.Audio.FlushCount(), flushes)
		qt.Equal(t, "the utterance is not interrupted", app.Snapshot().Voice.Phase, domain.VoiceSpeaking)
		for _, turn := range app.Snapshot().Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Interrupted {
				qt.True(t, "the utterance is not interrupted", false)
			}
		}
		time.Sleep(5 * time.Millisecond)
	}

	qt.Step(t, "Let the utterance finish.")
	advanceUntil(t, w.Clock, time.Second, func() bool {
		for _, turn := range app.Snapshot().Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Done && turn.Text == "I am speaking now. Please hold on." && turn.Spoken == len(turn.Text) && !turn.Interrupted {
				return true
			}
		}
		return false
	})
	qt.Equal(t, "still not flushed", w.Audio.FlushCount(), flushes)
}
