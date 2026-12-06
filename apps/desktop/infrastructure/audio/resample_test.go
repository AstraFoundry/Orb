package audio

import (
	"math"
	"testing"
)

func TestResampleDCAndLength(t *testing.T) {
	const n = 4800
	in := make([]float32, n)
	for i := range in {
		in[i] = 0.5
	}
	out := Resample(in, 48000, 16000)
	want := float64(n) * 16000 / 48000
	if math.Abs(float64(len(out))-want) > want*0.15 {
		t.Fatalf("len = %d, want about %.0f", len(out), want)
	}
	// Skip the filter transient at both ends.
	var sum float64
	var count int
	for _, s := range out[200 : len(out)-200] {
		sum += float64(s)
		count++
	}
	got := sum / float64(count)
	if math.Abs(got-0.5) > 0.02 {
		t.Fatalf("dc = %f, want 0.5", got)
	}
}

func TestResampleKeeps1kHzRejectsAlias(t *testing.T) {
	keep := resampleRMS(t, 1000)
	alias := resampleRMS(t, 12000)
	if keep < 0.2 {
		t.Fatalf("1 kHz rms = %f, filter removed the tone", keep)
	}
	if alias > keep*0.05 {
		t.Fatalf("12 kHz rms = %f, 1 kHz rms = %f; alias was not rejected", alias, keep)
	}
}

func TestResampleStreamingMatchesOneshot(t *testing.T) {
	in := sine(48000, 1000, 0.2, 0.4)
	one := NewResampler(48000, 16000)
	all := one.Process(in)
	chunked := NewResampler(48000, 16000)
	var got []float32
	for i := 0; i < len(in); i += 100 {
		j := i + 100
		if j > len(in) {
			j = len(in)
		}
		got = append(got, chunked.Process(in[i:j])...)
	}
	if len(got) != len(all) {
		t.Fatalf("streaming len %d, oneshot %d", len(got), len(all))
	}
	for i := range all {
		if math.Abs(float64(got[i]-all[i])) > 1e-5 {
			t.Fatalf("sample %d: streaming %f oneshot %f", i, got[i], all[i])
		}
	}
}

func TestResampleIdentity(t *testing.T) {
	in := []float32{0.1, -0.2, 0.3}
	out := Resample(in, 16000, 16000)
	if len(out) != len(in) {
		t.Fatalf("len %d", len(out))
	}
	for i := range in {
		if out[i] != in[i] {
			t.Fatalf("sample %d changed", i)
		}
	}
}

func resampleRMS(t *testing.T, hz float64) float64 {
	t.Helper()
	in := sine(48000, hz, 0.5, 0.25)
	out := Resample(in, 48000, 16000)
	if len(out) < 800 {
		t.Fatalf("short output %d", len(out))
	}
	mid := out[400 : len(out)-400]
	var sum float64
	for _, s := range mid {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(len(mid)))
}

func sine(rate int, hz, amp, sec float64) []float32 {
	n := int(float64(rate) * sec)
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(amp * math.Sin(2*math.Pi*hz*float64(i)/float64(rate)))
	}
	return out
}
