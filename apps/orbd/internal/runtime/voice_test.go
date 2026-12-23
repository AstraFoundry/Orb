package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"orb.local/core/proactive"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/contextindex"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/perception"
	"orb.local/core/realtime"
	"orb.local/core/task"
	memoryDisk "orb.local/orbd/infrastructure/memory"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/realtime/dashscope"
	"orb.local/orbd/infrastructure/store"
)

func TestOpenVoiceNativeOpenFallsBackToCascade(t *testing.T) {
	const apiKey = "voice-factory-test-key"
	t.Setenv("DASHSCOPE_API_KEY", apiKey)
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")

	var logs bytes.Buffer
	libraries, err := memoryDisk.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := (memory.Service{Store: libraries}).Apply(t.Context(), memory.DefaultLibrary, memory.Change{Scope: memory.User, Append: "Use metric units"}, memory.Change{Scope: memory.Facts, Append: "Private anecdote"}); err != nil {
		t.Fatal(err)
	}
	e := &engine{
		Orb: settingsOrb{settings: application.Settings{
			Realtime: "dashscope", RealtimeModel: "not-a-real-model",
			Visual: "on-demand", MemoryLibrary: memory.DefaultLibrary, Workspace: t.TempDir(),
		}},
		ctx:    context.Background(),
		log:    slog.New(slog.NewTextHandler(&logs, nil)),
		memory: libraries,
	}

	var opened []string
	var tools map[string]realtime.ToolHandler
	var instructions string
	previous := openVoiceRuntime
	t.Cleanup(func() { openVoiceRuntime = previous })
	openVoiceRuntime = func(ctx context.Context, provider realtime.Provider, cfg realtime.Config, tasks task.Manager, opts realtime.RuntimeOptions) (*realtime.Runtime, error) {
		opened = append(opened, provider.ID())
		if provider.ID() == "cascade" {
			if _, ok := provider.(*cascade.Provider); !ok {
				t.Fatalf("fallback provider %T", provider)
			}
			return nil, errCascadeStopped
		}
		if _, ok := provider.(dashscope.Provider); !ok {
			t.Fatalf("native provider %T", provider)
		}
		tools = opts.OptionalTools
		instructions = cfg.Instructions
		_, err := realtime.OpenRuntime(ctx, provider, cfg, tasks, opts)
		if err == nil {
			t.Fatal("unsupported DashScope model opened a session")
		}
		if strings.Contains(err.Error(), "invalid optional voice tool") {
			t.Fatal(err)
		}
		return nil, err
	}

	_, err = e.openVoice(nil, idleModel{}, false)
	if err == nil || !strings.Contains(err.Error(), errCascadeStopped.Error()) {
		t.Fatalf("openVoice err = %v", err)
	}
	if len(opened) != 2 || opened[0] != "dashscope" || opened[1] != "cascade" {
		t.Fatalf("opened %v", opened)
	}
	text := logs.String()
	if !strings.Contains(text, "realtime provider unavailable; falling back to cascade") || !strings.Contains(text, "provider=dashscope") {
		t.Fatalf("log = %s", text)
	}
	if strings.Contains(text, apiKey) {
		t.Fatal("warning logged an API key")
	}
	if strings.Contains(instructions, memory.ToolName) || strings.Contains(instructions, "look_at_screen") {
		t.Fatalf("optional tools were copied into instructions %q", instructions)
	}
	if !strings.Contains(instructions, "Use metric units") || strings.Contains(instructions, "Private anecdote") {
		t.Fatal("unexpected session preferences")
	}
	assertMemoryTool(t, tools)
	screen, ok := tools["look_at_screen"]
	if !ok || screen.Tool.Name != "look_at_screen" || screen.Run == nil {
		t.Fatalf("look_at_screen = %+v", screen.Tool)
	}
}

