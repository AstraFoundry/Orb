package runtime

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/orbstyle"
)

// styleOrb keeps the settings a test changes.
type styleOrb struct {
	settingsOrb
	saved *application.Settings
}

func (o styleOrb) UpdateSettings(change func(*application.Settings)) error {
	change(o.saved)
	return nil
}

func TestExpressHoldsAFaceAndCountsGestures(t *testing.T) {
	e := &engine{}
	tools := e.appearanceTools()
	run := func(args string) error {
		_, err := tools[toolExpress].Run(t.Context(), json.RawMessage(args))
		return err
	}
	if err := run(`{"expression":"happy","gesture":"bounce","seconds":3}`); err != nil {
		t.Fatal(err)
	}
	if err := run(`{"gesture":"bounce"}`); err != nil {
		t.Fatal(err)
	}
	p := e.presenceNow()
	if p.Expression != "happy" || p.Gesture != "bounce" || p.GestureID != 2 || p.Intensity != 1 {
		t.Fatalf("presence = %+v", p)
	}
	for _, bad := range []string{`{}`, `{"expression":"furious"}`, `{"gesture":"moonwalk"}`} {
		if err := run(bad); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
}

func TestExpressPlaysASequence(t *testing.T) {
	e := &engine{}
	run := e.appearanceTools()[toolExpress].Run
	if _, err := run(t.Context(), json.RawMessage(`{"sequence":[{"expression":"surprised","gesture":"hop","seconds":0.8},{"expression":"happy","gesture":"spin","seconds":2}]}`)); err != nil {
		t.Fatal(err)
	}
	p := e.presenceNow()
	if len(p.Sequence) != 2 || p.GestureID != 1 || p.Started.IsZero() {
		t.Fatalf("presence = %+v", p)
	}
	if i, b, ok := p.Step(p.Started.Add(time.Second)); !ok || i != 1 || b.Gesture != "spin" {
		t.Fatalf("step at 1s = %d %+v %v", i, b, ok)
	}
	if _, err := run(t.Context(), json.RawMessage(`{"sequence":[{"expression":"furious","seconds":1}]}`)); err == nil {
		t.Fatal("an unknown beat was accepted")
	}
}

func TestSetAppearanceChecksAgainstTheContract(t *testing.T) {
	var saved application.Settings
	e := &engine{Orb: styleOrb{saved: &saved}, log: slog.New(slog.DiscardHandler)}
	tools := e.appearanceTools()
	out, err := tools[toolSetAppearance].Run(t.Context(), json.RawMessage(`{"material":"pearl","color":"#3b93f0","mood":"curious"}`))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Orb.Material != orbstyle.Pearl || saved.Orb.Color != "#3B93F0" || saved.Orb.Mood != orbstyle.Curious {
		t.Fatalf("saved = %+v", saved.Orb)
	}
	if got := out.(map[string]any)["appearance"].(orbstyle.Style); got.Eyes != orbstyle.Capsule {
		t.Fatalf("resolved = %+v", got)
	}
	before := saved.Orb
	if _, err := tools[toolSetAppearance].Run(t.Context(), json.RawMessage(`{"material":"lava"}`)); err == nil || !strings.Contains(err.Error(), "material") {
		t.Fatalf("err = %v", err)
	}
	if saved.Orb != before {
		t.Fatalf("a refused change was kept: %+v", saved.Orb)
	}
	schema := tools[toolSetAppearance].Tool.Parameters["properties"].(map[string]any)["material"].(map[string]any)
	if len(schema["enum"].([]string)) != len(orbstyle.Materials) {
		t.Fatal("material enum is not the contract's")
	}
}
