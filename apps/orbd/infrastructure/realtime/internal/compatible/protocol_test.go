package compatible

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"orb.local/core/realtime"
)

func TestGACorrelatesResponsesAndNamespacesItemIDs(t *testing.T) {
	endpoint, incoming, write := serve(t)
	session, err := Open(t.Context(), Options{
		Endpoint: endpoint, GA: true,
		Setup: map[string]any{"type": "realtime", "instructions": "Be brief."},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	if got := readMessage(t, incoming); got["type"] != "session.update" {
		t.Fatalf("setup = %#v", got)
	}
	if err := session.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	created, _ := readMessage(t, incoming)["item"].(map[string]any)
	if id, _ := created["id"].(string); !strings.HasPrefix(id, "msg_") || len(id) > 32 {
		t.Fatalf("user item id = %q", id)
	}
	body, _ := readMessage(t, incoming)["response"].(map[string]any)
	metadata, _ := body["metadata"].(map[string]any)
	requestID, _ := metadata["orb_request_id"].(string)
	if requestID == "" {
		t.Fatalf("response metadata = %#v", body)
	}

	write(t, `{"type":"response.created","response":{"id":"resp_server","metadata":{"orb_request_id":"`+requestID+`"}}}`)
	write(t, `{"type":"response.output_audio.delta","response_id":"resp_server","delta":"AQI="}`)
	write(t, `{"type":"response.done","response":{"id":"resp_server","status":"completed","metadata":{"orb_request_id":"`+requestID+`"},"output":[{"type":"function_call","call_id":"call_1","name":"get_current_time","arguments":"{}"}]}}`)

	audio := waitKind(t, session, realtime.ResponseAudio)
	if audio.ResponseID == "" || len(audio.Audio) != 2 {
		t.Fatalf("audio = %+v len %d", audio, len(audio.Audio))
	}
	call := waitKind(t, session, realtime.ToolCall)
	if call.Tool != "get_current_time" || call.CallID != "call_1" {
		t.Fatalf("tool call = %+v", call)
	}
	done := waitKind(t, session, realtime.ResponseDone)
	if !done.AwaitingToolResponse || done.Interrupted {
		t.Fatalf("done = %+v", done)
	}
	if err := session.RespondTool(call.CallID, `{"time":"12:00"}`); err != nil {
		t.Fatal(err)
	}
	item, _ := readMessage(t, incoming)["item"].(map[string]any)
	if id, _ := item["id"].(string); !strings.HasPrefix(id, "fco_") || item["call_id"] != "call_1" {
		t.Fatalf("tool result = %#v", item)
	}
}

func serve(t *testing.T) (string, <-chan map[string]any, func(*testing.T, string)) {
	t.Helper()
	incoming := make(chan map[string]any, 16)
	ready := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		ready <- conn
		ctx := r.Context()
		for {
			_, message, err := conn.Read(ctx)
			if err != nil {
				return
			}
			decoded := map[string]any{}
			_ = json.Unmarshal(message, &decoded)
			incoming <- decoded
			if decoded["type"] == "session.update" {
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated"}`))
			}
		}
	}))
	t.Cleanup(server.Close)
	write := func(t *testing.T, payload string) {
		t.Helper()
		var conn *websocket.Conn
		select {
		case conn = <-ready:
			ready <- conn
		case <-time.After(3 * time.Second):
			t.Fatal("provider socket was not accepted")
		}
		if err := conn.Write(t.Context(), websocket.MessageText, []byte(payload)); err != nil {
			t.Fatal(err)
		}
	}
	return "ws" + strings.TrimPrefix(server.URL, "http"), incoming, write
}

func readMessage(t *testing.T, messages <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case msg := <-messages:
		return msg
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a provider message")
		return nil
	}
}

func waitKind(t *testing.T, session realtime.Session, kind realtime.EventKind) realtime.Event {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session closed")
			}
			if ev.Kind == kind {
				return ev
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", kind)
		}
	}
}
