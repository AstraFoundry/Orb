package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/domain"
)

func start(t *testing.T, w *fakes.World) *application.App {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app := application.New(w.Deps())
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return app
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

func TestToolCallLoop(t *testing.T) {
	w := fakes.NewWorld()
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		if call == 1 {
			return []application.BrainDelta{{
				Text: "On it. ",
				ToolCalls: []application.ToolCall{{
					ID: "c1", Name: "open_session",
					Arguments: `{"agent":"codex","task":"fix the upload test","title":"Fix upload"}`,
				}},
			}}, nil
		}
		return []application.BrainDelta{{Text: "Codex is on it.", Done: true}}, nil
	}
	app := start(t, w)
	app.Say("fix the upload test")

	var st application.State
	poll(t, 2*time.Second, func() bool {
		st = app.Snapshot()
		if len(st.Conversation) < 2 {
			return false
		}
		orb := st.Conversation[len(st.Conversation)-1]
		return orb.Speaker == domain.SpeakerOrb && orb.Done && strings.Contains(orb.Text, "Codex is on it")
	})
	orb := st.Conversation[len(st.Conversation)-1]
	if len(orb.Actions) != 1 || orb.Actions[0].Pending || orb.Actions[0].Failed {
		t.Fatalf("chip %#v", orb.Actions)
	}
	if orb.Actions[0].Kind != domain.ActionOpenedSession || !strings.Contains(orb.Actions[0].Label, "Fix upload") {
		t.Fatalf("chip %#v", orb.Actions[0])
	}
	if len(st.Sessions) != 1 || st.Sessions[0].AgentID != "codex" || st.Sessions[0].Title != "Fix upload" {
		t.Fatalf("sessions %#v", st.Sessions)
	}
	if w.Brain.CallCount() < 2 {
		t.Fatalf("rounds %d", w.Brain.CallCount())
	}
	first, tools, ok := w.Brain.Record(0)
	if !ok || len(first) < 3 || !strings.Contains(first[0].Content, "the one place you talk to") {
		t.Fatalf("system prompt %#v", first)
	}
	if !strings.Contains(first[1].Content, "# Memory") || !strings.Contains(first[2].Content, "# Sessions") {
		t.Fatalf("context %#v", first[:3])
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	for _, want := range []string{"open_session", "create_trigger", "remember", "answer_permission"} {
		if !contains(names, want) {
			t.Fatalf("tools %v missing %s", names, want)
		}
	}
}

func TestToolLoopCapsAtSix(t *testing.T) {
	w := fakes.NewWorld()
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		return []application.BrainDelta{{
			ToolCalls: []application.ToolCall{{ID: "c", Name: "list_agents", Arguments: `{}`}},
		}}, nil
	}
	app := start(t, w)
	app.Say("keep going")
	poll(t, 2*time.Second, func() bool {
		st := app.Snapshot()
		return len(st.Conversation) >= 2 && st.Conversation[len(st.Conversation)-1].Done
	})
	if w.Brain.CallCount() != 6 {
		t.Fatalf("rounds %d", w.Brain.CallCount())
	}
}

func TestPermissionPolicy(t *testing.T) {
	w := fakes.NewWorld()
	app := start(t, w)
	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "look around"})
	if err != nil {
		t.Fatal(err)
	}
	poll(t, 2*time.Second, func() bool {
		for _, e := range app.Timeline(id) {
			if e.Kind == domain.EntryUser {
				return true
			}
		}
		return false
	})
	allow := []domain.PermissionOption{
		{ID: "once", Name: "Allow once", Kind: domain.AllowOnce},
		{ID: "no", Name: "Reject", Kind: domain.RejectOnce},
	}
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentPermission,
		Permission: &domain.PermissionRequest{ID: "p-read", Title: "Read main.go", Kind: "read", Options: allow},
	})
	poll(t, 2*time.Second, func() bool { return w.Agents.AnswerCount() == 1 })
	got := w.Agents.AnswerCalls()
	if len(got) != 1 || got[0].Option != "once" || got[0].Request != "p-read" {
		t.Fatalf("auto answer %#v", got)
	}
	poll(t, time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Status != domain.SessionWaiting
	})

	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentPermission,
		Permission: &domain.PermissionRequest{ID: "p-run", Title: "Run pnpm test", Kind: "execute", Detail: "pnpm test", Options: allow},
	})
	var item domain.FeedItem
	poll(t, 2*time.Second, func() bool {
		for _, it := range app.Snapshot().Feed {
			if it.Kind == domain.FeedNeedsYou && it.Urgent {
				item = it
				return true
			}
		}
		return false
	})
	if w.Agents.AnswerCount() != 1 {
		t.Fatalf("execute was auto-answered")
	}
	w.Clock.Advance(time.Hour)
	time.Sleep(30 * time.Millisecond)
	s, _ := findSession(app, id)
	if s.Status != domain.SessionWaiting || s.Pending == nil {
		t.Fatalf("permission did not stay waiting: %#v", s.Status)
	}
	if err := app.Act(item.ID, "no"); err != nil {
		t.Fatal(err)
	}
	poll(t, time.Second, func() bool { return w.Agents.AnswerCount() == 2 })
	got = w.Agents.AnswerCalls()
	if len(got) != 2 || got[1].Option != "no" {
		t.Fatalf("reject %#v", got)
	}
	if len(app.Snapshot().Feed) != 0 {
		t.Fatalf("feed still %#v", app.Snapshot().Feed)
	}
}

