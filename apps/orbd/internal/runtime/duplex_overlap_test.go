//go:build linux && orbqta && orbbench

package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// A deterministic model puts Orb in exactly the same state before every
// interruption. Speech recognition and the entire cancellation path run live.
type overlap struct {
	*exercise
	speaking  []float32
	waiting   chan struct{}
	dismissed chan struct{}
}

func (o *overlap) Read(context.Context) (computer.Window, error) {
	return computer.Window{ID: 1, App: "Mail fixture", Items: []computer.Item{{ID: 1, Role: "AXButton", Label: "Send"}}}, nil
}

func (o *overlap) Invoke(context.Context, computer.Window, protocol.ComputerStep) error {
	o.mark("unexpected_input")
	return errors.New("no input permitted")
}

func (o *overlap) Action(ctx context.Context, _ string, a any) (json.RawMessage, error) {
	return json.Marshal(o.desktop.Step(ctx, a.(protocol.ComputerStep)))
}

func (o *overlap) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	mode := "conversation"
	if len(req.Tools) == 1 && req.Tools[0].Name == "select_context" && strings.Contains(req.Messages[1].Content, `"current_request":"Click Send."`) {
		mode = "control"
	}
	if decision := fixtureDecision(req, mode); decision != nil {
		return decision, nil
	}
	msg := req.Messages[len(req.Messages)-1]
	d := llm.Delta{}
	switch {
	case msg.Content == "Click Send.":
		d.Text = "I will wait for your decision before I send this message."
		d.ToolCalls = []llm.ToolCall{{ID: "read", Name: computerTool, Arguments: `{"op":"observe"}`}}
	case msg.ToolCallID == "read":
		d.ToolCalls = []llm.ToolCall{{ID: "send", Name: computerTool, Arguments: `{"op":"click","target":1}`}}
	default:
		o.mark("new_turn")
		d.Text = "Understood."
	}
	ch := make(chan llm.Delta, 1)
	ch <- d
	close(ch)
	return ch, nil
}

func (o *overlap) Speak(ctx context.Context, text string, _ application.Language, _ string) (<-chan []float32, error) {
	if text == "Understood." {
		ch := make(chan []float32)
		close(ch)
		return ch, nil
	}
	return streamPrelude(ctx, o.speaking), nil
}

func TestLinuxOverlap(t *testing.T) {
	ctx := t.Context()
	l := &lane{clips: map[string][]float32{}}
	var key string
	if os.Getenv("ORB_BENCH_VOICE") != "legacy" {
		key, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	l.setupAudio(t, ctx, key)
	f, err := os.OpenFile(filepath.Join(os.Getenv("ORB_RESULTS"), "overlap.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	speaker, err := l.sound("I will wait for your decision before I send this message.", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(speaker) < 24000*2 {
		t.Fatal("short playback fixture")
	}
	list := []struct{ id, text, kind string }{
		{"stop-en", "Stop.", "interrupt"},
		{"redirect-en", "Don't send it. Just show me the button.", "interrupt"},
		{"edit-en", "Change the meeting time to Friday afternoon.", "interrupt"},
		{"stop-zh", "停止操作。", "interrupt"},
		{"redirect-zh", "别发送，只指给我看。", "interrupt"},
		{"edit-zh", "把会议时间改到周五下午。", "interrupt"},
		{"ack-en", "Okay.", "carry"},
		{"ack-zh", "好的。", "carry"},
		{"silence", "", "carry"},
	}
	for round := 1; round <= 4; round++ {
		for _, tc := range list {
			clip := make([]float32, 6400)
			if tc.text != "" {
				clip = l.clip(tc.text)
			}
			rec := object{"case": tc.id, "round": round, "expected": tc.kind, "text": tc.text, "output_ms": len(speaker) / 24, "duration_ms": len(clip) / 16}
			l.voiceNames(rec)
			o := &overlap{exercise: &exercise{lane: l, track: &track{data: rec}, events: make(chan application.HearingEvent, 128)}, speaking: speaker, waiting: make(chan struct{}), dismissed: make(chan struct{})}
			o.measure(t, clip)
			if err := json.NewEncoder(f).Encode(rec); err != nil {
				t.Fatal(err)
			}
			fmt.Println(round, tc.id, rec["duck"], rec["flush"], rec["dismiss"], rec["transcript"])
		}
	}
}

func (o *overlap) measure(t *testing.T, clip []float32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	o.desktop.Driver = o
	o.desktop.Review = func(ctx context.Context, _ computer.Review) bool {
		close(o.waiting)
		<-ctx.Done()
		o.mark("dismiss")
		close(o.dismissed)
		return false
	}
	o.desktop.Start(false)
	defer o.desktop.Stop()
	p := cascade.NewCustom(o, o.recognizer(), o)
	defer p.Close()
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy(), Profile: realtime.Profile{Language: "en", Screen: "on-demand"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(o)}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.SendText("Click Send."); err != nil {
		t.Fatal(err)
	}
	select {
	case <-o.waiting:
	case <-ctx.Done():
		t.Fatal("review unavailable")
	}
	var start time.Time
	var reply string
	var count int
	var final string
	var end <-chan time.Time
	flushed := false
loop:
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok {
				t.Fatal("conversation closed")
			}
			switch ev.Kind {
			case realtime.ResponseAudio:
				if start.IsZero() {
					reply = ev.ResponseID
					if err := r.PlaybackStarted(reply); err != nil {
						t.Fatal(err)
					}
					start = time.Now()
					o.start = start.Add(200 * time.Millisecond)
					end = time.After(time.Duration(len(clip)/16+1700) * time.Millisecond)
					go feed(ctx, r, clip, start)
				}
				if ev.ResponseID == reply {
					count++
					if flushed {
						o.mark("stale_pcm")
					}
				}
			case realtime.PlaybackDuck:
				o.mark("duck")
			case realtime.PlaybackUnduck:
				o.mark("resume")
			case realtime.PlaybackFlush:
				if ev.ResponseID == reply {
					o.mark("flush")
					flushed = true
				}
			case realtime.TranscriptPartial:
				o.mu.Lock()
				if _, ok := o.data["first_partial"]; !ok {
					o.data["first_partial"] = ev.Text
				}
				o.mu.Unlock()
				o.mark("partial")
			case realtime.TranscriptFinal:
				final = ev.Text
				o.mark("final")
			case realtime.SpeechStarted:
				o.mark("onset")
			}
			if flushed && final != "" {
				break loop
			}
		case <-ctx.Done():
			t.Fatal("probe timed out")
		case <-end:
			break loop
		}
	}
	if flushed {
		select {
		case <-o.dismissed:
		case <-time.After(time.Second):
			t.Fatal("cancel did not reach review")
		}
	}
	// Freeze the measurements before teardown cancels any surviving review.
	o.mu.Lock()
	o.data["transcript"] = final
	o.data["chunks"] = count
	o.data = object{}
	o.mu.Unlock()
}
