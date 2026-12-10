//go:build darwin

// Package audio implements application.AudioDuplex on macOS.
// One AVAudioEngine owns the microphone and the speaker. Voice-processing
// I/O cancels the speaker signal out of the microphone; playback is scheduled
// on an AVAudioPlayerNode attached to that engine so it is the echo reference.
package audio

/*
#cgo LDFLAGS: -framework Foundation -framework AVFoundation -framework AVFAudio -framework CoreAudio
#include "engine_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"unsafe"

	"orb.local/core/application"
)

// PermissionStatus is the microphone authorization state.
type PermissionStatus int

const (
	PermissionNotDetermined PermissionStatus = 0
	PermissionRestricted    PermissionStatus = 1
	PermissionDenied        PermissionStatus = 2
	PermissionAuthorized    PermissionStatus = 3
)

// Status reports microphone permission without prompting.
func Status() PermissionStatus {
	return PermissionStatus(C.orb_mic_status())
}

// RequestPermission asks for microphone access when it has not been decided.
// A denial comes back as a plain sentence.
func RequestPermission(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch Status() {
	case PermissionAuthorized:
		return nil
	case PermissionDenied, PermissionRestricted:
		return errors.New("Orb does not have permission to use the microphone.")
	}
	ch := make(chan error, 1)
	go func() {
		if C.orb_mic_request() == 0 {
			ch <- errors.New("Orb does not have permission to use the microphone.")
			return
		}
		ch <- nil
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-ch:
		return err
	}
}

// Duplex is the microphone and speaker as one device.
type Duplex struct {
	voiceProcessing bool
	gain            float32

	mu       sync.Mutex
	idle     *sync.Cond
	eng      *C.orb_engine
	refs     int
	starting bool
	stopped  bool
	once     sync.Once

	wg     sync.WaitGroup
	exited chan struct{}

	problem atomicString
	mic     atomicMeter
	spk     atomicMeter
}

// atomicString holds the latest user-facing problem sentence.
type atomicString struct {
	v atomicValue
}

type atomicValue struct {
	mu sync.Mutex
	s  string
}

func (a *atomicValue) store(s string) {
	a.mu.Lock()
	a.s = s
	a.mu.Unlock()
}

func (a *atomicValue) load() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.s
}

// New returns a duplex with voice processing (echo cancellation) enabled.
// Call SetVoiceProcessing before Start to turn it off.
func New() *Duplex {
	d := &Duplex{voiceProcessing: true, gain: 1}
	d.idle = sync.NewCond(&d.mu)
	return d
}

// SetVoiceProcessing selects echo cancellation. It must be called before Start.
// The default is on. Other-audio ducking stays at its minimum either way.
func (d *Duplex) SetVoiceProcessing(on bool) { d.voiceProcessing = on }

// RequestPermission delegates to the package function.
func (d *Duplex) RequestPermission(ctx context.Context) error { return RequestPermission(ctx) }

// Status delegates to the package function.
func (d *Duplex) Status() PermissionStatus { return Status() }

// Problem is a short sentence when the device cannot be used, or empty.
func (d *Duplex) Problem() string {
	if eng := d.use(); eng != nil {
		defer d.release()
		if s := copyProblem(eng); s != "" {
			return s
		}
	}
	return d.problem.v.load()
}

// Start opens the microphone and speaker. onCapture is called off the audio
// thread with a fresh 16 kHz mono buffer of about 20 ms, after echo cancellation
// when voice processing is on. The slice is owned by the caller.
func (d *Duplex) Start(ctx context.Context, onCapture func([]float32)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	switch {
	case d.eng != nil || d.starting:
		d.mu.Unlock()
		return errors.New("The microphone is already on.")
	case d.stopped:
		d.mu.Unlock()
		return errors.New("The microphone is already closed.")
	}
	d.starting = true
	d.mu.Unlock()
	// An undecided status is the moment to ask. macOS shows its own prompt;
	// a previous denial cannot be asked again and still fails here.
	if err := RequestPermission(ctx); err != nil {
		d.problem.v.store(err.Error())
		d.mu.Lock()
		d.starting = false
		d.idle.Broadcast()
		d.mu.Unlock()
		return err
	}
	vp := C.int(0)
	if d.voiceProcessing {
		vp = 1
	}
	var errPtr *C.char
	eng := C.orb_engine_open(vp, &errPtr)
	if eng == nil {
		msg := "Orb could not open the microphone."
		if errPtr != nil {
			msg = C.GoString(errPtr)
			C.free(unsafe.Pointer(errPtr))
		}
		d.problem.v.store(msg)
		d.mu.Lock()
		d.starting = false
		d.idle.Broadcast()
		d.mu.Unlock()
		return errors.New(msg)
	}
	d.mu.Lock()
	if d.stopped {
		d.starting = false
		d.idle.Broadcast()
		d.mu.Unlock()
		C.orb_engine_shutdown(eng)
		return errors.New("The microphone is already closed.")
	}
	d.eng = eng
	d.exited = make(chan struct{})
	d.starting = false
	d.idle.Broadcast()
	gain := d.gain
	// Apply before releasing the lock so a concurrent duck cannot be
	// overwritten by the startup volume.
	C.orb_engine_set_gain(eng, C.float(gain))
	d.mu.Unlock()
	d.wg.Add(1)
	go d.loop(eng, onCapture)
	go func() {
		select {
		case <-ctx.Done():
			_ = d.Stop()
		case <-d.exited:
		}
	}()
	return nil
}

// Play queues 24 kHz mono float32. The slice is copied before Play returns.
func (d *Duplex) Play(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	level, bands := analyze(pcm, PlaybackRate)
	d.spk.store(level, bands)
	eng := d.use()
	if eng == nil {
		return
	}
	defer d.release()
	C.orb_engine_play(eng, (*C.float)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)))
}

// SetPlaybackGain sets speaker volume in [0, 1], including audio already
// queued. It does not change echo cancellation.
func (d *Duplex) SetPlaybackGain(gain float32) {
	if gain < 0 {
		gain = 0
	} else if gain > 1 {
		gain = 1
	}
	d.mu.Lock()
	d.gain = gain
	d.mu.Unlock()
	eng := d.use()
	if eng == nil {
		return
	}
	defer d.release()
	C.orb_engine_set_gain(eng, C.float(gain))
}

// Flush drops queued speech. The buffer currently in the render callback
// is the last audio that can still be heard.
func (d *Duplex) Flush() {
	eng := d.use()
	if eng == nil {
		return
	}
	defer d.release()
	C.orb_engine_flush(eng)
}

// Playing reports whether a scheduled buffer has not yet finished.
func (d *Duplex) Playing() bool {
	eng := d.use()
	if eng == nil {
		return false
	}
	defer d.release()
	return C.orb_engine_queued(eng) > 0
}

// Levels returns the latest mic (after echo cancellation) and speaker meters.
func (d *Duplex) Levels() application.Levels {
	return application.Levels{Mic: d.mic.load(), Speaker: d.spk.load()}
}

// Stop closes the device. It is safe to call more than once.
func (d *Duplex) Stop() error {
	d.once.Do(func() {
		d.mu.Lock()
		d.stopped = true
		for d.starting {
			d.idle.Wait()
		}
		eng := d.eng
		exited := d.exited
		d.mu.Unlock()
		if eng != nil {
			C.orb_engine_request_stop(eng)
		}
		if exited != nil {
			d.wg.Wait()
		}
		d.mu.Lock()
		d.stopped = true
		for d.refs > 0 {
			d.idle.Wait()
		}
		eng = d.eng
		d.eng = nil
		d.mu.Unlock()
		if eng != nil {
			if s := copyProblem(eng); s != "" {
				d.problem.v.store(s)
			}
			C.orb_engine_shutdown(eng)
		}
	})
	return nil
}

func (d *Duplex) use() *C.orb_engine {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.eng == nil || d.stopped {
		return nil
	}
	d.refs++
	return d.eng
}

func (d *Duplex) release() {
	d.mu.Lock()
	d.refs--
	if d.refs == 0 {
		d.idle.Broadcast()
	}
	d.mu.Unlock()
}

func (d *Duplex) loop(eng *C.orb_engine, onCapture func([]float32)) {
	defer close(d.exited)
	defer d.wg.Done()
	const scratchN = 8192
	buf := (*C.float)(C.malloc(C.size_t(scratchN) * C.size_t(unsafe.Sizeof(C.float(0)))))
	if buf == nil {
		return
	}
	defer C.free(unsafe.Pointer(buf))
	var res *Resampler
	var pending []float32
	seenRestarts := 0
	for {
		if C.orb_engine_wait(eng) == 0 {
			return
		}
		if n := int(C.orb_engine_restarts(eng)); n != seenRestarts {
			seenRestarts = n
			slog.Info("audio device changed", "restarts", n)
			if s := copyProblem(eng); s != "" {
				slog.Warn("audio device", "problem", s)
			}
		}
		rate := int(C.orb_engine_input_rate(eng))
		if rate > 0 && (res == nil || res.from != rate) {
			res = NewResampler(rate, CaptureRate)
			pending = pending[:0]
		}
		if res == nil {
			continue
		}
		for {
			n := int(C.orb_engine_read(eng, buf, C.int(scratchN)))
			if n <= 0 {
				break
			}
			samples := unsafe.Slice((*float32)(unsafe.Pointer(buf)), n)
			pending = append(pending, res.Process(samples)...)
			for len(pending) >= CaptureFrame {
				chunk := make([]float32, CaptureFrame)
				copy(chunk, pending[:CaptureFrame])
				copy(pending, pending[CaptureFrame:])
				pending = pending[:len(pending)-CaptureFrame]
				level, bands := analyze(chunk, CaptureRate)
				d.mic.store(level, bands)
				if onCapture != nil {
					onCapture(chunk)
				}
			}
		}
	}
}

func copyProblem(eng *C.orb_engine) string {
	buf := (*C.char)(C.malloc(512))
	if buf == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(buf))
	if C.orb_engine_copy_problem(eng, buf, 512) == 0 {
		return ""
	}
	return C.GoString(buf)
}

var _ application.AudioDuplex = (*Duplex)(nil)