func TestSessionEventsMergeAndRestore(t *testing.T) {
	w := fakes.NewWorld()
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		if len(tools) == 0 {
			return []application.BrainDelta{{Text: "Tests pass now", Done: true}}, nil
		}
		return []application.BrainDelta{{Text: "OK.", Done: true}}, nil
	}
	saved := domain.Session{
		ID: "old", AgentID: "codex", RemoteID: "remote-old", Title: "Earlier",
		Status: domain.SessionWorking, Cwd: "/tmp", UpdatedAt: time.Now().Add(-time.Hour),
	}
	if err := w.Store.SaveSession(saved); err != nil {
		t.Fatal(err)
	}
	app := start(t, w)
	var restored domain.Session
	var ok bool
	poll(t, time.Second, func() bool {
		restored, ok = findSession(app, "old")
		return ok
	})
	if restored.Status != domain.SessionIdle || restored.RemoteID != "remote-old" {
		t.Fatalf("restored %#v", restored)
	}
	if err := app.Prompt("old", "continue"); err != nil {
		t.Fatal(err)
	}
	poll(t, 2*time.Second, func() bool {
		for _, s := range w.Agents.StartCalls() {
			if s.ID == "old" && s.RemoteID == "remote-old" {
				return true
			}
		}
		return false
	})

	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "fix tests"})
	if err != nil {
		t.Fatal(err)
	}
	poll(t, 2*time.Second, func() bool {
		for _, e := range app.Timeline(id) {
			if e.Kind == domain.EntryUser && e.Text == "fix tests" {
				return true
			}
		}
		return false
	})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentEntry,
		Entry: domain.Entry{Kind: domain.EntryAgent, Text: "Running"},
	})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentEntry,
		Entry: domain.Entry{Kind: domain.EntryAgent, Text: "Running tests"},
	})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentEntry,
		Entry: domain.Entry{Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "t", Title: "pnpm test", Status: domain.ToolPending}},
	})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentEntry,
		Entry: domain.Entry{Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "t", Title: "pnpm test", Status: domain.ToolCompleted, Output: "pass"}},
	})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentRenamed,
		Entry: domain.Entry{Text: "Fix the flaky test"},
	})
	poll(t, 2*time.Second, func() bool { return timelineMerged(app.Timeline(id)) })
	w.Agents.Emit(application.AgentEvent{Session: id, Kind: application.AgentTurnEnded, StopReason: "end_turn"})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		if !ok || s.Status != domain.SessionIdle || s.Summary != "Tests pass now" || s.Title != "fix tests" {
			return false
		}
		for _, it := range app.Snapshot().Feed {
			if it.Kind == domain.FeedSessionDone && it.SessionID == id {
				return true
			}
		}
		return false
	})
	if s, ok := findSession(app, id); !ok || s.Unread == 0 {
		t.Fatal("agent rows should be unread")
	}
	app.MarkRead(id)
	s, _ := findSession(app, id)
	if s.Unread != 0 {
		t.Fatalf("unread %d", s.Unread)
	}

	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentFailed, Err: errString("codex stopped"),
	})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		if !ok || s.Status != domain.SessionFailed {
			return false
		}
		for _, it := range app.Snapshot().Feed {
			if it.Kind == domain.FeedNeedsYou && it.SessionID == id && strings.Contains(it.Body, "codex stopped") {
				return true
			}
		}
		return false
	})
}

