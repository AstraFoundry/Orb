package perception

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/gateway"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

type screenFunc func(context.Context, CaptureOptions) ([]byte, error)

func (f screenFunc) Snapshot(ctx context.Context, opts CaptureOptions) ([]byte, error) {
	return f(ctx, opts)
}

type modelFunc func(context.Context, llm.Request) (<-chan llm.Delta, error)

func (f modelFunc) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	return f(ctx, req)
}

type temporaryError struct{}

func (temporaryError) Error() string   { return "stream disconnected" }
func (temporaryError) Temporary() bool { return true }

func TestLookRetriesSamePinnedSnapshot(t *testing.T) {
	captures, attempts := 0, 0
	v := Visual{
		Screen: screenFunc(func(_ context.Context, opts CaptureOptions) ([]byte, error) {
			captures++
			if opts.MaxHeight != 0 {
				t.Fatalf("on-demand capture used live resolution: %+v", opts)
			}
			return []byte("original"), nil
		}),
		Model: modelFunc(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
			attempts++
			if len(req.Tools) != 0 || string(req.Messages[1].Images[0]) != "original" {
				t.Fatalf("unexpected vision request: %+v", req)
			}
			if attempts == 1 {
				return nil, temporaryError{}
			}
			out := make(chan llm.Delta, 1)
			out <- llm.Delta{Text: "A calendar is visible.", Done: true}
			close(out)
			return out, nil
		}),
	}
	got, err := v.Look(t.Context(), "What is visible?")
	if err != nil || got != "A calendar is visible." || captures != 1 || attempts != 2 {
		t.Fatalf("got %q, %v, captures %d, attempts %d", got, err, captures, attempts)
	}
}

func TestLiveIsBoundedAndStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sent := 0
	err := runLive(ctx, screenFunc(func(_ context.Context, opts CaptureOptions) ([]byte, error) {
		if opts.MaxHeight != 720 {
			t.Fatalf("live resolution: %d", opts.MaxHeight)
		}
		return []byte{1}, nil
	}), func(_ []byte) error {
		sent++
		if sent == 2 {
			cancel()
		}
		return nil
	}, time.Millisecond)
	if !errors.Is(err, context.Canceled) || sent != 2 {
		t.Fatalf("live sent %d, error %v", sent, err)
	}
}

func TestContextBoundsAndVoiceAndAgentSources(t *testing.T) {
	var c Context
	now := time.Now()
	c.ObserveVoice(realtime.Event{Kind: realtime.TranscriptPartial, Text: "partial", At: now})
	c.ObserveVoice(realtime.Event{Kind: realtime.TranscriptFinal, Text: strings.Repeat("中", 501), At: now})
	c.ObserveAgent(gateway.Event{Kind: gateway.EvThought, Text: "internal", At: now})
	c.ObserveAgent(gateway.Event{Kind: gateway.EvTool, Agent: "codex", ToolState: "completed", ToolTitle: "Read file", At: now})
	items := c.Recent(now)
	if len(items) != 2 || len([]rune(items[0].Text)) != 500 || !strings.Contains(c.Render(now), "Read file") ||
		len(c.Recent(now.Add(6*time.Minute))) != 0 {
		t.Fatalf("unexpected context: %+v", items)
	}
}
