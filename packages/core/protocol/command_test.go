package protocol

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

func TestHostActionTimeoutWaitsForTheMicrophonePrompt(t *testing.T) {
	if HostActionTimeout("mic.start") != 2*time.Minute || HostActionTimeout("mic.request") != 2*time.Minute {
		t.Fatal("microphone actions must wait for the system prompt")
	}
	if HostActionTimeout("screen.snapshot") != 25*time.Second {
		t.Fatal("other host actions keep the short timeout")
	}
}

func TestDispatchPreservesAClosedListen(t *testing.T) {
	orb := &recordOrb{}
	call := Call{Method: "listen", Args: Args{On: false}}
	env, err := Pack(Command, "1", call)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode[Call](env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Dispatch(context.Background(), orb, decoded); err != nil {
		t.Fatal(err)
	}
	if len(orb.calls) != 1 || orb.calls[0] != "listen:false" {
		t.Fatalf("calls: %v", orb.calls)
	}
}

func TestDispatchRemoveConnector(t *testing.T) {
	orb := &recordOrb{}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "removeConnector", Args: Args{ID: "mcp:claude:context7"}}); err != nil {
		t.Fatal(err)
	}
	if len(orb.calls) != 1 || orb.calls[0] != "removeConnector:mcp:claude:context7" {
		t.Fatalf("calls: %v", orb.calls)
	}
}

func TestDispatchSettingsAndUnknownCommand(t *testing.T) {
	orb := &recordOrb{settings: application.Settings{Language: application.English, Voice: "af_sarah"}}
	before := orb.settings
	after := before
	after.Voice = "zf_xiaoxiao"
	patch, err := SettingsDiff(before, after)
	if err != nil || len(patch) != 1 {
		t.Fatalf("patch %+v, %v", patch, err)
	}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "settings", Args: Args{Settings: patch}}); err != nil {
		t.Fatal(err)
	}
	if orb.settings.Voice != "zf_xiaoxiao" || orb.settings.Language != application.English {
		t.Fatalf("settings %+v", orb.settings)
	}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "settings", Args: Args{Settings: map[string]json.RawMessage{"nope": json.RawMessage("true")}}}); err == nil {
		t.Fatal("accepted an unknown setting")
	}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "nope"}); err == nil {
		t.Fatal("accepted an unknown command")
	}
}

