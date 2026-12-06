package audio

import (
	"math"
	"sync/atomic"

	"orb.local/core/application"
)

// analyze returns an overall loudness and 24 log-spaced band magnitudes,
// each in 0–1. Bands run from 80 Hz to 8 kHz. Amplitude is mapped from
// dBFS with a −60 dB floor, which is the perceptual scale the meters use.
func analyze(samples []float32, rate int) (float32, [24]float32) {
	var bands [24]float32
	if len(samples) == 0 || rate <= 0 {
		return 0, bands
	}
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	level := perceptual(math.Sqrt(sum / float64(len(samples))))

	n := nextPow2(len(samples))
	if n < 256 {
		n = 256
	}
	re := make([]float64, n)
	im := make([]float64, n)
	m := len(samples)
	denom := float64(m - 1)
	if denom < 1 {
		denom = 1
	}
	for i := 0; i < m; i++ {
		w := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/denom))
		re[i] = float64(samples[i]) * w
	}
	fft(re, im)

	edges := bandEdges()
	var power [24]float64
	var count [24]int
	for k := 1; k < n/2; k++ {
		freq := float64(k) * float64(rate) / float64(n)
		if freq < edges[0] || freq > edges[24] {
			continue
		}
		b := bandIndex(edges, freq)
		power[b] += re[k]*re[k] + im[k]*im[k]
		count[b]++
	}
	for b := 0; b < 24; b++ {
		if count[b] == 0 {
			continue
		}
		// Hann's coherent gain is 0.5, so a full-scale sine sits near n/4.
		amp := math.Sqrt(power[b]/float64(count[b])) * 4 / float64(n)
		bands[b] = perceptual(amp)
	}
	return level, bands
}

func perceptual(amp float64) float32 {
	if amp < 1e-7 {
		return 0
	}
	db := 20 * math.Log10(amp)
	v := (db + 60) / 60
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return float32(v)
}

func bandEdges() [25]float64 {
	var edges [25]float64
	const lo, hi = 80.0, 8000.0
	logLo, logHi := math.Log(lo), math.Log(hi)
	for i := range edges {
		t := float64(i) / 24
		edges[i] = math.Exp(logLo + (logHi-logLo)*t)
	}
	return edges
}

func bandIndex(edges [25]float64, freq float64) int {
	for i := 0; i < 23; i++ {
		if freq < edges[i+1] {
			return i
		}
	}
	return 23
}

func nextPow2(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

// fft is an in-place radix-2 transform. len(re) must be a power of two.
func fft(re, im []float64) {
	n := len(re)
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for j&bit != 0 {
			j &^= bit
			bit >>= 1
		}
		j |= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size / 2
		theta := -2 * math.Pi / float64(size)
		wRe := math.Cos(theta)
		wIm := math.Sin(theta)
		for i := 0; i < n; i += size {
			wr, wi := 1.0, 0.0
			for k := 0; k < half; k++ {
				tr := wr*re[i+k+half] - wi*im[i+k+half]
				ti := wr*im[i+k+half] + wi*re[i+k+half]
				re[i+k+half] = re[i+k] - tr
				im[i+k+half] = im[i+k] - ti
				re[i+k] += tr
				im[i+k] += ti
				nwr := wr*wRe - wi*wIm
				wi = wr*wIm + wi*wRe
				wr = nwr
			}
		}
	}
}

// atomicMeter publishes one analysis without a lock. Each field is stored
// on its own, so a reader can observe a mix of two adjacent chunks.
type atomicMeter struct {
	level atomic.Uint32
	bands [24]atomic.Uint32
}

func (m *atomicMeter) store(level float32, bands [24]float32) {
	m.level.Store(math.Float32bits(level))
	for i := range bands {
		m.bands[i].Store(math.Float32bits(bands[i]))
	}
}

func (m *atomicMeter) load() application.Meter {
	var out application.Meter
	out.Level = math.Float32frombits(m.level.Load())
	for i := range out.Bands {
		out.Bands[i] = math.Float32frombits(m.bands[i].Load())
	}
	return out
}
