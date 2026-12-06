package realtime

import "testing"

func TestResamplerHoldsPhaseAcrossPackets(t *testing.T) {
	var resampler pcmResampler
	first := resampler.convert(pcm16(0, 2))
	second := resampler.convert(pcm16(4, 6))
	third := resampler.convert(pcm16(8, 10))
	if got, want := len(first)/2, 2; got != want {
		t.Fatalf("startup packet produced %d samples", got)
	}
	if got, want := len(second)/2, 3; got != want {
		t.Fatalf("second packet produced %d samples", got)
	}
	if got, want := len(third)/2, 3; got != want {
		t.Fatalf("third packet produced %d samples", got)
	}
	got := append(append(append([]int(nil), samples(first)...), samples(second)...), samples(third)...)
	want := []int{0, 1, 2, 4, 5, 6, 8, 9}
	if len(got) != len(want) {
		t.Fatalf("samples %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sample %d = %d, want %d in %v", i, got[i], want[i], got)
		}
	}
}

func pcm16(values ...int) []byte {
	out := make([]byte, len(values)*2)
	for i, value := range values {
		out[i*2] = byte(value)
		out[i*2+1] = byte(value >> 8)
	}
	return out
}

func samples(pcm []byte) []int {
	out := make([]int, len(pcm)/2)
	for i := range out {
		out[i] = int(int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8))
	}
	return out
}
