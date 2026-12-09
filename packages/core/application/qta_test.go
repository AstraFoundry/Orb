package application_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/domain"
)

// startQTA runs the facade against fakes. Environment changes stay inside
// t.TempDir and are restored by t.Setenv, t.Cleanup, and t.Context.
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
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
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
		if err != nil {
			t.Errorf("walk home: %v", err)
		}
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
	if !w.Clock.WaitFor(before+1, time.Second) {
		t.Fatal("barge timer was not armed")
	}
	w.Clock.Advance(200 * time.Millisecond)
}

func TestQTABargeInStopsSpeechAndKeepsSession(t *testing.T) {
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30
	app := startQTA(t, w)
	listenQTA(t, app)

	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "fix the upload test", Title: "Fix upload"})
	if err != nil {
		t.Fatal(err)
	}
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Status == domain.SessionWorking && w.Agents.PromptCount() == 1
	})
	prompts := w.Agents.PromptCount()

	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "hello"})
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceSpeaking
	})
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
	if w.Agents.CancelCount() != 0 {
		t.Fatal("barge-in cancelled an in-flight ACP session")
	}
	if w.Agents.PromptCount() != prompts {
		t.Fatalf("session prompts changed: %d to %d", prompts, w.Agents.PromptCount())
	}
	s, ok := findSession(app, id)
	if !ok || s.Status != domain.SessionWorking {
		t.Fatalf("in-flight session = %#v ok=%v", s.Status, ok)
	}
}

func TestQTABackchannelDoesNotFlushUtterance(t *testing.T) {
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		return []application.BrainDelta{{Text: "I am speaking now. Please hold on.", Done: true}}, nil
	}
	app := startQTA(t, w)
	listenQTA(t, app)
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "hello"})
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceSpeaking
	})
	flushes := w.Audio.FlushCount()
	bargeQTA(t, w, "uh-huh")
	dead := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(dead) {
		if w.Audio.FlushCount() != flushes {
			t.Fatal("backchannel flushed the utterance")
		}
		if app.Snapshot().Voice.Phase != domain.VoiceSpeaking {
			t.Fatalf("backchannel left speaking: %s", app.Snapshot().Voice.Phase)
		}
		for _, turn := range app.Snapshot().Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Interrupted {
				t.Fatal("backchannel interrupted the utterance")
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	advanceUntil(t, w.Clock, time.Second, func() bool {
		for _, turn := range app.Snapshot().Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Done && turn.Text == "I am speaking now. Please hold on." && turn.Spoken == len(turn.Text) && !turn.Interrupted {
				return true
			}
		}
		return false
	})
	if w.Audio.FlushCount() != flushes {
		t.Fatal("finished utterance was flushed")
	}
}

func TestQTABargeInPermissionIsRejectOnce(t *testing.T) {
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30
	app := startQTA(t, w)
	if err := app.UpdateSettings(func(s *application.Settings) {
		s.Approval = application.AskAlways
		s.Proactivity = application.Balanced
		s.Language = application.English
	}); err != nil {
		t.Fatal(err)
	}
	listenQTA(t, app)
	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "ship the patch", Title: "Ship"})
	if err != nil {
		t.Fatal(err)
	}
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
	bargeQTA(t, w, "stop that now")
	poll(t, 2*time.Second, func() bool { return w.Agents.AnswerCount() == 1 })
	got := w.Agents.AnswerCalls()
	if len(got) != 1 || got[0].ID != id || got[0].Request != "p-run" || got[0].Option != "no" {
		t.Fatalf("barge-in decision %#v, want reject_once option no", got)
	}
	for _, call := range got {
		if call.Option == "always" || call.Option == "once" || call.Option == "never" {
			t.Fatalf("barge-in selected %q", call.Option)
		}
	}
	if w.Agents.CancelCount() != 0 {
		t.Fatal("barge-in cancelled the session")
	}
	s, ok := findSession(app, id)
	if !ok || s.Pending != nil || s.Status == domain.SessionClosed {
		t.Fatalf("session after reject_once: ok=%v status=%s pending=%v", ok, s.Status, s.Pending != nil)
	}
	var answered string
	for _, e := range app.Timeline(id) {
		if e.Kind == domain.EntryPermission && e.Permission != nil && e.Permission.ID == "p-run" {
			answered = e.Answer
		}
	}
	if answered != "Reject" {
		t.Fatalf("timeline answer %q", answered)
	}
}

func TestQTAOrbTriggerStartsDisabled(t *testing.T) {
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
	if created.Enabled || !created.ByOrb || created.Kind != domain.TriggerSchedule {
		t.Fatalf("orb trigger %#v", created)
	}
	saved, ok := w.Store.Trigger(created.ID)
	if !ok || saved.Enabled || !saved.ByOrb {
		t.Fatalf("stored trigger %#v ok=%v", saved, ok)
	}
	calls := w.Brain.CallCount()
	w.Clock.Advance(24 * time.Hour)
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if w.Brain.CallCount() != calls {
			t.Fatalf("disabled trigger fired: brain calls %d to %d", calls, w.Brain.CallCount())
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, tr := range app.Snapshot().Triggers {
		if tr.ID == created.ID && tr.Enabled {
			t.Fatal("trigger armed itself")
		}
	}
}
