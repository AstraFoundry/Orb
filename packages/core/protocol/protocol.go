// Package protocol is the Orb Client Protocol between the always-on daemon
// (orbd) and its hosts (the MyGo app, later a cloud steward): JSON messages
// over a local WebSocket with token auth, binary frames for audio, and
// playback receipts back to the daemon. Shaped after qwen-audio-agent's
// Gateway Client Protocol and Qwen-Live-Harness's Host/daemon boundary.
package protocol

import (
	"encoding/json"
	"time"
)

// Version is the protocol version both sides must agree on.
const Version = 1

// WindowPictureAge bounds both local reuse and delivery to a realtime provider.
const WindowPictureAge = 750 * time.Millisecond

// HostActionTimeout is how long both sides wait for one host action.
// Opening or requesting the microphone includes the system permission prompt.
func HostActionTimeout(name string) time.Duration {
	switch name {
	case ActionDiscardInk:
		return 2 * time.Second
	case ActionWarmWindow, ActionComputerFrame, ActionWindowPreview:
		return 1800 * time.Millisecond
	case actionMicStart, actionMicRequest:
		return 2 * time.Minute
	default:
		return 25 * time.Second
	}
}

// Envelope is one JSON message. Commands carry an ID and get a "result"
// with the same ID; events have no ID.
type Envelope struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// Message types.
const (
	// Handshake.
	Hello   = "hello"   // host → daemon: {version, token, client, capabilities}
	Welcome = "welcome" // daemon → host: {version, daemon, capabilities}

	// State.
	StateSnapshot = "state.snapshot" // daemon → host: full application.State
	StatePatch    = "state.patch"    // daemon → host: changed top-level fields
	Levels        = "levels"         // daemon → host: meters, ~30/s while voice is active

	// Commands (host → daemon), one per application.Orb method; result carries the return.
	Command = "command" // {method, args}
	Result  = "result"

	// Voice I/O. Binary frames: 1-byte kind + PCM16 mono little endian.
	AudioIn           = 0x01                 // host → daemon, 16 kHz, 20 ms
	AudioOut          = 0x02                 // daemon → host, at the provider's output rate
	PlaybackStarted   = "playback.started"   // host → daemon: {delivery_id|response_id}
	PlaybackCompleted = "playback.completed" // host → daemon
	PlaybackFlush     = "playback.flush"     // daemon → host: drop queued audio (barge-in)
	PlaybackGain      = "playback.gain"      // daemon → host: set speaker gain now (duck / unduck)

	// Host actions the daemon asks for.
	ActionRequest = "action.request" // daemon → host: {id, action: "screen.snapshot" | "mic.request" | "mic.start" | "open"}

	// Host actions that wait on the person at the Mac.
	actionMicStart   = "mic.start"
	actionMicRequest = "mic.request"
	ActionResult     = "action.result" // host → daemon
)
