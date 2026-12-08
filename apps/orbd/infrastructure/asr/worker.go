// Package asr speaks to a resident speech.cpp worker over private stdio,
// protocol 3, the way Arion drives Qwen3-ASR.
package asr

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	errLoad   = "The speech recognizer could not be loaded."
	errClosed = "The speech recognizer is not available."
	errPrompt = "The speech recognizer cannot take vocabulary hints."
	errAudio  = "The recording could not be read."
)

// Engine is one resident speech.cpp worker. Weights stay loaded. Requests
// are serialized and can be cancelled.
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
	cmd             *exec.Cmd
	stdin           io.WriteCloser
	write           sync.Mutex
	mu              sync.Mutex
	pending         map[string]chan message
	ready           chan message
	done            chan struct{}
	next            atomic.Uint64
	promptSupported bool
	closeOnce       sync.Once
}

type message struct {
	Type     string `json:"type"`
	ID       string `json:"id,omitempty"`
	Text     string `json:"text,omitempty"`
	Stop     string `json:"stop,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
	Model    struct {
		Options []struct {
			Name   string `json:"name"`
			Type   string `json:"type"`
			Steers bool   `json:"steers"`
		} `json:"options"`
	} `json:"model,omitempty"`
}

func (m message) supportsPrompt() bool {
	for _, option := range m.Model.Options {
		if option.Name == "prompt" && option.Type == "string" && option.Steers {
			return true
		}
	}
	return false
}

// Start launches the worker and waits until its weights are resident.
func Start(ctx context.Context, worker, modelFile string) (*Engine, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	path, err := Look(worker)
	if err != nil {
		return nil, errors.New(errLoad)
	}
	life, stop := context.WithCancel(context.Background())
	e := &Engine{
		worker: path, model: modelFile, threads: threads(),
		cancelGrace: 5 * time.Second, serial: make(chan struct{}, 1),
		lifetime: life, stop: stop,
	}
	if err := e.start(ctx); err != nil {
		e.Close()
		return nil, err
	}
	return e, nil
}

func threads() int {
	n := 4
	if n < 1 {
		return 1
	}
	return n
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
			p.promptSupported = m.supportsPrompt()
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
	}
	go p.read(stdout)
	return p, nil
}

func (p *process) read(stdout io.Reader) {
	in := bufio.NewScanner(stdout)
	in.Buffer(make([]byte, 64<<10), 4<<20)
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
		if m.ID == "" || (m.Type != "end" && m.Type != "error" && m.Type != "cancelled") {
			break
		}
		p.mu.Lock()
		ch := p.pending[m.ID]
		delete(p.pending, m.ID)
		p.mu.Unlock()
		if ch != nil {
			ch <- m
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

// Decode transcribes samples. draft is the previous reading of the same
// audio, or empty. hotwords are canonical spellings; an empty list sends an
// empty prompt. Quiet audio returns empty text and does not call the worker.
func (e *Engine) Decode(ctx context.Context, samples []float32, draft string, hotwords []string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	prompt, err := Context(hotwords)
	if err != nil {
		return "", err
	}
	speech, invalid := Classify(samples)
	if invalid {
		return "", errors.New(errAudio)
	}
	if !speech {
		e.mu.Lock()
		closed, failure := e.closed, e.failure
		e.mu.Unlock()
		if closed || e.lifetime.Err() != nil {
			return "", errors.New(errClosed)
		}
		if failure != nil {
			return "", failure
		}
		return "", nil
	}
	text, err := e.once(ctx, samples, prompt, draft)
	if err != nil || prompt == "" || !HotwordEcho(text, hotwords) {
		return text, err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return e.once(ctx, samples, "", draft)
}

func (e *Engine) once(ctx context.Context, samples []float32, prompt, draft string) (string, error) {
	select {
	case e.serial <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-e.lifetime.Done():
		return "", errors.New(errClosed)
	}
	defer func() { <-e.serial }()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(e.lifetime, cancel)
	defer stop()
	e.mu.Lock()
	closed, reload, failure, p := e.closed, e.needsReload, e.failure, e.current
	e.mu.Unlock()
	if closed {
		return "", errors.New(errClosed)
	}
	if failure != nil {
		return "", failure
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
			return "", err
		}
		e.mu.Lock()
		p = e.current
		e.mu.Unlock()
	}
	if prompt != "" && !p.promptSupported {
		return "", errors.New(errPrompt)
	}
	text, err, retired := p.decode(ctx, samples, e.cancelGrace, prompt, draft)
	if retired {
		e.mu.Lock()
		if e.current == p {
			e.current = nil
			e.needsReload = !e.closed
		}
		e.mu.Unlock()
	}
	return text, err
}

func (p *process) decode(ctx context.Context, samples []float32, grace time.Duration, prompt, draft string) (string, error, bool) {
	select {
	case <-p.done:
		return "", errors.New(errLoad), false
	default:
	}
	if ctx.Err() != nil {
		return "", ctx.Err(), false
	}
	pcm := make([]byte, len(samples)*2)
	for i, x := range samples {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return "", errors.New(errAudio), false
		}
		x = max(-1, min(1, x))
		pcmValue := int16(max(-32768, min(32767, int(math.Round(float64(x)*32768)))))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(pcmValue))
	}
	id := strconv.FormatUint(p.next.Add(1), 10)
	ch := make(chan message, 1)
	p.mu.Lock()
	p.pending[id] = ch
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	if err := p.send(map[string]any{"type": "chunk", "id": id, "seq": 0, "pcm": base64.StdEncoding.EncodeToString(pcm)}); err != nil {
		return "", err, false
	}
	transcribe := map[string]any{"type": "transcribe", "id": id, "sample_rate": 16000, "prompt": prompt}
	if draft != "" {
		transcribe["draft"] = draft
	}
	if err := p.send(transcribe); err != nil {
		return "", err, false
	}
	select {
	case m, ok := <-ch:
		if !ok || m.Type != "end" || m.Stop != "complete" {
			return "", errors.New(errLoad), false
		}
		if ctx.Err() != nil {
			return "", ctx.Err(), false
		}
		text, err := Transcript(m.Text)
		return text, err, false
	case <-ctx.Done():
		_ = p.send(map[string]any{"type": "cancel", "id": id})
		select {
		case <-ch:
		case <-p.done:
		case <-time.After(grace):
			select {
			case <-p.done:
				return "", ctx.Err(), false
			default:
			}
			stopProcessTree(p.cmd)
			<-p.done
			return "", ctx.Err(), true
		}
		return "", ctx.Err(), false
	case <-p.done:
		return "", errors.New(errLoad), false
	}
}

// Close stops the worker. It is safe to call more than once.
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
