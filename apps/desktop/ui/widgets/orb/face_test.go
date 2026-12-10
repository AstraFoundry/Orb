package orb

import (
	"math"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/orbstyle"
)

func TestTheVocabularyIsComplete(t *testing.T) {
	for _, e := range orbstyle.Expressions {
		if _, ok := expressions[e]; !ok {
			t.Errorf("expression %s has no face", e)
		}
	}
	for _, g := range orbstyle.Gestures {
		if _, ok := gestures[g]; !ok {
			t.Errorf("gesture %s has no movement", g)
		}
	}
	for _, m := range orbstyle.Materials {
		if _, ok := materials[m]; !ok {
			t.Errorf("material %s has no finish", m)
		}
	}
	if len(expressions) != len(orbstyle.Expressions) || len(gestures) != len(orbstyle.Gestures) {
		t.Error("a face or gesture is not in the contract")
	}
}

func TestLifeIsAPureFunctionOfTime(t *testing.T) {
	a := Life(12.34, 0.6, [2]float64{0.5, 0})
	b := Life(12.34, 0.6, [2]float64{0.5, 0})
	if a != b {
		t.Fatalf("%+v != %+v", a, b)
	}
	// blinks happen, and the eyes are open most of the time
	shut, open := 0, 0
	for i := 0; i < 6000; i++ {
		if Life(float64(i)/100, 0.6, [2]float64{}).Lid > 0.5 {
			shut++
		} else {
			open++
		}
	}
	if shut == 0 || shut*20 > open {
		t.Fatalf("shut %d of %d frames", shut, shut+open)
	}
	if m := Life(3, 0, [2]float64{}); m.GazeX != 0 || m.GazeY != 0 {
		t.Fatalf("a calm face glanced: %+v", m)
	}
	for _, at := range []float64{0, 1.7, 40} {
		next := NextBeat(at, 0.6)
		if next <= at || next-at > 6 {
			t.Fatalf("next beat after %v is %v", at, next)
		}
		// the figure wakes at the beat and keeps drawing through it
		if !Busy(next+0.01, 0.6) {
			t.Fatalf("beat at %v is not drawn through", next)
		}
	}
}

func TestSpringLandsWithOvershoot(t *testing.T) {
	var s faceSpring
	s.step(faceOf(orbstyle.Neutral), 0, false)
	goal := faceOf(orbstyle.Surprised)
	peak := 0.0
	for i := 0; i < 120; i++ {
		s.step(goal, 1.0/60, false)
		peak = max(peak, fromVec(s.pos).L.W)
	}
	if peak <= goal.L.W {
		t.Fatalf("no overshoot: peak %v, goal %v", peak, goal.L.W)
	}
	if moving := s.step(goal, 1.0/60, false); moving || math.Abs(fromVec(s.pos).L.W-goal.L.W) > 1e-3 {
		t.Fatalf("not settled: %v", fromVec(s.pos).L.W)
	}
}

func TestTheFaceFollowsThePhaseAndOrbsChoice(t *testing.T) {
	now := time.Unix(1000, 0)
	in := faceInput{phase: domain.VoiceOff, style: orbstyle.Style{}.Resolved(), now: now}
	if f := target(in); f.L.Lid < 1 {
		t.Fatalf("eyes open while the microphone is closed: %+v", f.L)
	}
	in.phase = domain.VoiceListening
	in.presence = domain.Presence{Expression: "love", Intensity: 1, Until: now.Add(time.Second)}
	if f := target(in); f.L.Heart < 0.99 {
		t.Fatalf("Orb's choice was not shown: %+v", f.L)
	}
	in.now = now.Add(2 * time.Second)
	if f := target(in); f.L.Heart != 0 {
		t.Fatal("an expired choice still shows")
	}
	// a shut eye stays a visible line
	e0, _, e2 := eyeValues(faceOf(orbstyle.Wink).R, 1, 0)
	if e0[3] < 0.02 || e2[0] <= 0 {
		t.Fatalf("the winking eye is not a raised line: %v %v", e0, e2)
	}
}

func TestASequencePlaysItsBeatsInOrder(t *testing.T) {
	start := time.Unix(100, 0)
	var s faceState
	in := faceInput{phase: domain.VoiceListening, style: orbstyle.Style{}.Resolved(), now: start}
	s.frame(in)
	in.presence = domain.Presence{GestureID: 1, Started: start, Sequence: []domain.Beat{
		{Expression: "surprised", Gesture: "hop", Seconds: 0.5}, {Expression: "love", Gesture: "spin", Seconds: 2},
	}}
	in.t, in.now = 0.1, start.Add(100*time.Millisecond)
	s.frame(in)
	if len(s.playing) != 1 || target(in).L.W != faceOf(orbstyle.Surprised).L.W {
		t.Fatalf("first beat: %d playing, face %+v", len(s.playing), target(in).L)
	}
	in.t, in.now = 0.7, start.Add(700*time.Millisecond)
	s.frame(in)
	in.t, in.now = 1.0, start.Add(time.Second)
	_, m, _ := s.frame(in)
	if m.Yaw <= 0 || target(in).L.Heart != 1 {
		t.Fatalf("second beat did not spin into love: %+v", m)
	}
	if len(s.playing) != 1 {
		t.Fatalf("a beat's gesture replayed: %d playing", len(s.playing))
	}
	in.now = start.Add(3 * time.Second)
	if target(in).L.Heart != 0 {
		t.Fatal("the sequence outlived its beats")
	}
}

func TestGesturesPlayOnceWhenOrbAsks(t *testing.T) {
	var s faceState
	in := faceInput{phase: domain.VoiceListening, style: orbstyle.Style{}.Resolved(), now: time.Unix(0, 0), presence: domain.Presence{Gesture: "spin", GestureID: 3}}
	s.frame(in) // a gesture already asked for before the Orb appeared is not replayed
	if len(s.playing) != 0 {
		t.Fatal("replayed an old gesture")
	}
	in.presence.GestureID, in.t = 4, 0.1
	s.frame(in)
	in.t = 0.6
	_, m, moving := s.frame(in)
	if !moving || m.Yaw <= 0 {
		t.Fatalf("spin not playing: %+v", m)
	}
	in.t = 2
	if _, m, _ := s.frame(in); m.Yaw != 0 || len(s.playing) != 0 {
		t.Fatalf("spin did not end: %+v", m)
	}
	in.reduce, in.presence.GestureID = true, 5
	if _, m, _ := s.frame(in); m != (Motion{}) {
		t.Fatalf("reduced motion still moves: %+v", m)
	}
}