func TestOpenVoiceDoesNotRetryCascade(t *testing.T) {
	t.Setenv("DASHSCOPE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	e := &engine{
		Orb: settingsOrb{settings: application.Settings{Realtime: "cascade", Visual: "live"}},
		ctx: context.Background(),
		log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	}
	var opened []realtime.Provider
	previous := openVoiceRuntime
	t.Cleanup(func() { openVoiceRuntime = previous })
	openVoiceRuntime = func(_ context.Context, provider realtime.Provider, _ realtime.Config, _ task.Manager, opts realtime.RuntimeOptions) (*realtime.Runtime, error) {
		opened = append(opened, provider)
		if _, ok := opts.OptionalTools[memory.ToolName]; ok {
			t.Fatal("memory tool was registered without a store")
		}
		if _, ok := opts.OptionalTools["look_at_screen"]; !ok {
			t.Fatal("live vision did not register look_at_screen")
		}
		if !opts.Arbitration.Enabled() {
			t.Fatal("openVoice did not enable full-duplex turn arbitration")
		}
		return nil, errCascadeStopped
	}
	_, err := e.openVoice(nil, idleModel{}, false)
	if err == nil || !strings.Contains(err.Error(), errCascadeStopped.Error()) {
		t.Fatalf("openVoice err = %v", err)
	}
	if len(opened) != 1 {
		t.Fatalf("opened %d providers", len(opened))
	}
	if _, ok := opened[0].(*cascade.Provider); !ok || opened[0].ID() != "cascade" {
		t.Fatalf("provider %T %s", opened[0], opened[0].ID())
	}
}

type gainProbe struct {
	mu      sync.Mutex
	gains   []float32
	flushes int
}

func (g *gainProbe) SetPlaybackGain(gain float32) {
	g.mu.Lock()
	g.gains = append(g.gains, gain)
	g.mu.Unlock()
}

func (g *gainProbe) Flush() {
	g.mu.Lock()
	g.flushes++
	g.mu.Unlock()
}

func (g *gainProbe) Start(context.Context, func([]float32)) error { return nil }
func (g *gainProbe) Play([]float32)                               {}
func (g *gainProbe) Playing() bool                                { return false }
func (g *gainProbe) Stop() error                                  { return nil }
func (g *gainProbe) Levels() application.Levels                   { return application.Levels{} }

func TestPlaybackDuckLowersVolumeUntilRestore(t *testing.T) {
	audio := &gainProbe{}
	e := &engine{audio: audio, observe: &perception.Context{}}
	call := &voiceRun{}
	e.voiceEvent(call, realtime.Event{Kind: realtime.PlaybackDuck})
	e.voiceEvent(call, realtime.Event{Kind: realtime.PlaybackUnduck})
	e.voiceEvent(call, realtime.Event{Kind: realtime.PlaybackDuck})
	e.voiceEvent(call, realtime.Event{Kind: realtime.PlaybackFlush})
	audio.mu.Lock()
	defer audio.mu.Unlock()
	if audio.flushes != 1 {
		t.Fatalf("flushes = %d", audio.flushes)
	}
	if len(audio.gains) != 4 || audio.gains[0] >= 1 || audio.gains[0] <= 0 || audio.gains[1] != 1 || audio.gains[2] >= 1 || audio.gains[3] != 1 {
		t.Fatalf("gains = %v", audio.gains)
	}
}

func TestOpenVoiceRecallToolAndSaveTurnIndexes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	e := &engine{
		Orb:   settingsOrb{settings: application.Settings{Realtime: "cascade"}},
		ctx:   ctx,
		log:   slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		store: st,
	}
	turn := domain.Turn{
		ID:      "turn-idx-1",
		Speaker: domain.SpeakerUser,
		Text:    "Remember our checkout latency budget.",
		Done:    true,
	}
	e.saveTurn(turn)

	tools := e.optionalVoiceTools(nil, idleModel{}, application.Settings{})
	recall, ok := tools[contextindex.ToolName]
	if !ok || recall.Run == nil {
		t.Fatalf("expected %s in optionalVoiceTools", contextindex.ToolName)
	}
	res, err := recall.Run(ctx, json.RawMessage(`{"query":"latency budget"}`))
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := res.(map[string]any)
	if found, _ := payload["found"].(bool); !found {
		t.Fatalf("recall_evidence miss after saveTurn: %#v", res)
	}
}

