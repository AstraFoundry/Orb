// Package ttsworker drives a resident speech.cpp 0.8.11 synthesis worker
// (Qwen3-TTS 0.6B / 1.7B) over private stdio JSON Lines, protocol 3.
// Follows the same resident process pattern as infrastructure/asr/worker.go.
package ttsworker

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"orb.local/desktop/infrastructure/audio"
	"orb.local/orbd/infrastructure/asr"
)

const (
	errLoad   = "The speech synthesizer could not be loaded."
	errClosed = "The speech synthesizer is not available."

	outputRate = 24000
)

// Engine is one resident speech.cpp synthesis worker. Weights stay loaded.
// Requests are serialized and can be cancelled on barge-in.
type Engine struct {
	worker      string
	model       string
	threads     int
	cancelGrace time.Duration

	serial   chan struct{}
	lifetime context.Context
	stop     context.CancelFunc

	mu          sync.Mutex
	current     *process
	needsReload bool
	failure     error
	closed      bool
	closeOnce   sync.Once
}

type process struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	write      sync.Mutex
	mu         sync.Mutex
	pending    map[string]chan message
	ready      chan message
	done       chan struct{}
	next       atomic.Uint64
	sampleRate int
	closeOnce  sync.Once
}

type message struct {
	Type     string `json:"type"`
	ID       string `json:"id,omitempty"`
	Seq      int    `json:"seq,omitempty"`
	PCM      string `json:"pcm,omitempty"`
	Stop     string `json:"stop,omitempty"`
	Error    string `json:"error,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
	Model    struct {
		SampleRate int `json:"sample_rate"`
	} `json:"model,omitempty"`
}

// Start launches the speech.cpp worker for modelFile and waits until weights
// are resident in memory.
func Start(ctx context.Context, worker, modelFile string) (*Engine, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	path, err := asr.Look(worker)
	if err != nil {
		return nil, errors.New(errLoad)
	}
	life, stop := context.WithCancel(context.Background())
	e := &Engine{
		worker: path, model: modelFile, threads: 4,
		cancelGrace: 5 * time.Second, serial: make(chan struct{}, 1),
		lifetime: life, stop: stop,
	}
	if err := e.start(ctx); err != nil {
		e.Close()
		return nil, err
	}
	return e, nil
}

func (e *Engine) start(ctx context.Context) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return errors.New(errClosed)
	}
	e.needsReload = false
	p, err := startProcess(e.worker, e.model, e.threads)
	if err == nil {
		e.current = p
	}
	e.mu.Unlock()
	if err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	stop := context.AfterFunc(e.lifetime, cancel)
	defer stop()
	select {
	case m := <-p.ready:
		if m.Type == "ready" && m.Protocol == 3 {
			if m.Model.SampleRate > 0 {
				p.sampleRate = m.Model.SampleRate
			} else {
				p.sampleRate = outputRate
			}
			if err := wait.Err(); err != nil {
				p.close()
				if errors.Is(err, context.DeadlineExceeded) {
					return errors.New(errLoad)
				}
				return err
			}
			return nil
		}
	case <-wait.Done():
		p.close()
		if errors.Is(wait.Err(), context.DeadlineExceeded) {
			return errors.New(errLoad)
		}
		return wait.Err()
	case <-p.done:
	}
	p.close()
	return errors.New(errLoad)
}

func startProcess(worker, model string, threads int) (*process, error) {
	cmd := exec.Command(worker, "worker", model, "--threads", strconv.Itoa(threads), "--no-warmup")
	cmd.Env = append(os.Environ(), "SPEECH_NO_UPDATE_CHECK=1")
	prepareProcess(cmd)
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.New(errLoad)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, errors.New(errLoad)
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, errors.New(errLoad)
	}
	p := &process{
		cmd: cmd, stdin: stdin, pending: map[string]chan message{},
		ready: make(chan message, 1), done: make(chan struct{}),
		sampleRate: outputRate,
	}
	go p.read(stdout)
	return p, nil
}

func (p *process) read(stdout io.Reader) {
	in := bufio.NewScanner(stdout)
	in.Buffer(make([]byte, 64<<10), 8<<20)
	for in.Scan() {
		var m message
		if json.Unmarshal(in.Bytes(), &m) != nil {
			break
		}
		if m.Type == "ready" || m.Type == "fatal" {
			select {
			case p.ready <- m:
			default:
			}
			continue
		}
		if m.Type == "progress" {
			continue
		}
		if m.ID == "" {
			break
		}
		switch m.Type {
		case "chunk":
			p.mu.Lock()
			ch := p.pending[m.ID]
			p.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case "end", "error", "cancelled":
			p.mu.Lock()
			ch := p.pending[m.ID]
			delete(p.pending, m.ID)
			p.mu.Unlock()
			if ch != nil {
				ch <- m
				close(ch)
			}
		default:
			break
		}
	}
	stopProcessTree(p.cmd)
	_ = p.cmd.Wait()
	p.mu.Lock()
	for id, ch := range p.pending {
		close(ch)
		delete(p.pending, id)
	}
	p.mu.Unlock()
	close(p.done)
}

func (p *process) send(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return errors.New(errLoad)
	}
	p.write.Lock()
	defer p.write.Unlock()
	_, err = p.stdin.Write(append(data, '\n'))
	if err != nil {
		return errors.New(errLoad)
	}
	return nil
}

// Synthesize streams 24 kHz mono float32 chunks for text. Closing or cancelling
// ctx stops the request in flight.
func (e *Engine) Synthesize(ctx context.Context, text, lang, voice string) (<-chan []float32, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("There is nothing to say.")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make(chan []float32, 8)
	go func() {
		defer close(out)
		_ = e.runOne(ctx, text, lang, voice, out)
	}()
	return out, nil
}

func (e *Engine) runOne(ctx context.Context, text, lang, voice string, out chan<- []float32) error {
	select {
	case e.serial <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-e.lifetime.Done():
		return errors.New(errClosed)
	}
	defer func() { <-e.serial }()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(e.lifetime, cancel)
	defer stop()

	e.mu.Lock()
	closed, reload, failure, p := e.closed, e.needsReload, e.failure, e.current
	e.mu.Unlock()
	if closed {
		return errors.New(errClosed)
	}
	if failure != nil {
		return failure
	}
	if reload || p == nil {
		if err := e.start(ctx); err != nil {
			e.mu.Lock()
			if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				e.current = nil
				e.needsReload = !e.closed
			} else {
				e.failure = err
			}
			e.mu.Unlock()
			return err
		}
		e.mu.Lock()
		p = e.current
		e.mu.Unlock()
	}
	err, retired := p.synthesize(ctx, text, lang, voice, e.cancelGrace, out)
	if retired {
		e.mu.Lock()
		if e.current == p {
			e.current = nil
			e.needsReload = !e.closed
		}
		e.mu.Unlock()
	}
	return err
}

func (p *process) synthesize(ctx context.Context, text, lang, voice string, grace time.Duration, out chan<- []float32) (error, bool) {
	select {
	case <-p.done:
		return errors.New(errLoad), false
	default:
	}
	if ctx.Err() != nil {
		return ctx.Err(), false
	}
	id := strconv.FormatUint(p.next.Add(1), 10)
	ch := make(chan message, 16)
	p.mu.Lock()
	p.pending[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	req := map[string]any{"type": "synthesize", "id": id, "text": text}
	if voice = strings.TrimSpace(voice); voice != "" {
		req["voice"] = voice
	}
	if lang = strings.TrimSpace(lang); lang != "" {
		req["language"] = lang
	}
	if err := p.send(req); err != nil {
		return err, false
	}
	for {
		select {
		case m, ok := <-ch:
			if !ok {
				return errors.New(errLoad), false
			}
			switch m.Type {
			case "chunk":
				samples, err := decodePCM16Base64(m.PCM, p.sampleRate)
				if err != nil {
					return err, false
				}
				if len(samples) == 0 {
					continue
				}
				select {
				case out <- samples:
				case <-ctx.Done():
					return p.cancelInFlight(id, ch, grace)
				}
			case "end":
				if m.Stop != "" && m.Stop != "complete" {
					return errors.New(errLoad), false
				}
				return nil, false
			case "error":
				if m.Error != "" {
					return errors.New(m.Error), false
				}
				return errors.New(errLoad), false
			case "cancelled":
				return context.Canceled, false
			}
		case <-ctx.Done():
			return p.cancelInFlight(id, ch, grace)
		case <-p.done:
			return errors.New(errLoad), false
		}
	}
}

func (p *process) cancelInFlight(id string, ch <-chan message, grace time.Duration) (error, bool) {
	_ = p.send(map[string]any{"type": "cancel", "id": id})
	timer := time.NewTimer(grace)
	defer timer.Stop()
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return context.Canceled, false
			}
		case <-p.done:
			return context.Canceled, false
		case <-timer.C:
			stopProcessTree(p.cmd)
			<-p.done
			return context.Canceled, true
		}
	}
}

func decodePCM16Base64(raw string, rate int) ([]float32, error) {
	if raw == "" {
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, errors.New("invalid synthesized audio chunk")
	}
	if len(data)%2 != 0 {
		data = data[:len(data)-1]
	}
	samples := make([]float32, len(data)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(data[2*i:]))) / 32768
	}
	if rate > 0 && rate != outputRate {
		return audio.Resample(samples, rate, outputRate), nil
	}
	return samples, nil
}

// Close stops the worker. Safe to call more than once.
func (e *Engine) Close() {
	e.closeOnce.Do(func() {
		e.mu.Lock()
		e.closed = true
		e.stop()
		p := e.current
		e.mu.Unlock()
		if p != nil {
			p.close()
		}
	})
}

func (p *process) close() {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			stopProcessTree(p.cmd)
			<-p.done
		}
	})
}