func TestTriggerSuppressionAndArming(t *testing.T) {
	w := fakes.NewWorld()
	w.Watch.Set("https://example.com", "aaa", "page")
	if err := w.Store.SaveTrigger(domain.Trigger{
		ID: "watch", Name: "Homepage", Kind: domain.TriggerWatchURL,
		Spec: "https://example.com", Instruction: "Tell me what changed",
		Enabled: true, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	deps := w.Deps()
	deps.WatchEvery = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app := application.New(deps)
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	advanceUntil(t, w.Clock, time.Minute, func() bool { return w.Watch.CallCount() >= 1 })
	if len(app.Snapshot().Feed) != 0 {
		t.Fatalf("baseline fired %#v", app.Snapshot().Feed)
	}

	w.Watch.Set("https://example.com", "bbb", "the headline changed")
	advanceUntil(t, w.Clock, time.Minute, func() bool {
		for _, it := range app.Snapshot().Feed {
			if it.Kind == domain.FeedWatch {
				return true
			}
		}
		return false
	})
	tr, ok := w.Store.Trigger("watch")
	if !ok || tr.LastOutcome == "" || tr.LastFired.IsZero() {
		t.Fatalf("trigger not persisted %#v", tr)
	}
	before := len(app.Snapshot().Feed)
	seen := w.Watch.CallCount()
	advanceUntil(t, w.Clock, time.Minute, func() bool { return w.Watch.CallCount() > seen })
	if len(app.Snapshot().Feed) != before {
		t.Fatalf("unchanged content fired again: %#v", app.Snapshot().Feed)
	}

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
	calls := w.Brain.CallCount()
	app.Say("set a morning brief")
	var suggestion domain.FeedItem
	poll(t, 2*time.Second, func() bool {
		if w.Brain.CallCount() < calls+2 {
			return false
		}
		for _, it := range app.Snapshot().Feed {
			if it.Kind == domain.FeedSuggestion {
				suggestion = it
				return true
			}
		}
		return false
	})
	var armed domain.Trigger
	for _, tr := range app.Snapshot().Triggers {
		if tr.Name == "Morning" {
			armed = tr
		}
	}
	if armed.Enabled || !armed.ByOrb || armed.Kind != domain.TriggerSchedule {
		t.Fatalf("created %#v", armed)
	}
	if err := app.Act(suggestion.ID, "arm"); err != nil {
		t.Fatal(err)
	}
	enabled := false
	for _, tr := range app.Snapshot().Triggers {
		if tr.ID == armed.ID && tr.Enabled {
			enabled = true
		}
	}
	if !enabled {
		t.Fatal("accept did not arm the trigger")
	}
}

func TestBargeIn(t *testing.T) {
	w := fakes.NewWorld()
	w.Speech.Samples = 24000 * 30
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		return []application.BrainDelta{{Text: "I am speaking now. Please hold on.", Done: true}}, nil
	}
	app := start(t, w)
	app.Listen(true)
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceListening
	})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "hello"})
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceSpeaking
	})

	before := w.Clock.Waiters()
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechPartial, Text: "嗯"})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechStarted})
	if !w.Clock.WaitFor(before+1, time.Second) {
		t.Fatal("barge timer was not armed")
	}
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "嗯", ListenerSignal: true})

	dead := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(dead) {
		if w.Audio.FlushCount() != 0 {
			t.Fatal("backchannel flushed playback")
		}
		if app.Snapshot().Voice.Phase != domain.VoiceSpeaking {
			t.Fatalf("backchannel left speaking: %s", app.Snapshot().Voice.Phase)
		}
		time.Sleep(5 * time.Millisecond)
	}

	before = w.Clock.Waiters()
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechPartial, Text: "stop that now"})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechStarted})
	if !w.Clock.WaitFor(before+1, time.Second) {
		t.Fatal("second barge timer was not armed")
	}
	w.Clock.Advance(200 * time.Millisecond)
	poll(t, 2*time.Second, func() bool {
		st := app.Snapshot()
		if w.Audio.FlushCount() == 0 || st.Voice.Phase != domain.VoiceHearing {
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
		t.Fatal("barge-in cancelled an agent session")
	}
	for _, turn := range app.Snapshot().Conversation {
		if turn.Speaker == domain.SpeakerOrb && turn.Interrupted && turn.Spoken != 0 {
			t.Fatalf("spoken advanced past the interrupted clause: %d", turn.Spoken)
		}
	}
}

func TestPreemptiveCancel(t *testing.T) {
	w := fakes.NewWorld()
	w.Brain.Hold = make(chan struct{})
	w.Speech.Samples = 2400
	app := start(t, w)
	app.Listen(true)
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceListening
	})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "hello"})
	poll(t, 2*time.Second, func() bool {
		return w.Brain.CallCount() >= 1 && app.Snapshot().Voice.Phase == domain.VoiceThinking
	})
	before := w.Clock.Waiters()
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechPartial, Text: "actually wait please"})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechStarted})
	if !w.Clock.WaitFor(before+1, time.Second) {
		t.Fatal("barge timer was not armed")
	}
	w.Clock.Advance(200 * time.Millisecond)
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceHearing
	})
	if w.Brain.CallCount() != 1 {
		t.Fatalf("brain calls %d", w.Brain.CallCount())
	}
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "actually wait please"})
	advanceUntil(t, w.Clock, time.Second, func() bool {
		st := app.Snapshot()
		if w.Brain.CallCount() < 2 || len(st.Conversation) < 2 {
			return false
		}
		user := st.Conversation[0]
		orb := st.Conversation[len(st.Conversation)-1]
		return strings.Contains(user.Text, "hello") && strings.Contains(user.Text, "actually wait") &&
			orb.Speaker == domain.SpeakerOrb && orb.Done && strings.Contains(orb.Text, "OK")
	})
}

