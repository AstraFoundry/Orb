package orbclient

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"
	"orb.local/core/application"
	"orb.local/core/protocol"
)

// hostAudio owns the hardware for one authenticated connection. A dropped
// connection flushes playback and discards any unacknowledged batch.
type hostAudio struct {
	peer     *connection
	newAudio func() application.AudioDuplex

	mu      sync.Mutex
	device  application.AudioDuplex
	batch   protocol.Playback
	started bool
	sealed  bool
	gain    float32
	gainSet bool
}

func (a *hostAudio) start(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.device != nil {
		return nil
	}
	if a.newAudio == nil {
		return errors.New("Microphone is unavailable.")
	}
	device := a.newAudio()
	// ctx ends when the start action returns. The open microphone follows the
	// connection, so only the permission prompt uses the action context.
	if ask, ok := device.(application.MicrophoneRequester); ok {
		if err := ask.RequestMicrophone(ctx); err != nil {
			return err
		}
	}
	if err := device.Start(a.peer.ctx, a.capture); err != nil {
		_ = device.Stop()
		return err
	}
	a.device = device
	if a.gainSet {
		a.applyGainLocked()
	}
	return nil
}

func (a *hostAudio) capture(pcm []float32) {
	ctx, cancel := context.WithTimeout(a.peer.ctx, 3*time.Second)
	defer cancel()
	if err := a.peer.conn.Write(ctx, websocket.MessageBinary, protocol.PCMFrame(protocol.AudioIn, pcm)); err != nil {
		_ = a.peer.conn.CloseNow()
	}
}

func (a *hostAudio) request(ctx context.Context) error {
	if a.newAudio != nil {
		if d, ok := a.newAudio().(application.MicrophoneRequester); ok {
			return d.RequestMicrophone(ctx)
		}
	}
	return errors.New("Microphone is unavailable.")
}

func (a *hostAudio) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.clear(protocol.PlaybackCancelled)
	if a.device != nil {
		_ = a.device.Stop()
		a.device = nil
	}
}

func (a *hostAudio) control(kind string, meta protocol.Playback) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch kind {
	case protocol.PlaybackBegin:
		a.clear(protocol.PlaybackCancelled)
		if a.device == nil || meta.SampleRate != 24000 || meta.ResponseID == "" {
			_ = a.peer.send(protocol.PlaybackCancelled, "", meta)
			return
		}
		a.batch = meta
	case protocol.PlaybackFlush:
		if a.batch.ResponseID == meta.ResponseID && meta.ResponseID != "" {
			a.clear(protocol.PlaybackCancelled)
		}
	case protocol.PlaybackEnd:
		if a.batch.ResponseID == meta.ResponseID && meta.ResponseID != "" {
			if !a.started {
				a.clear(protocol.PlaybackCancelled)
				return
			}
			a.sealed = true
		}
	}
}

func (a *hostAudio) setGain(gain float32) {
	if gain < 0 {
		gain = 0
	} else if gain > 1 {
		gain = 1
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.gain = gain
	a.gainSet = true
	a.applyGainLocked()
}

func (a *hostAudio) applyGainLocked() {
	if a.device == nil {
		return
	}
	if g, ok := a.device.(interface{ SetPlaybackGain(float32) }); ok {
		g.SetPlaybackGain(a.gain)
	}
}

func (a *hostAudio) play(pcm []float32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.batch.ResponseID == "" || a.sealed {
		return
	}
	a.device.Play(pcm)
	if !a.started {
		a.started = true
		_ = a.peer.send(protocol.PlaybackStarted, "", a.batch)
	}
}

func (a *hostAudio) clear(receipt string) {
	if a.batch.ResponseID == "" {
		return
	}
	if receipt == protocol.PlaybackCancelled {
		a.device.Flush()
	}
	_ = a.peer.send(receipt, "", a.batch)
	a.batch = protocol.Playback{}
	a.started, a.sealed = false, false
}

func (a *hostAudio) publishLevels() {
	ticker := time.NewTicker(time.Second / 30)
	defer ticker.Stop()
	var last application.Levels
	for {
		select {
		case <-a.peer.ctx.Done():
			return
		case <-ticker.C:
			a.mu.Lock()
			var levels application.Levels
			if a.device != nil {
				if a.sealed && !a.device.Playing() {
					a.clear(protocol.PlaybackCompleted)
				}
				levels = a.device.Levels()
			}
			a.mu.Unlock()
			if levels != last {
				if err := a.peer.send(protocol.HostLevels, "", levels); err != nil {
					_ = a.peer.conn.CloseNow()
					return
				}
				last = levels
			}
		}
	}
}
