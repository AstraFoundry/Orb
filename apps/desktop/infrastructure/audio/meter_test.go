package audio

import (
	"math"
	"testing"
)

func TestBandEdgesAreLogSpaced(t *testing.T) {
	edges := bandEdges()
	if math.Abs(edges[0]-80) > 0.01 || math.Abs(edges[24]-8000) > 0.1 {
		t.Fatalf("edges = %v … %v", edges[0], edges[24])
	}
	ratio := edges[1] / edges[0]
	for i := 1; i < len(edges); i++ {
		if edges[i] <= edges[i-1] {
			t.Fatalf("edges not increasing at %d", i)
		}
		got := edges[i] / edges[i-1]
		if math.Abs(got-ratio) > 0.001 {
			t.Fatalf("ratio at %d = %f, want %f", i, got, ratio)
		}
	}
}

func TestAnalyzeSilenceAndSine(t *testing.T) {
	silence := make([]float32, CaptureFrame)
	level, bands := analyze(silence, CaptureRate)
	if level != 0 {
		t.Fatalf("silence level %f", level)
	}
	for i, b := range bands {
		if b != 0 {
			t.Fatalf("silence band %d = %f", i, b)
		}
	}

	tone := sine(CaptureRate, 1000, 1, 0.02)
	level, bands = analyze(tone, CaptureRate)
	if level < 0.9 || level > 1 {
		t.Fatalf("full-scale sine level = %f", level)
	}
	edges := bandEdges()
	want := bandIndex(edges, 1000)
	peak := 0
	for i := range bands {
		if bands[i] < 0 || bands[i] > 1 {
			t.Fatalf("band %d = %f, out of 0–1", i, bands[i])
		}
		if bands[i] > bands[peak] {
			peak = i
		}
	}
	if peak != want {
		t.Fatalf("peak band %d, want %d (the 1 kHz band)", peak, want)
	}
	if bands[peak] < 0.2 {
		t.Fatalf("peak band magnitude %f", bands[peak])
	}
}

func TestAnalyzeQuietIsZero(t *testing.T) {
	tiny := make([]float32, CaptureFrame)
	for i := range tiny {
		tiny[i] = 1e-6
	}
	level, _ := analyze(tiny, CaptureRate)
	if level != 0 {
		t.Fatalf("tiny level %f", level)
	}
}

func TestAtomicMeterRoundTrip(t *testing.T) {
	var m atomicMeter
	var bands [24]float32
	bands[3] = 0.25
	m.store(0.5, bands)
	got := m.load()
	if got.Level != 0.5 || got.Bands[3] != 0.25 || got.Bands[0] != 0 {
		t.Fatalf("meter = %+v", got)
	}
}
