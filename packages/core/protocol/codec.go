package protocol

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
)

const (
	Path = "/orb"
	// LifecycleShutdown is the loopback route a packaged host uses to ask a
	// stale daemon to exit once it has no live voice session and no active task.
	LifecycleShutdown = "/lifecycle/shutdown-if-idle"
	MaxMessage        = 8 << 20

	// PlaybackBegin precedes ordered audio frames and PlaybackEnd seals the
	// batch. The host reports completion only after its speaker drains.
	PlaybackBegin     = "playback.begin"
	PlaybackEnd       = "playback.end"
	PlaybackCancelled = "playback.cancelled"
	HostLevels        = "host.levels"

	CapabilityAudio    = "audio.pcm16"
	CapabilityReceipts = "playback.receipts"
	CapabilityActions  = "host.actions"
)

type Greeting struct {
	Version      int      `json:"version"`
	Token        string   `json:"token,omitempty"`
	Client       string   `json:"client,omitempty"`
	Daemon       string   `json:"daemon,omitempty"`
	Capabilities []string `json:"capabilities"`
}

type Playback struct {
	ResponseID string `json:"response_id"`
	DeliveryID string `json:"delivery_id,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
}

// PlaybackLevel is the speaker gain applied to audio already queued.
// 1 is full level. A provisional barge-in uses a lower gain until the
// reply is carried or flushed.
type PlaybackLevel struct {
	Gain float32 `json:"gain"`
}

// ScreenOptions bounds an on-demand or live host snapshot.
type ScreenOptions struct {
	MaxHeight int `json:"max_height,omitempty"`
}

// ScreenRecordingRequired is a host permission check, never inferred from a failed frame.
const ScreenRecordingRequired = "screen_recording_required"

// FrameCursor identifies a sample within one local sharing grant.
type FrameCursor struct {
	Sequence uint64 `json:"sequence,omitempty"`
	Lease    uint64 `json:"lease,omitempty"`
}

const ActionWarmWindow = "computer.warm_window"

// ScreenSnapshot carries the JPEG produced by the host.
type ScreenSnapshot struct {
	FrameCursor
	CapturedMS int64  `json:"captured_ms,omitempty"`
	Reason     string `json:"reason,omitempty"` // Local preview diagnostics only.
	Image      []byte `json:"image"`
}

type Action struct {
	Name string          `json:"action"`
	Args json.RawMessage `json:"args,omitempty"`
}

func Pack(kind, id string, payload any) (Envelope, error) {
	e := Envelope{Type: kind, ID: id}
	if payload == nil {
		return e, nil
	}
	var err error
	e.Payload, err = json.Marshal(payload)
	return e, err
}

func Decode[T any](e Envelope) (T, error) {
	var value T
	if err := json.Unmarshal(e.Payload, &value); err != nil {
		return value, fmt.Errorf("%s payload: %w", e.Type, err)
	}
	return value, nil
}

func PCMFrame(kind byte, pcm []float32) []byte {
	frame := make([]byte, 1+len(pcm)*2)
	frame[0] = kind
	for i, sample := range pcm {
		s := int16(math.Round(max(-1, min(32767.0/32768, float64(sample))) * 32768))
		binary.LittleEndian.PutUint16(frame[1+2*i:], uint16(s))
	}
	return frame
}

func DecodePCM(frame []byte, kind byte) ([]float32, error) {
	if len(frame) < 3 || len(frame)%2 != 1 || frame[0] != kind {
		return nil, fmt.Errorf("invalid PCM frame")
	}
	pcm := make([]float32, (len(frame)-1)/2)
	for i := range pcm {
		pcm[i] = float32(int16(binary.LittleEndian.Uint16(frame[1+2*i:]))) / 32768
	}
	return pcm, nil
}
