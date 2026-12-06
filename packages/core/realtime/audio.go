package realtime

import "encoding/binary"

// pcmResampler interpolates host PCM from 16 kHz to 24 kHz. Keeping phase
// between packets makes recognition independent of the host's framing.
type pcmResampler struct {
	previous int32
	started  bool
	odd      bool
}

func (r *pcmResampler) convert(pcm []byte) []byte {
	out := make([]byte, 0, (len(pcm)/2*3 + 1))
	appendSample := func(sample int32) {
		out = binary.LittleEndian.AppendUint16(out, uint16(int16(sample)))
	}
	for len(pcm) >= 2 {
		next := int32(int16(binary.LittleEndian.Uint16(pcm)))
		pcm = pcm[2:]
		switch {
		case !r.started:
			r.started = true
			appendSample(next)
		case r.odd:
			appendSample((r.previous + 2*next) / 3)
		default:
			appendSample((2*r.previous + next) / 3)
			appendSample(next)
		}
		r.previous = next
		r.odd = !r.odd
	}
	return out
}