func TestToolRoundsJoinWithSpace(t *testing.T) {
	w := fakes.NewWorld()
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		if call == 1 {
			return []application.BrainDelta{{
				Text:      "I'll hand that to an agent now.",
				ToolCalls: []application.ToolCall{{ID: "c", Name: "list_agents", Arguments: `{}`}},
			}}, nil
		}
		return []application.BrainDelta{{Text: "I handed it to Cursor.", Done: true}}, nil
	}
	app := start(t, w)
	app.Say("please")
	poll(t, 2*time.Second, func() bool {
		st := app.Snapshot()
		if len(st.Conversation) < 2 {
			return false
		}
		orb := st.Conversation[len(st.Conversation)-1]
		return orb.Done && orb.Text == "I'll hand that to an agent now. I handed it to Cursor."
	})
}

func TestSpeaksNormalizedAndPipelines(t *testing.T) {
	w := fakes.NewWorld()
	w.Speech.Samples = 24000
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		return []application.BrainDelta{{Text: "Hello, this is the rest of the sentence.", Done: true}}, nil
	}
	app := start(t, w)
	if err := app.UpdateSettings(func(s *application.Settings) { s.Language = application.English }); err != nil {
		t.Fatal(err)
	}
	app.Listen(true)
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceListening
	})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "go"})
	poll(t, 2*time.Second, func() bool {
		said := w.Speech.Spoken()
		return len(said) >= 2 && said[0] == "Hello," && said[1] == "this is the rest of the sentence."
	})
	advanceUntil(t, w.Clock, time.Second, func() bool {
		for _, turn := range app.Snapshot().Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Done && turn.Text == "Hello, this is the rest of the sentence." && turn.Spoken == len(turn.Text) {
				return true
			}
		}
		return false
	})
}

func TestSpeaksPathsNotMarkup(t *testing.T) {
	w := fakes.NewWorld()
	w.Speech.Samples = 2400
	const original = "Created `dod/ctetelow.txt`."
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		return []application.BrainDelta{{Text: original, Done: true}}, nil
	}
	app := start(t, w)
	if err := app.UpdateSettings(func(s *application.Settings) { s.Language = application.English }); err != nil {
		t.Fatal(err)
	}
	app.Listen(true)
	poll(t, 2*time.Second, func() bool {
		return app.Snapshot().Voice.Phase == domain.VoiceListening
	})
	w.Hearing.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: "go"})
	advanceUntil(t, w.Clock, time.Second, func() bool {
		said := w.Speech.Spoken()
		if len(said) != 1 || said[0] != "Created ctetelow dot txt." {
			return false
		}
		for _, turn := range app.Snapshot().Conversation {
			if turn.Speaker == domain.SpeakerOrb && turn.Done {
				return turn.Text == original && turn.Spoken == len(original)
			}
		}
		return false
	})
}

