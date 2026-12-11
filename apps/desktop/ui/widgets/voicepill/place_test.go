package voicepill

import (
	"testing"

	"orb.local/core/domain"
)

func TestWindowCaption(t *testing.T) {
	live := []domain.VoicePhase{domain.VoiceHearing, domain.VoiceThinking, domain.VoiceSpeaking}
	quiet := []domain.VoicePhase{domain.VoiceOff, domain.VoiceListening, ""}

	for _, phase := range live {
		if WindowCaption("/", phase, true) {
			t.Fatalf("home %s drew the in-window caption", phase)
		}
		if !WindowCaption("/goals", phase, true) {
			t.Fatalf("goals %s hid the in-window caption while Orb was in front", phase)
		}
		if !WindowCaption("/goals/g1", phase, true) {
			t.Fatalf("goal %s hid the in-window caption while Orb was in front", phase)
		}
		if WindowCaption("/goals", phase, false) {
			t.Fatalf("goals %s drew the in-window caption while another app was in front", phase)
		}
	}
	for _, phase := range quiet {
		if WindowCaption("/goals", phase, true) {
			t.Fatalf("goals %s drew a caption after the exchange", phase)
		}
	}
}

func TestFloating(t *testing.T) {
	cases := []struct {
		name                   string
		live, inFront, wasLive bool
		holding                bool
		want                   Float
	}{
		{name: "speaking behind another app", live: true, want: FloatShow},
		{name: "speaking on the goals page", live: true, inFront: true, want: FloatHide},
		{name: "speaking on home", live: true, inFront: true, wasLive: true, want: FloatHide},
		{name: "just finished behind another app", wasLive: true, want: FloatHold},
		{name: "hold still running", holding: true, want: FloatHold},
		{name: "came back during the hold", inFront: true, holding: true, wasLive: true, want: FloatHide},
		{name: "idle behind another app", want: FloatHide},
		{name: "idle on the goals page", inFront: true, want: FloatHide},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Floating(tc.live, tc.inFront, tc.wasLive, tc.holding); got != tc.want {
				t.Fatalf("Floating() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestInFront(t *testing.T) {
	if InFront(false, true, false) {
		t.Fatal("another app in front counted as Orb")
	}
	if !InFront(true, true, false) {
		t.Fatal("Orb with its window on screen was not in front")
	}
	if InFront(true, false, false) {
		t.Fatal("a minimized Orb counted as in front")
	}
	if !InFront(true, false, true) {
		t.Fatal("onboarding on screen was not in front")
	}
}
