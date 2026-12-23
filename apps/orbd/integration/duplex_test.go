//go:build darwin && cgo

package integration

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
)

// Follow the realtime capture/playout clock from runtime.FileMic but
// transmit through the normal host WebSocket. A turn can only start
// after the previous response drains, without a guessed response time.
type duplex struct {
	clips   [][]float32
	queue   chan []float32
	mu      sync.Mutex
	cancel  context.CancelFunc
	end     time.Time
	samples int
}

func microphone(t *testing.T, dir string, tc scenario) *duplex {
	d := &duplex{queue: make(chan []float32, 1)}
	for i, turn := range tc.turns {
		file := filepath.Join(dir, fmt.Sprintf("clip-%d.aiff", i))
		check(t, exec.Command("/usr/bin/say", "-v", "Tingting", "-r", "200", "-o", file, turn.request).Run())
		check(t, exec.Command("/usr/bin/afconvert", "-f", "WAVE", "-d", "LEI16@16000", "-c", "1", file, file+".wav").Run())
		pcm, rate, err := audio.Decode(file + ".wav")
		check(t, err)
		if rate != 16000 || len(pcm) == 0 {
			t.Fatal("invalid synthetic audio")
		}
		d.clips = append(d.clips, pcm)
	}
	return d
}
func (d *duplex) Start(ctx context.Context, capture func([]float32)) error {
	ctx, cancel := context.WithCancel(ctx)
	d.mu.Lock()
	d.cancel = cancel
	d.mu.Unlock()
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		var pcm []float32
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if len(pcm) == 0 {
					select {
					case next := <-d.queue:
						pcm = append(make([]float32, 16000), next...)
					default:
					}
				}
				frame := make([]float32, 320)
				pcm = pcm[copy(frame, pcm):]
				capture(frame)
			}
		}
	}()
	return nil
}
func (d *duplex) Play(pcm []float32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if d.end.Before(now) {
		d.end = now
	}
	d.end = d.end.Add(time.Second * time.Duration(len(pcm)) / 24000)
	d.samples += len(pcm)
}
func (d *duplex) Flush()        { d.mu.Lock(); defer d.mu.Unlock(); d.end = time.Time{} }
func (d *duplex) Playing() bool { d.mu.Lock(); defer d.mu.Unlock(); return time.Now().Before(d.end) }
func (d *duplex) Stop() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
	return nil
}
func (d *duplex) Levels() application.Levels { return application.Levels{} }
func (d *duplex) received() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := d.samples
	d.samples = 0
	return n
}