func TestTimelineReplacesAccumulatedMessage(t *testing.T) {
	w := fakes.NewWorld()
	w.Brain.Handle = func(call int, msgs []application.ChatMessage, tools []application.ToolSpec) ([]application.BrainDelta, error) {
		if len(tools) == 0 {
			return []application.BrainDelta{{Text: "Created the file", Done: true}}, nil
		}
		return []application.BrainDelta{{Text: "OK.", Done: true}}, nil
	}
	app := start(t, w)
	id, err := app.OpenSession(application.OpenSession{Agent: "codex", Prompt: "create dod/x.txt", Title: "Create the file"})
	if err != nil {
		t.Fatal(err)
	}
	poll(t, 2*time.Second, func() bool {
		for _, e := range app.Timeline(id) {
			if e.Kind == domain.EntryUser {
				return true
			}
		}
		return false
	})
	emit := func(e domain.Entry) {
		w.Agents.Emit(application.AgentEvent{Session: id, Kind: application.AgentEntry, Entry: e})
	}
	emit(domain.Entry{Kind: domain.EntryThought, Text: "th"})
	emit(domain.Entry{Kind: domain.EntryThought, Text: "thinking"})
	emit(domain.Entry{Kind: domain.EntryAgent, Text: "I"})
	emit(domain.Entry{Kind: domain.EntryAgent, Text: "I'll create it"})
	emit(domain.Entry{Kind: domain.EntryPlan, Plan: []domain.PlanStep{{Text: "Write the file", Status: domain.PlanInProgress}}})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Activity == "Write the file"
	})
	emit(domain.Entry{Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "t1", Title: "Write dod/x.txt", Status: domain.ToolPending}})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Activity == "Write dod/x.txt"
	})
	emit(domain.Entry{Kind: domain.EntryTool, Tool: &domain.ToolCall{ID: "t1", Title: "Write dod/x.txt", Status: domain.ToolCompleted, Output: "ok"}})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		return ok && s.Activity == "Write the file"
	})
	// The connector re-sends the accumulated message after the tool, then continues it.
	emit(domain.Entry{Kind: domain.EntryAgent, Text: "I'll create it"})
	emit(domain.Entry{Kind: domain.EntryAgent, Text: "I'll create it. Created the file."})
	emit(domain.Entry{Kind: domain.EntryThought, Text: "thinking"})
	emit(domain.Entry{Kind: domain.EntryAgent, Text: "All done."})
	w.Agents.Emit(application.AgentEvent{
		Session: id, Kind: application.AgentRenamed, Entry: domain.Entry{Text: "Folder File Content"},
	})
	w.Agents.Emit(application.AgentEvent{Session: id, Kind: application.AgentTurnEnded, StopReason: "end_turn"})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, id)
		if !ok || s.Status != domain.SessionIdle || s.Activity != "" || s.Title != "Create the file" {
			return false
		}
		return timelineOnce(app.Timeline(id))
	})

	blank, err := app.OpenSession(application.OpenSession{Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	w.Agents.Emit(application.AgentEvent{
		Session: blank, Kind: application.AgentRenamed, Entry: domain.Entry{Text: "Folder File Content"},
	})
	poll(t, 2*time.Second, func() bool {
		s, ok := findSession(app, blank)
		return ok && s.Title == "Folder File Content"
	})
}

func timelineOnce(tl []domain.Entry) bool {
	var thoughts, agents, tools, plans, users, statuses int
	var thought, agent string
	var toolDone bool
	for _, e := range tl {
		switch e.Kind {
		case domain.EntryThought:
			thoughts++
			thought = e.Text
		case domain.EntryAgent:
			agents++
			if agent == "" {
				agent = e.Text
			}
		case domain.EntryTool:
			tools++
			toolDone = e.Tool != nil && e.Tool.Status == domain.ToolCompleted && e.Tool.Title == "Write dod/x.txt"
		case domain.EntryPlan:
			plans++
		case domain.EntryUser:
			users++
		case domain.EntryStatus:
			statuses++
		}
	}
	if thoughts != 1 || thought != "thinking" || agents != 2 || tools != 1 || !toolDone || plans != 1 || users != 1 || statuses != 1 {
		return false
	}
	var first, second string
	for _, e := range tl {
		if e.Kind != domain.EntryAgent {
			continue
		}
		if first == "" {
			first = e.Text
			continue
		}
		second = e.Text
	}
	return first == "I'll create it. Created the file." && second == "All done."
}

func TestLevelsDelegate(t *testing.T) {
	w := fakes.NewWorld()
	w.Audio.Level = application.Levels{Mic: application.Meter{Level: 0.4}}
	app := start(t, w)
	if app.Levels().Mic.Level != 0.4 {
		t.Fatalf("levels %#v", app.Levels())
	}
}

func timelineMerged(tl []domain.Entry) bool {
	if len(tl) != 3 {
		return false
	}
	var agent, tool, user bool
	for _, e := range tl {
		switch e.Kind {
		case domain.EntryAgent:
			agent = e.Text == "Running tests"
		case domain.EntryTool:
			tool = e.Tool != nil && e.Tool.Status == domain.ToolCompleted && e.Tool.Output == "pass"
		case domain.EntryUser:
			user = e.Text == "fix tests"
		}
	}
	return agent && tool && user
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
	if !cond() {
		t.Fatal("timed out waiting for the clock")
	}
}

func hasTool(msgs []application.ChatMessage) bool {
	for _, m := range msgs {
		if m.Role == "tool" {
			return true
		}
	}
	return false
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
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

type errString string

func (e errString) Error() string { return string(e) }
