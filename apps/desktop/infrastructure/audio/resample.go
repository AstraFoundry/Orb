package audio

import "math"

// CaptureRate is the mono rate Hearing expects.
const CaptureRate = 16000

// PlaybackRate is the mono rate Speech produces and Play accepts.
const PlaybackRate = 24000

// Frame samples at CaptureRate. Twenty milliseconds.
const CaptureFrame = CaptureRate * 20 / 1000

// Resampler converts mono float32 audio between sample rates.
// Downsampling uses a windowed-sinc low-pass so energy above the new
// Nyquist does not alias, then linear interpolation.
type Resampler struct {
	from, to int
	kernel   []float32
	firHist  []float32
	pending  []float32
	pos      float64
}

// NewResampler returns a streaming converter. from and to are Hertz.
func NewResampler(from, to int) *Resampler {
	if from <= 0 {
		from = 1
	}
	if to <= 0 {
		to = 1
	}
	r := &Resampler{from: from, to: to}
	if from != to {
		cutoff := 0.45
		if to < from {
			cutoff = 0.45 * float64(to) / float64(from)
		}
		r.kernel = sincKernel(63, cutoff)
		r.firHist = make([]float32, len(r.kernel)-1)
	}
	return r
}

// Process filters and resamples in. The returned slice is owned by the caller.
// State is kept across calls so a stream can be split into arbitrary chunks.
func (r *Resampler) Process(in []float32) []float32 {
	if len(in) == 0 {
		return nil
	}
	if r.from == r.to {
		out := make([]float32, len(in))
		copy(out, in)
		return out
	}
	filtered := r.filter(in)
	r.pending = append(r.pending, filtered...)
	step := float64(r.from) / float64(r.to)
	out := make([]float32, 0, int(float64(len(filtered))/step)+1)
	for r.pos+1 < float64(len(r.pending)) {
		i := int(r.pos)
		frac := float32(r.pos - float64(i))
		s := r.pending[i]*(1-frac) + r.pending[i+1]*frac
		out = append(out, s)
		r.pos += step
	}
	// A downsampling step can land past the last sample. Keep that overshoot
	// so the next chunk continues at the right phase.
	drop := int(r.pos)
	if drop > len(r.pending) {
		r.pos -= float64(len(r.pending))
		r.pending = r.pending[:0]
	} else if drop > 0 {
		r.pending = append([]float32(nil), r.pending[drop:]...)
		r.pos -= float64(drop)
	}
	return out
}

// Resample converts a whole buffer, flushing the filter delay so the tail
// is not left in the resampler.
func Resample(in []float32, from, to int) []float32 {
	if len(in) == 0 || from == to {
		out := make([]float32, len(in))
		copy(out, in)
		return out
	}
	r := NewResampler(from, to)
	out := r.Process(in)
	tail := r.Process(make([]float32, len(r.kernel)+2))
	return append(out, tail...)
}

func (r *Resampler) filter(in []float32) []float32 {
	taps := len(r.kernel)
	buf := make([]float32, len(r.firHist)+len(in))
	copy(buf, r.firHist)
	copy(buf[len(r.firHist):], in)
	out := make([]float32, len(in))
	for i := range in {
		var acc float32
		for j := 0; j < taps; j++ {
			acc += buf[i+j] * r.kernel[j]
		}
		out[i] = acc
	}
	copy(r.firHist, buf[len(buf)-(taps-1):])
	return out
}

// sincKernel is a Hamming-windowed low-pass. cutoff is cycles per sample (0–0.5).
func sincKernel(taps int, cutoff float64) []float32 {
	if taps%2 == 0 {
		taps++
	}
	mid := taps / 2
	k := make([]float32, taps)
	var sum float64
	for i := 0; i < taps; i++ {
		x := float64(i - mid)
		var sinc float64
		if x == 0 {
			sinc = 2 * cutoff
		} else {
			sinc = math.Sin(2*math.Pi*cutoff*x) / (math.Pi * x)
		}
		w := 0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/float64(taps-1))
		v := sinc * w
		k[i] = float32(v)
		sum += v
	}
	inv := float32(1 / sum)
	for i := range k {
		k[i] *= inv
	}
	return k
}
