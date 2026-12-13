package settings

import (
	"encoding/json"
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
)

// TestSelfImprovementOnlyLowersByVoice checks Orb can be reined in by
// voice but never let itself change more freely.
func TestSelfImprovementOnlyLowersByVoice(t *testing.T) {
	orb := preview.New(application.English, false)
	orb.Static = true
	store := runtime.New(orb)
	store.Dispatch = func(fn func()) { fn() }
	run := func(value string) error {
		store.State = orb.Snapshot()
		for _, a := range Tools(store).Actions {
			if a.Tool.Name == "lower_self_improvement" {
				_, err := a.Work(json.RawMessage(`{"value":"` + value + `"}`))
				return err
			}
		}
		t.Fatal("no lower_self_improvement tool")
		return nil
	}
	level := func() domain.SelfImprove { return orb.Snapshot().Settings.SelfImprove }

	_ = orb.UpdateSettings(func(x *application.Settings) { x.SelfImprove = domain.SelfImproveAuto })
	if err := run("ask"); err != nil || level() != domain.SelfImproveAsk {
		t.Fatalf("auto → ask: %v, now %q", err, level())
	}
	if err := run("off"); err != nil || level() != domain.SelfImproveOff {
		t.Fatalf("ask → off: %v, now %q", err, level())
	}
	if err := run("ask"); err == nil || level() != domain.SelfImproveOff {
		t.Fatalf("off → ask must be refused: %v, now %q", err, level())
	}
	if err := run("auto"); err == nil {
		t.Fatal("auto must be refused")
	}
	for _, a := range Tools(store).Actions {
		if a.Tool.Name != "lower_self_improvement" && (a.Tool.Name == "set_self_improvement" || a.Tool.Name == "set_self_improve") {
			t.Fatalf("a tool raises self-improvement: %s", a.Tool.Name)
		}
	}
}