func TestDispatchSettingsSuggestionsRoundTripAndReset(t *testing.T) {
	orb := &recordOrb{settings: application.Settings{Language: application.SimplifiedChinese}}

	// Diff and dispatch custom suggestions (with blanks trimmed and capped).
	before := orb.settings
	after := before
	after.Suggestions = []string{"  Check PRs  ", "", "Run tests", "3", "4", "5", "6", "7"}
	patch, err := SettingsDiff(before, after)
	if err != nil || len(patch) != 1 {
		t.Fatalf("patch = %+v, err = %v", patch, err)
	}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "settings", Args: Args{Settings: patch}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Check PRs", "Run tests", "3", "4", "5", "6"}
	if !reflect.DeepEqual(orb.settings.Suggestions, want) {
		t.Fatalf("Suggestions = %#v, want %#v", orb.settings.Suggestions, want)
	}

	// Clearing via empty slice []string{} resets Suggestions without hitting null rejection.
	before = orb.settings
	after = before
	after.Suggestions = []string{}
	patch, err = SettingsDiff(before, after)
	if err != nil || len(patch) != 1 || string(patch["Suggestions"]) != "[]" {
		t.Fatalf("clear patch = %+v, err = %v", patch, err)
	}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "settings", Args: Args{Settings: patch}}); err != nil {
		t.Fatal(err)
	}
	if orb.settings.Suggestions != nil {
		t.Fatalf("expected nil Suggestions after reset, got %#v", orb.settings.Suggestions)
	}

	// Direct agent JSON command over the settings channel also works.
	rawPatch := map[string]json.RawMessage{
		"Suggestions": json.RawMessage(`["  Ask Orb  ", "   ", "Check status"]`),
	}
	if _, err := Dispatch(context.Background(), orb, Call{Method: "settings", Args: Args{Settings: rawPatch}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(orb.settings.Suggestions, []string{"Ask Orb", "Check status"}) {
		t.Fatalf("agent Suggestions = %#v", orb.settings.Suggestions)
	}
}

type recordOrb struct {
	calls    []string
	settings application.Settings
}

func (o *recordOrb) Listen(on bool) {
	if on {
		o.calls = append(o.calls, "listen:true")
	} else {
		o.calls = append(o.calls, "listen:false")
	}
}

func (o *recordOrb) UpdateSettings(change func(*application.Settings)) error {
	if change != nil {
		change(&o.settings)
	}
	return nil
}

func (o *recordOrb) Snapshot() application.State { return application.State{} }
func (o *recordOrb) Subscribe(func()) func()     { return func() {} }
func (o *recordOrb) Levels() application.Levels  { return application.Levels{} }
func (o *recordOrb) Interrupt()                  {}
func (o *recordOrb) Say(string)                  {}
func (o *recordOrb) OpenSession(application.OpenSession) (domain.SessionID, error) {
	return "", nil
}
func (o *recordOrb) Prompt(domain.SessionID, string) error { return nil }
func (o *recordOrb) Cancel(domain.SessionID) error         { return nil }
func (o *recordOrb) Close(domain.SessionID) error          { return nil }
func (o *recordOrb) Answer(domain.SessionID, string, string) error {
	return nil
}
func (o *recordOrb) Timeline(domain.SessionID) []domain.Entry { return nil }
func (o *recordOrb) MarkRead(domain.SessionID)                {}
func (o *recordOrb) Act(domain.FeedID, string) error          { return nil }
func (o *recordOrb) Dismiss(domain.FeedID)                    {}
func (o *recordOrb) EnableTrigger(domain.TriggerID, bool) error {
	return nil
}
func (o *recordOrb) DeleteTrigger(domain.TriggerID) error { return nil }
func (o *recordOrb) Learn(string) error                   { return nil }
func (o *recordOrb) DeleteSkill(domain.SkillID) error     { return nil }
func (o *recordOrb) Forget(domain.FactID) error           { return nil }
func (o *recordOrb) ProbeAgents()                         {}
func (o *recordOrb) EnableAgent(domain.AgentID, bool) error {
	return nil
}
func (o *recordOrb) ScanBorrowables()                            {}
func (o *recordOrb) Borrow([]string) error                       { return nil }
func (o *recordOrb) SetPage(domain.Page)                         {}
func (o *recordOrb) InstallSpeechModel()                         {}
func (o *recordOrb) ConnectBrain(application.BrainConnect) error { return nil }
func (o *recordOrb) UseBrainSource(string) error                 { return nil }
func (o *recordOrb) SetBrainModel(string, string) error          { return nil }
func (o *recordOrb) ConnectSpeech(application.SpeechConnect) error {
	return nil
}
func (o *recordOrb) UseSpeechSource(domain.ModelKind, string) error           { return nil }
func (o *recordOrb) SelectSpeechModel(domain.ModelKind, string, string) error { return nil }
func (o *recordOrb) InstallModel(domain.ModelKind, string) error              { return nil }
func (o *recordOrb) PreviewVoice(string)                                      {}

func (o *recordOrb) RemoveConnector(id domain.ConnectorID) error {
	o.calls = append(o.calls, "removeConnector:"+string(id))
	return nil
}
func (o *recordOrb) CompleteOnboarding()                     {}
func (o *recordOrb) RequestMicrophone(context.Context) error { return nil }
func (o *recordOrb) InstallPlugin(string) error              { return nil }
func (o *recordOrb) EnablePlugin(domain.PluginID, bool) error {
	return nil
}
func (o *recordOrb) ReloadPlugin(domain.PluginID) error        { return nil }
func (o *recordOrb) RollbackPlugin(domain.PluginID, int) error { return nil }
func (o *recordOrb) RemovePlugin(domain.PluginID) error        { return nil }
func (o *recordOrb) ConfigurePlugin(domain.PluginID, json.RawMessage) error {
	return nil
}
func (o *recordOrb) RunViewAction(domain.PluginID, string, domain.ViewAction) error {
	return nil
}
func (o *recordOrb) CallViewAction(domain.PluginID, string, domain.ViewAction) (json.RawMessage, error) {
	return nil, nil
}
func (o *recordOrb) UndoChange(domain.ChangeID) error { return nil }
