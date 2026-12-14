package voiceguard

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"orb.local/core/application"
)

type fakeEngine struct{ speaker, hit int }

func (e *fakeEngine) speech(p []float32) bool { return p[0] != 0 }

func (e *fakeEngine) embed([]float32) []float32 { return vector(e.speaker) }

func (e *fakeEngine) keyword([]float32) int { return e.hit }

func (e *fakeEngine) close() {}

func vector(i int) []float32 {
	v := make([]float32, dimension)
	v[i] = 1
	return v
}

func profiles() []profile {
	return []profile{
		{application.Voiceprint{ID: 1, Trusted: true}, vector(1)},
		{application.Voiceprint{ID: 2, Trusted: true}, vector(2)},
		{application.Voiceprint{ID: 3, Trusted: false}, vector(3)},
	}
}

type fixture struct {
	f             filter
	e             fakeEngine
	input, output int
	heard         []float32
	awake         bool
}

func setup(wake bool) *fixture {
	x := &fixture{}
	x.f = filter{policy: policy{Restricted: true, Wake: wake, Profiles: profiles()}, engine: &x.e, awake: func(on bool) { x.awake = on }, send: func(p []float32) {
		x.output++
		if p[0] != 0 {
			x.heard = append(x.heard, p[0])
		}
	}}
	return x
}

func (x *fixture) feed(speaker, n int) {
	var p [frame]float32
	p[0] = float32(speaker)
	if speaker != 0 {
		x.e.speaker = speaker
	}
	for range n / frame {
		x.f.feed(p[:])
		x.input++
	}
}

func TestVoiceprintGate(t *testing.T) {
	for _, id := range []int{1, 2, 3, 4} {
		x := setup(false)
		x.feed(0, rate)
		x.feed(id, rate/2)
		if len(x.heard) != 0 {
			t.Fatal("unverified onset reached the provider")
		}
		x.feed(id, rate*2)
		x.feed(0, 3*rate)
		want := 0
		if id <= 2 {
			want = 125
		}
		if len(x.heard) != want || x.output != x.input {
			t.Errorf("voice %d, heard %d frames want %d, pacing %d / %d", id, len(x.heard), want, x.output, x.input)
		}
	}
	x := setup(false)
	x.f.Profiles = nil
	x.feed(1, rate)
	x.feed(0, 2*rate)
	if len(x.heard) != 0 {
		t.Fatal("empty trust list must block")
	}
}

func TestRecheckLongSpeechAndResetOnPause(t *testing.T) {
	x := setup(false)
	x.feed(1, window)
	x.feed(4, 2*window)
	x.feed(0, rate/2)
	x.feed(2, rate)
	x.feed(0, 3*rate)
	if len(x.heard) != (window+rate)/frame || slices.Contains(x.heard, 4) {
		t.Fatalf("speaker change: %v", x.heard)
	}
}

func TestWakeIsNotATrustBypass(t *testing.T) {
	x := setup(true)
	x.e.hit = rate + preRoll
	x.feed(4, rate)
	x.feed(0, rate)
	if x.awake {
		t.Fatal("untrusted wake armed the next request")
	}
	x.feed(1, rate)
	x.feed(0, rate)
	if !x.awake {
		t.Fatal("trusted wake did not arm")
	}
	x.e.hit = 0
	x.feed(4, rate)
	x.feed(0, rate)
	x.feed(2, rate)
	x.feed(0, 3*rate)
	if x.awake || len(x.heard) != rate/frame || slices.ContainsFunc(x.heard, func(v float32) bool { return v != 2 }) {
		t.Fatalf("armed request: %v", x.heard)
	}
	x.feed(1, rate)
	x.feed(0, 3*rate)
	if len(x.heard) != rate/frame {
		t.Fatal("second request bypassed wake")
	}
}

func TestWakeExpiresAndCombinedRequestPasses(t *testing.T) {
	x := setup(true)
	x.e.hit = rate + preRoll
	x.feed(1, rate)
	x.feed(0, 7*rate)
	x.e.hit = 0
	x.feed(1, rate)
	x.feed(0, 3*rate)
	if x.awake || len(x.heard) > 0 {
		t.Fatal("expired wake admitted speech")
	}
	x.e.hit = rate / 2
	x.feed(2, rate)
	x.feed(0, 3*rate)
	if len(x.heard) != rate/frame {
		t.Fatal("combined request missing")
	}
}

func TestLocalPolicyPersistence(t *testing.T) {
	dir := t.TempDir()
	g := New(dir, nil)
	defer g.Close()
	g.edit(func(p *policy) { p.Profiles = profiles() })
	waitSaved(t, g)
	g.Trust(1, false)
	g.Remove(2)
	next := New(dir, nil)
	defer next.Close()
	state := next.Status()
	if !slices.Equal(state.Profiles, []application.Voiceprint{{ID: 1}, {ID: 3}}) {
		t.Fatalf("restored %+v", state)
	}
	info, err := os.Stat(g.file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private file: %v %v", info, err)
	}
}

func waitSaved(t *testing.T, g *Guard) {
	t.Helper()
	g.mu.Lock()
	done := g.done
	g.mu.Unlock()
	select {
	case <-done:
	case <-time.After(6 * time.Minute):
		t.Fatal("save timed out")
	}
	if st := g.Status(); st.Problem != "" {
		t.Fatalf("save: %+v", st)
	}
}

func TestCorruptProfileBlocksCaptureAndLegacyDefaultPasses(t *testing.T) {
	for _, bad := range []bool{false, true} {
		dir := t.TempDir()
		if bad {
			if err := os.WriteFile(filepath.Join(dir, "voiceprints.json"), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		g := New(dir, nil)
		var passed bool
		s, err := g.Open(func(p []float32) { passed = p[0] != 0 })
		if err != nil {
			t.Fatal(err)
		}
		g.Record()
		if g.Status().Preparing {
			t.Fatal("recording should have exclusive access")
		}
		pcm := make([]float32, frame)
		pcm[0] = 1
		s.Feed(pcm)
		s.Finish()
		if passed == bad || g.Status().Active {
			t.Fatalf("bad=%v passed=%v status=%+v", bad, passed, g.Status())
		}
		g.Close()
	}
}

func TestDeleteWithoutModels(t *testing.T) {
	g := New(t.TempDir(), nil)
	defer g.Close()
	g.saved = policy{Restricted: true, Profiles: profiles()}
	g.current = nil
	g.state.Problem = application.GuardModel
	g.Remove(1)
	g.Trust(2, false)
	if len(g.saved.Profiles) != 2 || g.saved.Profiles[0].Trusted || g.current != nil || g.state.Problem != application.GuardModel {
		t.Fatal("editing offline must keep the microphone blocked")
	}
	if _, err := os.Stat(g.file); err != nil {
		t.Fatal(err)
	}
}

func TestCommandMayFinishAfterWakeWindow(t *testing.T) {
	x := setup(true)
	x.e.hit = rate + preRoll
	x.feed(1, rate)
	x.feed(0, endGap+rate*59/10)
	x.e.hit = 0
	x.feed(2, rate)
	x.feed(0, 3*rate)
	if len(x.heard) != rate/frame {
		t.Fatal("lost a request started before expiry")
	}
}
