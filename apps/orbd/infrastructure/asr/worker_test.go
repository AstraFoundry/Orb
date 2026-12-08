package asr

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("ORB_ASR_TEST_WORKER") == "1" {
		fakeWorker()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestWorkerSendsPromptAndSkipsQuiet(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "prompts")
	t.Setenv("ORB_ASR_TEST_WORKER", "1")
	t.Setenv("ORB_ASR_PROMPTS", logPath)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	eng, err := Start(ctx, exe, filepath.Join(t.TempDir(), "model.gguf"))
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	quiet := make([]float32, 1600)
	text, err := eng.Decode(ctx, quiet, "", []string{"Orb", "Feed"})
	if err != nil || text != "" {
		t.Fatalf("quiet %q %v", text, err)
	}
	loud := make([]float32, 1600)
	for i := range loud {
		loud[i] = 0.2
	}
	text, err = eng.Decode(ctx, loud, "earlier", []string{"Orb", "Feed"})
	if err != nil || text != "hello" {
		t.Fatalf("prompt %q %v", text, err)
	}
	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	// The first request carries the hotwords. That reply is the list itself,
	// so the echo guard asks again with an empty prompt.
	if string(logged) != "Orb Feed\n\n" {
		t.Fatalf("worker saw %q", logged)
	}
}

func fakeWorker() {
	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{
		"type": "ready", "protocol": 3,
		"model": map[string]any{"options": []map[string]any{{"name": "prompt", "type": "string", "steers": true}}},
	})
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<10), 4<<20)
	for in.Scan() {
		var req map[string]any
		if json.Unmarshal(in.Bytes(), &req) != nil {
			return
		}
		id, _ := req["id"].(string)
		switch req["type"] {
		case "transcribe":
			prompt, _ := req["prompt"].(string)
			if path := os.Getenv("ORB_ASR_PROMPTS"); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
				if err == nil {
					_, _ = f.WriteString(prompt + "\n")
					_ = f.Close()
				}
			}
			text := prompt
			if prompt == "" {
				text = "hello"
			}
			_ = out.Encode(message{Type: "end", ID: id, Text: text, Stop: "complete"})
		case "cancel":
			_ = out.Encode(message{Type: "cancelled", ID: id})
		}
	}
}
