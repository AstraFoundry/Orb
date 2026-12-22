package cascade

import (
	"context"
	"os"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// End-to-end evaluation of the listener decision only. Synthetic speech
// transcripts and an isolated provider have no tools or on-screen data.
func TestLiveOverlapDecision(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires synthetic model inference")
	}
	s := &session{provider: &Provider{model: repairModel(t)}}
	for _, tc := range []struct {
		name, words string
		want        bool
	}{
		{"passive", "嗯嗯，我听着呢。", true},
		{"acknowledgement", "Uh-huh.", true},
		{"correction", "好的，不过你把名字听错了。", false},
		{"interrupt", "Okay, stop.", false},
		{"question", "对，哪个才是最后一个？", false},
		{"multilingual", "Attends, ce n'est pas terminé.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.ClassifyOverlap(t.Context(), tc.words); got != tc.want {
				t.Errorf("listener signal=%v", got)
			}
		})
	}
}

func TestOverlapNeedsOneBoundedDecision(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delta llm.Delta
		want  bool
	}{
		{"passive", llm.Delta{Done: true, Text: `{"listening":true}`}, true},
		{"ambiguous", llm.Delta{Done: true, Text: `{"listening":false,"listening":true}`}, false},
		{"tool", llm.Delta{Done: true, Text: `{"listening":true}`, ToolCalls: []llm.ToolCall{{Name: "computer_step"}}}, false},
		{"partial", llm.Delta{Text: `{"listening":true}`}, false},
		{"empty", llm.Delta{Done: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{{tc.delta}}}
			s := &session{provider: &Provider{model: m}}
			if got := s.ClassifyOverlap(t.Context(), "Okay."); got != tc.want {
				t.Fatalf("listener signal=%v", got)
			}
			calls := m.requests()
			if len(calls) != 1 || len(calls[0].Tools) != 0 || len(calls[0].Messages) != 2 || calls[0].WindowPreview != nil {
				t.Fatal("unexpected overlap context")
			}
		})
	}
	m := &scriptModel{}
	s := &session{provider: &Provider{model: m}}
	s.continuation.task = desktopReference{Request: "Look up the schedule", Question: "Which timetable?", until: time.Now().Add(time.Minute)}
	if s.ClassifyOverlap(t.Context(), "对。") || len(m.requests()) != 0 {
		t.Fatal("classified an answer as a listener signal")
	}
}

type blockingListenerModel struct {
	*scriptModel
	started, cancelled chan struct{}
}

func (m *blockingListenerModel) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) != 0 || req.MaxTokens != 32 {
		return m.scriptModel.Stream(ctx, req)
	}
	close(m.started)
	out := make(chan llm.Delta)
	go func() {
		<-ctx.Done()
		close(m.cancelled)
		close(out)
	}()
	return out, nil
}

func TestTypedReplacementCancelsListenerDecision(t *testing.T) {
	m := &blockingListenerModel{
		scriptModel: &scriptModel{script: [][]llm.Delta{{{Text: "Hello.", Done: true}}, {{Text: "Goodbye.", Done: true}}}},
		started:     make(chan struct{}), cancelled: make(chan struct{}),
	}
	ear := &fakeEar{}
	s := openCascade(t, m, ear, holdSpeech{})
	if err := s.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, s, realtime.ResponseAudio)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "maybe"}
	select {
	case <-m.started:
	case <-time.After(time.Second):
		t.Fatal("listener classification never started")
	}
	if err := s.SendText("new turn"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.cancelled:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("typed replacement left the pending listener decision running")
	}
	waitEvent(t, s, realtime.ResponseAudio)
	// Crossing a later speech onset verifies the previous final was retired.
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	waitEvent(t, s, realtime.SpeechStarted)
	requests := m.requests()
	if len(requests) != 2 || requests[1].Messages[len(requests[1].Messages)-1].Content != "new turn" {
		t.Fatal("stale speech replaced the typed turn")
	}
}

// Exercise runtime ownership and actual model generation with a synthetic
// recognizer and playback receipts. No microphone or desktop is connected.
func TestLiveOverlapPlayback(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires synthetic model inference")
	}
	ear := &fakeEar{}
	p := NewCustom(repairModel(t), ear, fakeSpeech{})
	defer p.Close()
	r, err := realtime.OpenRuntime(t.Context(), p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	next := func(kind realtime.EventKind) realtime.Event {
		t.Helper()
		deadline := time.After(30 * time.Second)
		for {
			select {
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.Error || ev.Kind == realtime.ToolCall {
					t.Fatalf("unexpected event %v while waiting for %v", ev.Kind, kind)
				}
				if ev.Kind == kind {
					return ev
				}
				if ev.Kind == realtime.PlaybackFlush || ev.Kind == realtime.PlaybackUnduck {
					t.Fatalf("got %v while waiting for %v", ev.Kind, kind)
				}
			case <-deadline:
				t.Fatalf("no %v", kind)
			}
		}
	}
	if err := r.SendText("Briefly explain why the sky looks blue."); err != nil {
		t.Fatal(err)
	}
	id := next(realtime.ResponseAudio).ResponseID
	if err := r.PlaybackStarted(id); err != nil {
		t.Fatal(err)
	}
	next(realtime.ResponseDone)
	stream := ear.latest()
	overlap := func(text string) {
		stream.events <- application.HearingEvent{Kind: application.SpeechStarted, TracksSustain: true}
		next(realtime.PlaybackDuck)
		stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: text}
	}
	overlap("Uh-huh.")
	if next(realtime.PlaybackUnduck).ResponseID != id {
		t.Fatal("the listener response displaced playback")
	}
	overlap("Okay, stop. Explain sunset instead.")
	if next(realtime.PlaybackFlush).ResponseID != id {
		t.Fatal("the correction did not interrupt the original playback")
	}
	replacement := next(realtime.ResponseAudio).ResponseID
	if replacement == "" || replacement == id || next(realtime.ResponseDone).Interrupted {
		t.Fatal("the correction did not get a completed response")
	}
	if err := r.PlaybackStarted(replacement); err != nil {
		t.Fatal(err)
	}
	if err := r.PlaybackCompleted(replacement); err != nil {
		t.Fatal(err)
	}
}
