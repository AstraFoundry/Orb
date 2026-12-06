package protocol

import (
	"math"
	"testing"
)

func TestPCMRoundTrip(t *testing.T) {
	in := []float32{0, 0.5, -0.5, 1, -1, 2, -2}
	frame := PCMFrame(AudioOut, in)
	got, err := DecodePCM(frame, AudioOut)
	if err != nil {
		t.Fatal(err)
	}
	want := []float32{0, 0.5, -0.5, 1, -1, 1, -1}
	if len(got) != len(want) {
		t.Fatalf("length %d", len(got))
	}
	for i := range want {
		if math.Abs(float64(got[i]-want[i])) > 1.0/32768 {
			t.Fatalf("sample %d: got %v want %v", i, got[i], want[i])
		}
	}
	if _, err := DecodePCM(frame, AudioIn); err == nil {
		t.Fatal("accepted the wrong frame kind")
	}
	if _, err := DecodePCM([]byte{AudioIn}, AudioIn); err == nil {
		t.Fatal("accepted an empty frame")
	}
}
