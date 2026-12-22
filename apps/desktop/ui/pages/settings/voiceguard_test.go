package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
)

type guardControls struct {
	application.VoiceGuard
	state   application.VoiceGuardStatus
	removed int
}

func (g *guardControls) Status() application.VoiceGuardStatus {
	s := g.state
	s.Profiles = append([]application.Voiceprint(nil), s.Profiles...)
	return s
}
func (g *guardControls) Trust(id int, on bool)  { g.state.Profiles[id-1].Trusted = on }
func (g *guardControls) Remove(id int)          { g.removed = id }
func (g *guardControls) Record()                { g.state.Recording = true }
func (g *guardControls) Cancel()                { g.state.Recording = false }
func (g *guardControls) RequireWake(on bool)    { g.state.Wake = on }
func (g *guardControls) RequireTrusted(on bool) { g.state.Restricted = on }

func TestVoiceProtectionControls(t *testing.T) {
	store := runtime.New(preview.New(application.English, true))
	cat := store.Copy()
	g := &guardControls{}
	g.state.Profiles = []application.Voiceprint{{ID: 1, Trusted: true}, {ID: 2}}
	store.Guard = g
	var st State
	st.Reveal("voice")
	tt := ui.NewTester(func(c *ui.Context) {
		Render(c, theme.Apply(c), store, &st)
	}, 760, 680)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	clickSwitch(t, tt, cat.Text(copy.GuardWake))
	clickSwitch(t, tt, cat.Text(copy.GuardRestricted))
	clickSwitch(t, tt, "Trust Voiceprint 2")
	click("Delete Voiceprint 1")
	if !g.state.Wake || !g.state.Restricted || !g.state.Profiles[1].Trusted || g.removed != 1 {
		t.Fatalf("wrong profile or switch: %+v", g)
	}
	click("Record voiceprint")
	if !g.state.Recording {
		t.Fatal("record did not start")
	}
	click("Cancel")
	if g.state.Recording {
		t.Fatal("record did not stop")
	}
}
