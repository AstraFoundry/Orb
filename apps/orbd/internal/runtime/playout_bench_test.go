//go:build linux && orbqta && orbbench

package runtime

import (
	"encoding/binary"
	"fmt"
	"testing"
	"time"
)

// Model a 24 kHz mono PCM sink beginning with the first packet. This is
// diagnostic only. The OS and a physical device may buffer differently.
type playoutClock struct {
	first, until      time.Time
	samples, stalls   int
	dry               time.Duration
	signal, triggered bool
}

const outputHz = 24000

// Is there activity above -40 dBFS RMS in a 20 ms block?
func activeBlock(pcm []byte) bool {
	const frames = outputHz / 50
	if len(pcm) < 2*frames {
		return false
	}
	var sum int64
	for i := 0; i < 2*frames; i += 2 {
		v := int64(int16(binary.LittleEndian.Uint16(pcm[i:])))
		sum += v * v
	}
	return sum*10000 >= frames*32768*32768
}

func (p *playoutClock) add(now time.Time, pcm []byte) (signalDelay time.Duration, trigger time.Time) {
	if p.first.IsZero() {
		p.first, p.until = now, now
	}
	if now.After(p.until) {
		gap := now.Sub(p.until)
		p.dry += gap
		if gap >= 20*time.Millisecond {
			p.stalls++
		}
		p.until = now
	}
	start := p.until
	n := len(pcm) / 2
	p.until = p.until.Add(time.Duration(n) * time.Second / outputHz)
	p.samples += n
	signalDelay = -1
	for i := 0; !p.signal && i+outputHz/50 <= n; i += outputHz / 50 {
		if activeBlock(pcm[i*2:]) {
			p.signal = true
			signalDelay = start.Sub(p.first) + time.Duration(i)*time.Second/outputHz
		}
	}
	// The microphone clip begins with 200 ms of silence. If synthesis
	// runs ahead, schedule its start against the first future active
	// block instead of missing an entire response with a quiet lead-in.
	const lead = 200 * time.Millisecond
	offset := max(time.Duration(0), now.Add(lead).Sub(start))
	if !p.triggered && offset < p.until.Sub(start) {
		index := int((offset*outputHz + time.Second - 1) / time.Second)
		for i := index; i+outputHz/50 <= n; i += outputHz / 50 {
			if activeBlock(pcm[i*2:]) {
				p.triggered = true
				trigger = start.Add(time.Duration(i)*time.Second/outputHz - lead)
				break
			}
		}
	}
	return signalDelay, trigger
}

func (p *playoutClock) report() {
	if !p.first.IsZero() {
		fmt.Printf("PLAYOUT samples=%d stalls=%d dry_ms=%d span_ms=%d\n", p.samples, p.stalls, p.dry.Milliseconds(), p.until.Sub(p.first).Milliseconds())
	}
	*p = playoutClock{}
}

func TestPlayoutWaitsForSignalAtInterruption(t *testing.T) {
	var p playoutClock
	start := time.Unix(1, 0)
	blank := make([]byte, outputHz*2/10)
	if at, goNow := p.add(start, blank); at >= 0 || !goNow.IsZero() {
		t.Fatal(at, goNow)
	}
	tone := make([]byte, len(blank)*3)
	for i := 0; i < len(tone); i += 2 {
		binary.LittleEndian.PutUint16(tone[i:], 2048)
	}
	if at, goNow := p.add(start.Add(time.Second), tone); at != time.Second || !goNow.Equal(start.Add(time.Second)) || p.dry != 900*time.Millisecond || p.stalls != 1 {
		t.Fatal(p, at, goNow)
	}
	if at, goNow := p.add(start.Add(time.Second), tone); at >= 0 || !goNow.IsZero() {
		t.Fatal(at, goNow)
	}
	q := playoutClock{}
	if at, goNow := q.add(start, tone[:len(blank)]); at != 0 || !goNow.IsZero() {
		t.Fatal(at, goNow)
	}
}

func TestPlayoutWaitsForDelayedBlock(t *testing.T) {
	var p playoutClock
	start := time.Unix(1, 0)
	quiet := make([]byte, 2*outputHz*3/10)
	tone := make([]byte, 2*outputHz/10)
	for i := 0; i < len(tone); i += 2 {
		binary.LittleEndian.PutUint16(tone[i:], 2048)
	}
	if _, at := p.add(start, quiet); !at.IsZero() {
		t.Fatal("scheduled an interruption in silence")
	}
	if delay, at := p.add(start, tone); delay != 300*time.Millisecond || !at.Equal(start.Add(100*time.Millisecond)) {
		t.Fatal(delay, at)
	}
}
