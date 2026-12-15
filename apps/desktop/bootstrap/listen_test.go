package bootstrap

import (
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
	"testing"
)

type listenRecorder struct {
	application.Orb
	calls []bool
}

func (r *listenRecorder) Listen(on bool) { r.calls = append(r.calls, on) }

// Both the global shortcut and tray invoke this callback. No main window
// or frontmost-app assumption should be needed to dispatch it.
func TestGlobalListeningWithoutWindow(t *testing.T) {
	for _, phase := range []domain.VoicePhase{"", domain.VoiceOff, domain.VoiceStarting, domain.VoiceListening, domain.VoiceHearing, domain.VoiceThinking, domain.VoiceSpeaking} {
		recorder := new(listenRecorder)
		a := App{orb: recorder, store: &runtime.Store{Orb: recorder}}
		a.store.State.Voice.Phase = phase
		a.toggleListening()
		if len(recorder.calls) != 1 || recorder.calls[0] != (phase == "" || phase == domain.VoiceOff) {
			t.Fatalf("phase %q yielded %v", phase, recorder.calls)
		}
	}
}

type guardedMic struct {
	application.VoiceGuard
	status application.VoiceGuardStatus
}

func (g guardedMic) Status() application.VoiceGuardStatus { return g.status }

type returningRecorder struct {
	listenRecorder
	invited int
}

func (r *returningRecorder) ListenWithBriefing() { r.invited++ }

func TestExplicitVoiceGestureRespectsLocalGuard(t *testing.T) {
	for _, tt := range []struct {
		name      string
		onboarded bool
		guard     application.VoiceGuardStatus
		want      int
	}{
		{"explicit", true, application.VoiceGuardStatus{}, 1},
		{"onboarding", false, application.VoiceGuardStatus{}, 0},
		{"speaker", true, application.VoiceGuardStatus{Restricted: true}, 0},
		{"wake phrase", true, application.VoiceGuardStatus{Wake: true}, 0},
		{"enrollment", true, application.VoiceGuardStatus{Recording: true}, 0},
		{"unavailable", true, application.VoiceGuardStatus{Problem: application.GuardLoad}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			orb := &returningRecorder{}
			a := App{store: &runtime.Store{Orb: orb, Guard: guardedMic{status: tt.guard}}}
			a.store.State.Onboarded = tt.onboarded
			a.toggleListening()
			if orb.invited != tt.want || len(orb.calls)+orb.invited != 1 {
				t.Fatalf("invites %d, ordinary toggles %v", orb.invited, orb.calls)
			}
			a.store.State.Voice.Phase = domain.VoiceListening
			a.toggleListening()
			if orb.invited != tt.want || orb.calls[len(orb.calls)-1] {
				t.Fatal("stop invited speech")
			}
		})
	}
}
