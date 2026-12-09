package facade

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/domain"
	"orb.local/qta/qt"
)

func startQTA(t *testing.T, w *fakes.World) *application.App {
	t.Helper()
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ORB_DATA_DIR", data)
	t.Setenv("ORB_IT", "")
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "en_US.UTF-8")
	app := application.New(w.Deps())
	qt.NoError(t, "start", app.Start(t.Context()))
	t.Cleanup(func() {
		err := filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == home {
				return nil
			}
			t.Errorf("facade wrote outside ORB_DATA_DIR: %s", path)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		})
		qt.NoError(t, "walk home", err)
	})
	return app
}

func listenQTA(t *testing.T, app *application.App) {
	t.Helper()
	app.Listen(true)
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceListening
	})
}

func bargeQTA(t *testing.T, w *fakes.World, text string) {
	t.Helper()
	before := w.Clock.Waiters()
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechPartial, Text: text})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechStarted})
	qt.True(t, "barge timer was armed", w.Clock.WaitFor(before+1, time.Second))
	w.Clock.Advance(200 * time.Millisecond)
}

func poll(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	dead := time.Now().Add(d)
	for time.Now().Before(dead) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func findSession(app *application.App, id domain.SessionID) (domain.Session, bool) {
	for _, s := range app.Snapshot().Sessions {
		if s.ID == id {
			return s, true
		}
	}
	return domain.Session{}, false
}

func advanceUntil(t *testing.T, clock *fakes.Clock, d time.Duration, cond func() bool) {
	t.Helper()
	dead := time.Now().Add(3 * time.Second)
	for time.Now().Before(dead) {
		if cond() {
			return
		}
		if clock.Waiters() == 0 {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		clock.Advance(d)
	}
	qt.True(t, "the clock reached the condition", cond())
}

func hasTool(msgs []application.ChatMessage) bool {
	for _, m := range msgs {
		if m.Role == "tool" {
			return true
		}
	}
	return false
}

func lastUser(msgs []application.ChatMessage) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i].Content
		}
	}
	return ""
}
