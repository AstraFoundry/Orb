package protocol

import (
	"context"
	"encoding/json"
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
)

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
func (o *recordOrb) ScanBorrowables()                        {}
func (o *recordOrb) Borrow([]string) error                   { return nil }
func (o *recordOrb) CompleteOnboarding()                     {}
func (o *recordOrb) RequestMicrophone(context.Context) error { return nil }
