package brain

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/keychain"
)

func TestLiveDeepSeek(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to call DeepSeek")
	}
	c := New(Config{
		Provider: application.BrainDeepSeek,
		Secrets:  &keychain.Store{},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	warmStart := time.Now()
	if err := c.Warm(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("warm=%s", time.Since(warmStart))

	start := time.Now()
	ch, err := c.Stream(ctx, []application.ChatMessage{{
		Role:    "user",
		Content: "Say hello in exactly five words.",
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	var first time.Duration
	for d := range ch {
		if d.Err != nil {
			t.Fatal(d.Err)
		}
		if d.Text != "" && first == 0 {
			first = time.Since(start)
		}
		text.WriteString(d.Text)
	}
	t.Logf("ttft=%s text=%q", first, text.String())
	if first == 0 || text.Len() == 0 {
		t.Fatal("no content token")
	}

	c.toolChoice = "echo"
	toolStart := time.Now()
	ch, err = c.Stream(ctx, []application.ChatMessage{{
		Role:    "user",
		Content: "Call echo.",
	}}, []application.ToolSpec{{
		Name:        "echo",
		Description: "Echo text back to the caller.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text": map[string]any{"type": "string"},
			},
			"required": []any{"text"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var calls []application.ToolCall
	var spoken strings.Builder
	for d := range ch {
		if d.Err != nil {
			t.Fatal(d.Err)
		}
		if len(d.ToolCalls) > 0 && len(calls) == 0 {
			t.Logf("tool_ttft=%s", time.Since(toolStart))
		}
		calls = append(calls, d.ToolCalls...)
		spoken.WriteString(d.Text)
	}
	if len(calls) != 1 || calls[0].Name != "echo" {
		t.Fatalf("calls=%#v text=%q", calls, spoken.String())
	}
	if !json.Valid([]byte(calls[0].Arguments)) {
		t.Fatalf("arguments = %s", calls[0].Arguments)
	}
	t.Logf("tool=%s args=%s", calls[0].Name, calls[0].Arguments)
}
