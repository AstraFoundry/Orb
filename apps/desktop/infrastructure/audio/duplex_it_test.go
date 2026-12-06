//go:build darwin

package audio

import (
	"context"
	"math"
	"os"
	"sync"
	"testing"
	"time"
)

func TestDuplexCaptureAndAEC(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to run")
	}
	if err := RequestPermission(context.Background()); err != nil {
		t.Fatal(err)
	}
	on := measureEcho(t, true)
	off := measureEcho(t, false)
	ratio := 0.0
	if off.rms > 0 {
		ratio = on.rms / off.rms
	}
	t.Logf("B3 audio aec_on_rms=%g aec_off_rms=%g ratio=%g on_samples=%d off_samples=%d on_problem=%q off_problem=%q",
		on.rms, off.rms, ratio, on.n, off.n, on.problem, off.problem)
	if on.n < CaptureRate || off.n < CaptureRate {
		t.Fatalf("capture shorter than 1s: on %d off %d", on.n, off.n)
	}
	if off.rms < 0.005 {
		t.Fatalf("microphone did not hear the tone with voice processing off (rms %g)", off.rms)
	}
	if ratio > 0.35 {
		t.Fatalf("echo was not strongly attenuated: on %g off %g ratio %g", on.rms, off.rms, ratio)
	}
}

type echoMeasure struct {
	rms     float64
	n       int
	problem string
}

func measureEcho(t *testing.T, voiceProcessing bool) echoMeasure {
	t.Helper()
	d := New()
	d.SetVoiceProcessing(voiceProcessing)
	var mu sync.Mutex
	var got []float32
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := d.Start(ctx, func(pcm []float32) {
		mu.Lock()
		got = append(got, pcm...)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	d.Play(sine(PlaybackRate, 1000, 0.25, 1.6))
	time.Sleep(2 * time.Second)
	problem := d.Problem()
	_ = d.Stop()
	mu.Lock()
	samples := append([]float32(nil), got...)
	mu.Unlock()
	// The second half is after the canceller has had time to adapt.
	half := samples
	if len(samples) > CaptureRate {
		half = samples[len(samples)/2:]
	}
	return echoMeasure{rms: rms(half), n: len(samples), problem: problem}
}

func rms(x []float32) float64 {
	if len(x) == 0 {
		return 0
	}
	var sum float64
	for _, s := range x {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(len(x)))
}
