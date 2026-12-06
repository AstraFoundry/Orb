// Package protocol is the Orb Client Protocol between the always-on daemon
// (orbd) and its hosts (the MyGo app, later a cloud steward): JSON messages
// over a local WebSocket with token auth, binary frames for audio, and
// playback receipts back to the daemon. Shaped after qwen-audio-agent's
// Gateway Client Protocol and Qwen-Live-Harness's Host/daemon boundary.
package protocol

import "encoding/json"

// Version is the protocol version both sides must agree on.
const Version = 1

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

	// Host actions the daemon asks for.
	ActionRequest = "action.request" // daemon → host: {id, action: "screen.snapshot" | "mic.request" | "open"}
	ActionResult  = "action.result"  // host → daemon
)
