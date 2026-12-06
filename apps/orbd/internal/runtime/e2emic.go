package runtime

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orb.local/core/application"
)

// FileMic is a duplex device for end-to-end runs: instead of a microphone
// it speaks recorded utterances to Orb in real time, with silence between
// them, and instead of a speaker it keeps what Orb says, timing playback by
// its length, and writes each reply to Out as a 24 kHz WAV.
type FileMic struct {
	// Utterances are audio files (any format afconvert reads), said in order.
	Utterances []string
	// Gap is the silence before each utterance after the first.
	Gap time.Duration
	// Lead is the silence before the first utterance. Zero means 2s.
	Lead time.Duration
	// Out is where replies are written; empty keeps none.
	Out string

	mu        sync.Mutex
	playUntil time.Time
	playback  uint64
	reply     []float32
	replies   int
	speaker   application.Meter
	mic       application.Meter
	cancel    context.CancelFunc
}

// ParseFileMic reads ORB_E2E_SPEECH ("a.aiff,b.aiff") into a FileMic.
func ParseFileMic(spec, out string) *FileMic {
	if spec == "" {
		return nil
	}
	mic := &FileMic{Utterances: strings.Split(spec, ","), Gap: 9 * time.Second, Lead: 2 * time.Second, Out: out}
	if v := os.Getenv("ORB_E2E_LEAD"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			mic.Lead = d
		}
	}
	return mic
}

// Start feeds the utterances as 20 ms frames of 16 kHz audio.
func (m *FileMic) Start(ctx context.Context, onCapture func([]float32)) error {
	clips := make([][]float32, 0, len(m.Utterances))
	for _, u := range m.Utterances {
		pcm, err := decode16k(strings.TrimSpace(u))
		if err != nil {
			return fmt.Errorf("e2e speech %s: %w", u, err)
		}
		clips = append(clips, pcm)
	}
	ctx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	go func() {
		const frame = 320 // 20 ms at 16 kHz
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		silence := make([]float32, frame)
		lead := m.Lead
		if lead <= 0 {
			lead = 2 * time.Second
		}
		next := time.Now().Add(lead)
		var cur []float32
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				if cur == nil && len(clips) > 0 && now.After(next) {
					cur, clips = clips[0], clips[1:]
				}
				chunk := silence
				if len(cur) > 0 {
					n := min(frame, len(cur))
					chunk = append(make([]float32, 0, frame), cur[:n]...)
					cur = cur[n:]
					if len(cur) == 0 {
						cur = nil
						next = now.Add(m.Gap)
					}
				}
				m.mu.Lock()
				m.mic = meter(chunk)
				m.mu.Unlock()
				onCapture(chunk)
			}
		}
	}()
	return nil
}

// Play keeps Orb's speech and advances the playback clock by its length.
func (m *FileMic) Play(pcm []float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if m.playUntil.Before(now) {
		if len(m.reply) > 0 {
			m.saveLocked()
		}
		m.playUntil = now
	}
	m.playUntil = m.playUntil.Add(time.Duration(float64(len(pcm)) / 24000 * float64(time.Second)))
	m.reply = append(m.reply, pcm...)
	m.speaker = meter(pcm)
}

// Flush drops what has not been played, as barge-in does.
func (m *FileMic) Flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.playback++
	m.playUntil = time.Now()
	m.reply = nil
}

// SealPlayback captures the current batch and writes its WAV after the
// elapsed playback interval. A flush invalidates the receipt.
func (m *FileMic) SealPlayback() func(context.Context) error {
	m.mu.Lock()
	generation, deadline := m.playback, m.playUntil
	reply := m.reply
	m.reply = nil
	m.mu.Unlock()
	return func(ctx context.Context) error {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.playback != generation {
			return errors.New("recorded playback was interrupted")
		}
		return m.save(reply)
	}
}

// Playing reports whether speech is still sounding.
func (m *FileMic) Playing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Now().Before(m.playUntil)
}

// Stop ends the feed and saves the last reply.
func (m *FileMic) Stop() error {
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Lock()
	m.saveLocked()
	m.mu.Unlock()
	return nil
}

// Levels are the meters of the last frames each way.
func (m *FileMic) Levels() application.Levels {
	m.mu.Lock()
	defer m.mu.Unlock()
	spk := m.speaker
	if !time.Now().Before(m.playUntil) {
		spk = application.Meter{}
	}
	return application.Levels{Mic: m.mic, Speaker: spk}
}

// RequestMicrophone grants itself: no microphone is used.
func (m *FileMic) RequestMicrophone(context.Context) error { return nil }

func (m *FileMic) saveLocked() {
	_ = m.save(m.reply)
	m.reply = nil
}

func (m *FileMic) save(pcm []float32) error {
	if m.Out == "" || len(pcm) == 0 {
		return nil
	}
	m.replies++
	if err := os.MkdirAll(m.Out, 0o700); err != nil {
		return fmt.Errorf("create reply directory: %w", err)
	}
	return writeWAV(filepath.Join(m.Out, fmt.Sprintf("reply-%02d.wav", m.replies)), pcm, 24000)
}

func meter(pcm []float32) application.Meter {
	var sum float64
	for _, v := range pcm {
		sum += float64(v * v)
	}
	var m application.Meter
	if len(pcm) > 0 {
		m.Level = float32(math.Min(1, math.Sqrt(sum/float64(len(pcm)))*4))
	}
	for i := range m.Bands {
		m.Bands[i] = m.Level * (1 - float32(i)/float32(len(m.Bands)))
	}
	return m
}

// decode16k converts a file to 16 kHz mono float32 with afconvert.
func decode16k(path string) ([]float32, error) {
	tmp, err := os.CreateTemp("", "orb-e2e-*.wav")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if out, err := exec.Command("/usr/bin/afconvert", "-f", "WAVE", "-d", "LEI16@16000", "-c", "1", path, tmp.Name()).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("afconvert: %w: %s", err, out)
	}
	data, err := os.ReadFile(tmp.Name())
	if err != nil {
		return nil, err
	}
	// Find the data chunk.
	for i := 12; i+8 <= len(data); {
		id := string(data[i : i+4])
		size := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		if id == "data" {
			body := data[i+8 : min(len(data), i+8+size)]
			pcm := make([]float32, len(body)/2)
			for j := range pcm {
				pcm[j] = float32(int16(binary.LittleEndian.Uint16(body[2*j:]))) / 32768
			}
			return pcm, nil
		}
		i += 8 + size + size%2
	}
	return nil, fmt.Errorf("no audio data")
}

func writeWAV(path string, pcm []float32, rate int) error {
	buf := make([]byte, 44+2*len(pcm))
	copy(buf, "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(36+2*len(pcm)))
	copy(buf[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(buf[16:], 16)
	binary.LittleEndian.PutUint16(buf[20:], 1)
	binary.LittleEndian.PutUint16(buf[22:], 1)
	binary.LittleEndian.PutUint32(buf[24:], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(buf[32:], 2)
	binary.LittleEndian.PutUint16(buf[34:], 16)
	copy(buf[36:], "data")
	binary.LittleEndian.PutUint32(buf[40:], uint32(2*len(pcm)))
	for i, v := range pcm {
		s := int16(math.Max(-1, math.Min(1, float64(v))) * 32767)
		binary.LittleEndian.PutUint16(buf[44+2*i:], uint16(s))
	}
	return os.WriteFile(path, buf, 0o644)
}
