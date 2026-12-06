package gemini

import (
	"testing"

	"orb.local/core/realtime"
)

func TestServerContentBecomesAudioAndToolCalls(t *testing.T) {
	session := &session{}
	events := session.receive([]byte(`{
		"serverContent": {
			"inputTranscription": {"text": "what time", "finished": true},
			"modelTurn": {"parts": [
				{"text": "hidden", "thought": true},
				{"inlineData": {"mimeType": "audio/pcm;rate=24000", "data": "AQI="}}
			]},
			"outputTranscription": {"text": "Noon."},
			"turnComplete": true
		}
	}`))
	if !has(events, realtime.TranscriptFinal) || !has(events, realtime.ResponseAudio) || !has(events, realtime.ResponseText) {
		t.Fatalf("events = %#v", kinds(events))
	}
	var done realtime.Event
	for _, ev := range events {
		if ev.Kind == realtime.ResponseDone {
			done = ev
		}
		if ev.Kind == realtime.ResponseText && ev.Text == "hidden" {
			t.Fatal("thought text was spoken")
		}
	}
	if done.Interrupted || done.ResponseID == "" {
		t.Fatalf("done = %+v", done)
	}

	follow := session.receive([]byte(`{"toolCall":{"functionCalls":[{"id":"call-1","name":"get_current_time","args":null}]}}`))
	var call realtime.Event
	for _, ev := range follow {
		if ev.Kind == realtime.ToolCall {
			call = ev
		}
	}
	if call.Arguments != "{}" || call.Tool != "get_current_time" {
		t.Fatalf("tool call = %+v", call)
	}
	var awaiting bool
	for _, ev := range follow {
		if ev.Kind == realtime.ResponseDone {
			awaiting = ev.AwaitingToolResponse
		}
	}
	if !awaiting {
		t.Fatal("tool response did not keep the turn open")
	}
}

func TestInterruptedContentClosesTheResponse(t *testing.T) {
	session := &session{active: "live", pending: ""}
	events := session.receive([]byte(`{"serverContent":{"interrupted":true,"turnComplete":true}}`))
	if !has(events, realtime.SpeechStarted) {
		t.Fatalf("events = %#v", kinds(events))
	}
	for _, ev := range events {
		if ev.Kind == realtime.ResponseDone && !ev.Interrupted {
			t.Fatal("interruption completed the response")
		}
	}
}

func has(events []realtime.Event, kind realtime.EventKind) bool {
	for _, ev := range events {
		if ev.Kind == kind {
			return true
		}
	}
	return false
}

func kinds(events []realtime.Event) []realtime.EventKind {
	out := make([]realtime.EventKind, len(events))
	for i := range events {
		out[i] = events[i].Kind
	}
	return out
}
