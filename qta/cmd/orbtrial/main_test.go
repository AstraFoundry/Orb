//go:build orbqta

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/gateway"
	"orb.local/core/realtime"
)

func TestLiveOptIn(t *testing.T) {
	t.Setenv("ORB_IT", "")
	t.Setenv("DEEPSEEK_API_KEY", "sentinel")
	if _, err := credential(context.Background()); err == nil {
		t.Fatal("ungated live run")
	}
}

func TestClientIsolation(t *testing.T) {
	t.Setenv("UNRELATED_ENV", "other")
	for _, id := range []string{"opencode", "claude", "codex", "qwen", "kimi"} {
		dir := t.TempDir()
		env, model, err := clientEnv(dir, id, "sentinel")
		if err != nil || !strings.Contains(model, "deepseek-flash") {
			t.Fatalf("%s route unavailable", id)
		}
		values := strings.Join(env, "\n")
		if strings.Contains(values, "UNRELATED_ENV") || strings.Count(values, "sentinel") != 1 {
			t.Fatalf("%s environment not isolated", id)
		}
		files, err := filepath.Glob(filepath.Join(dir, "*", "config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			values += string(b)
			if err != nil || strings.Contains(string(b), "sentinel") {
				t.Fatalf("%s invalid client config", id)
			}
		}
		if !strings.Contains(values, "https://api.deepseek.com") {
			t.Fatalf("%s missing DeepSeek endpoint", id)
		}
	}
	if env, _, err := clientEnv(t.TempDir(), "unknown", "sentinel"); err == nil || env != nil {
		t.Fatal("unknown route received a credential")
	}
}

func TestResampling(t *testing.T) {
	b := pcm16([]float32{2, 0, -2, 0, 0, 0, 1})
	if len(b) != 8 || int16(binary.LittleEndian.Uint16(b)) != 32767 || int16(binary.LittleEndian.Uint16(b[2:])) != -32767 || binary.LittleEndian.Uint32(b[4:]) != 0 {
		t.Fatal("expected two clipped samples and two silent samples")
	}
}

type stubPort struct{ gateway.Port }

func (stubPort) Submit(_ context.Context, work gateway.Work) (gateway.Outcome, error) {
	if work.Instruction == "" {
		return gateway.Outcome{}, errors.New("failed")
	}
	return gateway.Outcome{StopReason: work.Instruction}, nil
}

func TestWorkerEvidence(t *testing.T) {
	c := &countedPort{Port: stubPort{}, w: &worker{}}
	for _, stop := range []string{"", "cancelled", "end_turn"} {
		if _, err := c.Submit(context.Background(), gateway.Work{Instruction: stop}); (err != nil) != (stop == "") {
			t.Fatal("unexpected error status")
		}
	}
	if c.w.calls.Load() != 3 || c.w.ended.Load() != 1 {
		t.Fatal("incorrect count of successful turns")
	}
}

func TestDelivery(t *testing.T) {
	var tr trial
	tr.acceptDelivery(realtime.Event{Kind: realtime.ResponseText, Text: "other"})
	for _, interrupted := range []bool{true, false} {
		tr.acceptDelivery(realtime.Event{Kind: realtime.ResponseText, DeliveryID: "1", Text: "result"})
		tr.acceptDelivery(realtime.Event{Kind: realtime.ResponseDone, DeliveryID: "1", Interrupted: interrupted})
	}
	if len(tr.turns) != 1 || tr.turns[0].Text != "result" {
		t.Fatal("only the uninterrupted delivery should be visible")
	}
}