func assertMemoryTool(t *testing.T, tools map[string]realtime.ToolHandler) {
	t.Helper()
	handler, ok := tools[memory.ToolName]
	if !ok || handler.Tool.Name != memory.ToolName || handler.Run == nil || handler.Tool.Description == "" {
		t.Fatalf("memory tool = %+v", handler.Tool)
	}
	ctx := context.Background()
	wrote, err := handler.Run(ctx, json.RawMessage(`{"action":"append","document":"memory","content":"User likes tea."}`))
	if err != nil {
		t.Fatal(err)
	}
	updated, _ := wrote.(map[string]any)
	if updated["status"] != "updated" {
		t.Fatalf("append = %#v", wrote)
	}
	read, err := handler.Run(ctx, json.RawMessage(`{"action":"read","document":"memory"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := read.(map[string]any)
	if got["status"] != "ok" {
		t.Fatalf("read = %#v", read)
	}
}

var errCascadeStopped = errString("cascade stopped in test")

type errString string

func (e errString) Error() string { return string(e) }

type idleModel struct{}

func (idleModel) Stream(context.Context, llm.Request) (<-chan llm.Delta, error) {
	out := make(chan llm.Delta)
	close(out)
	return out, nil
}

type settingsOrb struct{ settings application.Settings }

var _ application.Orb = settingsOrb{}

func (o settingsOrb) Snapshot() application.State { return application.State{Settings: o.settings} }
func (settingsOrb) Subscribe(func()) func()       { return func() {} }
func (settingsOrb) Levels() application.Levels    { return application.Levels{} }
func (settingsOrb) Listen(bool)                   {}
func (settingsOrb) Interrupt()                    {}
func (settingsOrb) Say(string)                    {}
func (settingsOrb) OpenSession(application.OpenSession) (domain.SessionID, error) {
	return "", nil
}
func (settingsOrb) Prompt(domain.SessionID, string) error                    { return nil }
func (settingsOrb) Cancel(domain.SessionID) error                            { return nil }
func (settingsOrb) Close(domain.SessionID) error                             { return nil }
func (settingsOrb) Answer(domain.SessionID, string, string) error            { return nil }
func (settingsOrb) Timeline(domain.SessionID) []domain.Entry                 { return nil }
func (settingsOrb) MarkRead(domain.SessionID)                                {}
func (settingsOrb) Act(domain.FeedID, string) error                          { return nil }
func (settingsOrb) Dismiss(domain.FeedID)                                    {}
func (settingsOrb) EnableTrigger(domain.TriggerID, bool) error               { return nil }
func (settingsOrb) DeleteTrigger(domain.TriggerID) error                     { return nil }
func (settingsOrb) Learn(string) error                                       { return nil }
func (settingsOrb) DeleteSkill(domain.SkillID) error                         { return nil }
func (settingsOrb) Forget(domain.FactID) error                               { return nil }
func (settingsOrb) ProbeAgents()                                             {}
func (settingsOrb) EnableAgent(domain.AgentID, bool) error                   { return nil }
func (settingsOrb) ScanBorrowables()                                         {}
func (settingsOrb) Borrow([]string) error                                    { return nil }
func (settingsOrb) RemoveConnector(domain.ConnectorID) error                 { return nil }
func (settingsOrb) SetPage(domain.Page)                                      {}
func (settingsOrb) InstallSpeechModel()                                      {}
func (settingsOrb) ConnectBrain(application.BrainConnect) error              { return nil }
func (settingsOrb) UseBrainSource(string) error                              { return nil }
func (settingsOrb) SetBrainModel(string, string) error                       { return nil }
func (settingsOrb) ConnectSpeech(application.SpeechConnect) error            { return nil }
func (settingsOrb) UseSpeechSource(domain.ModelKind, string) error           { return nil }
func (settingsOrb) SelectSpeechModel(domain.ModelKind, string, string) error { return nil }
func (settingsOrb) InstallModel(domain.ModelKind, string) error              { return nil }
func (settingsOrb) PreviewVoice(string)                                      {}
func (settingsOrb) UpdateSettings(func(*application.Settings)) error         { return nil }
func (settingsOrb) CompleteOnboarding()                                      {}
func (settingsOrb) RequestMicrophone(context.Context) error                  { return nil }
func (settingsOrb) InstallPlugin(string) error                               { return nil }
func (settingsOrb) EnablePlugin(domain.PluginID, bool) error                 { return nil }
func (settingsOrb) ReloadPlugin(domain.PluginID) error                       { return nil }
func (settingsOrb) RollbackPlugin(domain.PluginID, int) error                { return nil }
func (settingsOrb) RemovePlugin(domain.PluginID) error                       { return nil }
func (settingsOrb) ConfigurePlugin(domain.PluginID, json.RawMessage) error   { return nil }
func (settingsOrb) RunViewAction(domain.PluginID, string, domain.ViewAction) error {
	return nil
}
func (settingsOrb) CallViewAction(domain.PluginID, string, domain.ViewAction) (json.RawMessage, error) {
	return nil, nil
}
func (settingsOrb) UndoChange(domain.ChangeID) error { return nil }

func TestAnnouncementIsNotConsolidatedAsAnAnswer(t *testing.T) {
	e := &engine{}
	call := &voiceRun{}
	e.beginResponse(call, realtime.Event{ResponseID: "background", DeliveryID: "result:task"})
	call.reply.Text = "Report ready."
	e.finishReply(call, true, false)
	e.beginResponse(call, realtime.Event{ResponseID: "foreground"})
	call.reply.Text = "Here is your answer."
	e.finishReply(call, true, false)
	if len(e.turns) != 2 || len(call.dialogue) != 1 || call.dialogue[0].Content != "Here is your answer." {
		t.Fatal("announcements should remain visible without becoming conversation memory")
	}
}

func TestVoiceReminderRequiresUserTurn(t *testing.T) {
	ctx := t.Context()
	s, err := proactive.New(ctx, proactive.Config{Store: proactiveDisk.StateFile{Dir: t.TempDir()}, Owner: "local", Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{scheduler: s, Orb: settingsOrb{}, ctx: ctx}
	h := e.optionalVoiceTools(nil, idleModel{}, application.Settings{})[proactive.ReminderToolName]
	if h.Run == nil {
		t.Fatal("missing reminder tool")
	}
	args := json.RawMessage(`{"at":"2026-01-01T00:05:00Z","message":"Tea"}`)
	if _, err := h.Run(ctx, args); err == nil {
		t.Fatal("unattributed request accepted")
	}
	if _, err := h.Run(realtime.WithToolTurn(ctx, realtime.ToolTurn{ID: 1}), args); err == nil {
		t.Fatal("automation armed reminder")
	}
	if _, err := h.Run(realtime.WithToolTurn(ctx, realtime.ToolTurn{ID: 2, User: true}), args); err != nil {
		t.Fatal(err)
	}
	if len(s.Snapshot().Rules) != 1 {
		t.Fatal("wrong reminder count")
	}
}

func TestDesktopProgressIsReplacedInPlace(t *testing.T) {
	e := &engine{observe: &perception.Context{}}
	call := &voiceRun{}
	e.beginResponse(call, realtime.Event{ResponseID: "r"})
	status := realtime.Event{Kind: realtime.ResponseProgress, ResponseID: "r", Text: "I'll check."}
	e.voiceEvent(call, status)
	if len(e.turns) != 1 || e.turns[0].Text != status.Text {
		t.Fatal(e.turns)
	}
	for _, part := range []string{"The field ", "matches."} {
		e.voiceEvent(call, realtime.Event{Kind: realtime.ResponseText, ResponseID: "r", Text: part})
	}
	e.voiceEvent(call, status)
	e.finishReply(call, true, false)
	const want = "The field matches."
	if len(e.turns) != 1 || e.turns[0].Text != want || !e.turns[0].Done || len(call.dialogue) != 1 || call.dialogue[0].Content != want {
		t.Fatal(e.turns, call.dialogue)
	}
}

func TestCarriedSpeechRestoresPlaybackWithoutNewTurn(t *testing.T) {
	e := &engine{audio: &gainProbe{}, observe: &perception.Context{}}
	call := &voiceRun{response: "current", playing: true, cascade: true}
	e.voiceEvent(call, realtime.Event{Kind: realtime.SpeechStarted})
	e.voiceEvent(call, realtime.Event{Kind: realtime.TranscriptFinal, Outcome: realtime.OutcomeCarriedLive, Text: "O K."})
	e.voiceEvent(call, realtime.Event{Kind: realtime.PlaybackUnduck, ResponseID: "current"})
	if len(e.turns) != 0 || e.voice.Phase != domain.VoiceSpeaking {
		t.Fatal("acknowledgement created a pending turn or left voice in hearing state")
	}
}

func TestPlaybackDrainDuringHeldSpeechRestoresVolume(t *testing.T) {
	audio := &gainProbe{}
	e := &engine{audio: audio, observe: &perception.Context{}}
	call := &voiceRun{response: "old", playing: true, cascade: true}
	e.voiceEvent(call, realtime.Event{Kind: realtime.PlaybackDuck})
	e.finishReply(call, true, false)
	if len(audio.gains) != 2 || audio.gains[1] != fullPlaybackGain {
		t.Fatalf("gain still reduced after drain: %v", audio.gains)
	}
}

func TestScreenRevocationDuringCall(t *testing.T) {
	o := &settingsOrb{settings: application.Settings{Visual: "live"}}
	e := &engine{Orb: o}
	tool := e.optionalVoiceTools(nil, idleModel{}, o.settings)["look_at_screen"]
	o.settings.Visual = "off"
	if _, err := tool.Run(realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true}), json.RawMessage(`{"question":"what is open?"}`)); err == nil || err.Error() != "screen viewing is off" {
		t.Fatalf("revoked screen request: %v", err)
	}
}

func TestSpeechOutagePreservesCompletedCaption(t *testing.T) {
	e := &engine{log: slog.Default(), voice: domain.Voice{Phase: domain.VoiceSpeaking}}
	call := &voiceRun{ctx: t.Context(), audio: true}
	e.beginResponse(call, realtime.Event{ResponseID: "reply"})
	e.voiceEvent(call, realtime.Event{Kind: realtime.ResponseText, ResponseID: "reply", Text: "The task is queued."})
	e.voiceEvent(call, realtime.Event{Kind: realtime.Error, ResponseID: "reply", FailureStage: "speech_synthesis"})
	if !call.speechFailed || e.voice.Phase != domain.VoiceSpeaking || e.voice.Problem != "" {
		t.Fatal("speech outage discarded caption", e.voice)
	}
	e.finishReply(call, true, false)
	if len(e.turns) != 1 || !e.turns[0].Done || e.turns[0].Interrupted || e.turns[0].Spoken != 0 || e.turns[0].Text != "The task is queued." {
		t.Fatal(e.turns)
	}
	e.beginResponse(call, realtime.Event{ResponseID: "next"})
	if call.speechFailed {
		t.Fatal("speech failure persisted into next turn")
	}
}

func TestDrawingFailureSettlesWithItsOwnCaption(t *testing.T) {
	e := &engine{log: slog.Default(), voice: domain.Voice{Phase: domain.VoiceSpeaking}}
	call := &voiceRun{ctx: t.Context(), audio: true}
	e.beginResponse(call, realtime.Event{ResponseID: "frame"})
	e.voiceEvent(call, realtime.Event{Kind: realtime.ResponseText, ResponseID: "frame", Text: "The edit failed."})
	e.voiceEvent(call, realtime.Event{Kind: realtime.Error, ResponseID: "frame", FailureStage: "geometry_generation"})
	if call.speechFailed || e.voice.Phase != domain.VoiceSpeaking || e.voice.Problem != "" {
		t.Fatal("a local drawing error terminated the voice session", e.voice)
	}
	e.finishReply(call, true, false)
	if len(e.turns) != 1 || !e.turns[0].Done || e.turns[0].Interrupted || e.turns[0].Spoken == 0 || e.turns[0].Text != "The edit failed." {
		t.Fatal(e.turns)
	}
}

func TestMissingDesktopReadoutPreservesVoiceAndDoesNotInventReply(t *testing.T) {
	e := &engine{observe: &perception.Context{}, log: slog.Default(), voice: domain.Voice{Phase: domain.VoiceThinking}}
	call := &voiceRun{ctx: t.Context(), audio: true}
	e.beginResponse(call, realtime.Event{ResponseID: "read"})
	e.voiceEvent(call, realtime.Event{Kind: realtime.Error, FailureStage: "result_readout", ResponseID: "read"})
	e.voiceEvent(call, realtime.Event{Kind: realtime.ResponseDone, ResponseID: "read", Interrupted: true})
	if call.response != "" || e.voice.Phase != domain.VoiceListening || e.voice.Problem == "" || len(e.turns) != 0 {
		t.Fatal(call.response, e.voice, e.turns)
	}
	e.voiceEvent(call, realtime.Event{Kind: realtime.TranscriptFinal, Text: "Explain the last step"})
	e.beginResponse(call, realtime.Event{ResponseID: "new"})
	e.voiceEvent(call, realtime.Event{Kind: realtime.Error, FailureStage: "result_readout", ResponseID: "read"})
	if call.response != "new" || e.voice.Problem != "" {
		t.Fatal(call.response, e.voice)
	}
}
