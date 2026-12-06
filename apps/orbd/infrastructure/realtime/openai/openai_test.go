package openai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"orb.local/core/realtime"
)

func TestOpenSendsTheGASession(t *testing.T) {
	seen := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" || r.URL.Query().Get("model") != "gpt-realtime" {
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		_, message, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		decoded := map[string]any{}
		_ = json.Unmarshal(message, &decoded)
		seen <- decoded
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"session.updated"}`))
		<-r.Context().Done()
	}))
	defer server.Close()

	session, err := Provider{
		Endpoint: "ws" + strings.TrimPrefix(server.URL, "http"),
		Model:    "gpt-realtime", APIKey: "test-key",
	}.Open(t.Context(), realtime.Config{Instructions: "Be brief.", Voice: "marin"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.SendImage([]byte{0xff, 0xd8}); err == nil {
		t.Fatal("OpenAI Realtime accepted an image")
	}

	setup := (<-seen)["session"].(map[string]any)
	if setup["type"] != "realtime" {
		t.Fatalf("session = %#v", setup)
	}
	audio := setup["audio"].(map[string]any)
	input := audio["input"].(map[string]any)
	transcription := input["transcription"].(map[string]any)
	turn := input["turn_detection"].(map[string]any)
	output := audio["output"].(map[string]any)
	if transcription["model"] != "gpt-4o-mini-transcribe" || turn["interrupt_response"] != true || output["voice"] != "marin" {
		t.Fatalf("audio = %#v", audio)
	}
}
