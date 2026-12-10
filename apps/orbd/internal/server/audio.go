package server

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/protocol"
)

var errPlayback = errors.New("Orb playback was interrupted.")

// Audio bridges Phase 1's duplex port to the desktop audio device. Batches
// are fenced by host lease and by a response ID through the last receipt.
type Audio struct {
	Server    *Server
	mu        sync.Mutex
	micMu     sync.Mutex
	onCapture func([]float32)
	levels    application.Levels
	batch     *playbackBatch
}

type playbackBatch struct {
	peer          *peer
	meta          protocol.Playback
	started       bool
	startedSignal chan bool
	sealed        bool
	done          chan error
}

func (a *Audio) Start(ctx context.Context, onCapture func([]float32)) error {
	a.micMu.Lock()
	defer a.micMu.Unlock()
	a.mu.Lock()
	a.onCapture = onCapture
	a.mu.Unlock()
	if _, err := a.Server.Action(ctx, "mic.start", nil); err != nil {
		a.mu.Lock()
		a.onCapture = nil
		a.mu.Unlock()
		return err
	}
	return nil
}

func (a *Audio) attach(p *peer) {
	a.micMu.Lock()
	defer a.micMu.Unlock()
	a.mu.Lock()
	active := a.onCapture != nil
	a.mu.Unlock()
	if active {
		_, _ = a.Server.actionOn(p.ctx, p, "mic.start", nil)
	}
}

func (a *Audio) capture(pcm []float32) {
	a.mu.Lock()
	fn := a.onCapture
	a.mu.Unlock()
	if fn != nil {
		fn(pcm)
	}
}

func (a *Audio) RequestMicrophone(ctx context.Context) error {
	_, err := a.Server.Action(ctx, "mic.request", nil)
	return err
}

func (a *Audio) Stop() error {
	a.micMu.Lock()
	defer a.micMu.Unlock()
	a.mu.Lock()
	a.onCapture = nil
	a.mu.Unlock()
	a.Flush()
	if p := a.Server.current(); p != nil {
		// Stop is ordered before the next Start, including rapid UI toggles.
		ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
		defer cancel()
		_, err := a.Server.actionOn(ctx, p, "mic.stop", nil)
		return err
	}
	return nil
}

func (a *Audio) Play(pcm []float32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.batch == nil {
		p := a.Server.current()
		if p == nil || !p.has(protocol.CapabilityAudio) || !p.has(protocol.CapabilityReceipts) {
			return
		}
		id := strconv.FormatUint(a.Server.seq.Add(1), 10)
		a.batch = &playbackBatch{
			peer: p, meta: protocol.Playback{ResponseID: id, SampleRate: 24000}, done: make(chan error, 1), startedSignal: make(chan bool, 1),
		}
		if err := p.send(protocol.PlaybackBegin, "", a.batch.meta); err != nil {
			a.failLocked(err)
			return
		}
	}
	if !a.batch.sealed {
		if err := a.batch.peer.binary(protocol.PCMFrame(protocol.AudioOut, pcm)); err != nil {
			a.failLocked(err)
		}
	}
}

// PlaybackStart returns the receipt channel for the batch currently streaming.
func (a *Audio) PlaybackStart() <-chan bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.batch == nil {
		return nil
	}
	return a.batch.startedSignal
}

// WaitPlayback seals the batch and waits for a host drain receipt.
func (a *Audio) WaitPlayback(ctx context.Context) error {
	return a.SealPlayback()(ctx)
}

// SealPlayback fences the wait to the current response before another starts.
func (a *Audio) SealPlayback() func(context.Context) error {
	a.mu.Lock()
	b := a.batch
	if b == nil {
		a.mu.Unlock()
		return func(context.Context) error { return errPlayback }
	}
	b.sealed = true
	err := b.peer.send(protocol.PlaybackEnd, "", b.meta)
	a.mu.Unlock()
	if err != nil {
		a.flushBatch(b)
		return func(context.Context) error { return err }
	}
	return func(ctx context.Context) error {
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		select {
		case err := <-b.done:
			return err
		case <-ctx.Done():
			a.flushBatch(b)
			return ctx.Err()
		case <-b.peer.ctx.Done():
			a.flushBatch(b)
			return errPlayback
		case <-timer.C:
			a.flushBatch(b)
			return errPlayback
		}
	}
}

func (a *Audio) receipt(p *peer, r protocol.Playback, kind string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if b := a.batch; b != nil && b.peer == p && b.meta.ResponseID == r.ResponseID {
		switch kind {
		case protocol.PlaybackStarted:
			if !b.started {
				b.started = true
				b.startedSignal <- true
				close(b.startedSignal)
			}
		case protocol.PlaybackCompleted:
			if b.sealed && b.started {
				a.failLocked(nil)
			}
		case protocol.PlaybackCancelled:
			a.failLocked(errPlayback)
		}
	}
}

func (a *Audio) failLocked(err error) {
	if !a.batch.started {
		close(a.batch.startedSignal)
	}
	a.batch.done <- err
	a.batch = nil
}

func (a *Audio) Flush() { a.flushBatch(nil) }

// SetPlaybackGain tells the host to change speaker volume immediately,
// including audio already queued. 1 is full level.
func (a *Audio) SetPlaybackGain(gain float32) {
	if gain < 0 {
		gain = 0
	} else if gain > 1 {
		gain = 1
	}
	a.mu.Lock()
	var peer *peer
	if a.batch != nil {
		peer = a.batch.peer
	}
	a.mu.Unlock()
	if peer == nil && a.Server != nil {
		peer = a.Server.current()
	}
	if peer == nil {
		return
	}
	_ = peer.send(protocol.PlaybackGain, "", protocol.PlaybackLevel{Gain: gain})
}

func (a *Audio) flushBatch(expected *playbackBatch) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if b := a.batch; b != nil && (expected == nil || b == expected) {
		a.failLocked(errPlayback)
		_ = b.peer.send(protocol.PlaybackFlush, "", b.meta)
	}
}

func (a *Audio) Playing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.batch != nil
}

func (a *Audio) Levels() application.Levels {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.levels
}

func (a *Audio) setLevels(levels application.Levels) {
	a.mu.Lock()
	a.levels = levels
	a.mu.Unlock()
}

func (a *Audio) detached(p *peer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.levels = application.Levels{}
	if a.batch != nil && a.batch.peer == p {
		a.failLocked(errPlayback)
	}
}
