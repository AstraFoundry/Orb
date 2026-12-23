package realtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"orb.local/core/task"
)

func TestSelectedLimitsAreRecheckedBeforeDispatch(t *testing.T) {
	turns := make(chan ToolTurn, 1)
	r := &Runtime{contextSelector: true, options: RuntimeOptions{OptionalTools: map[string]ToolHandler{
		"computer_step": {Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
			turn, _ := ToolTurnFrom(ctx)
			turns <- turn
			return nil, nil
		}},
	}}}
	for _, tc := range []struct {
		mode, op string
		allowed  bool
	}{
		{"", "observe", false}, {"unknown", "observe", false},
		{"conversation", "observe", false}, {"feedback", "observe", false},
		{"screen", "observe", false}, {"work", "observe", false},
		{"orb_page", "observe", false}, {"other", "observe", false},
		{"guide", "observe", true}, {"inspect", "observe", true},
		{"launch", "observe", false}, {"stop", "click", false},
		{"stop", "stop", true}, {"control", "observe", true},
	} {
		req := toolRequest{
			Event:      Event{Tool: "computer_step", SelectedMode: tc.mode, Arguments: `{"op":"` + tc.op + `"}`},
			scopeBound: true, origin: task.FromTyped, haveUserInput: true,
		}
		if _, err := r.executeTool(t.Context(), req); (err == nil) != tc.allowed {
			t.Fatalf("%+v: %v", tc, err)
		}
		if tc.allowed {
			got := readValue(t, turns)
			if got.GuidanceOnly != (tc.mode == "guide") || got.InspectionOnly != (tc.mode == "inspect") || got.MultiStep != (tc.mode == "control") {
				t.Fatalf("lost scope for %s", tc.mode)
			}
		}
	}
}

func TestManagedAnswerDuringClarificationPlayback(t *testing.T) {
	for _, tc := range []struct {
		text                     string
		waiting, drained, accept bool
	}{
		{"对。", true, false, true}, {"好的", true, true, true}, {"Okay.", true, false, true},
		{"Okay.", false, false, false}, {"对。", false, false, false}, {"", true, false, false},
	} {
		t.Run(tc.text, func(t *testing.T) {
			p := previewVoice{newVoice(), "cascade"}
			p.Session.classify = func(context.Context, string) bool {
				if tc.waiting {
					t.Error("binding lost during a question")
				}
				return true
			}
			r, err := OpenRuntime(t.Context(), p, Config{}, nil, RuntimeOptions{
				Arbitration: DefaultArbitrationPolicy(),
				OptionalTools: map[string]ToolHandler{
					AnnotateScreen: {Tool: Tool{Name: AnnotateScreen}, Run: func(context.Context, json.RawMessage) (any, error) {
						t.Error("an acknowledgement dispatched a tool")
						return nil, nil
					}},
				},
			})
			requireOK(t, err)
			defer r.Close()
			requireOK(t, r.SendText("Revise that destination."))
			s := p.Session
			s.events <- Event{Kind: ResponseStarted, ResponseID: "question"}
			s.events <- Event{Kind: ResponseAudio, ResponseID: "question", Audio: []byte{1, 2}}
			s.events <- Event{Kind: ResponseDone, ResponseID: "question", AwaitingClarification: tc.waiting}
			kind(t, r, ResponseDone)
			requireOK(t, r.PlaybackStarted("question"))
			s.events <- Event{Kind: SpeechStarted, TracksSustain: true}
			kind(t, r, PlaybackDuck)
			s.events <- Event{Kind: TranscriptPartial, Text: "好"}
			if tc.drained {
				requireOK(t, r.PlaybackCompleted("question"))
			}
			final, decision := PendingTranscript(tc.text, time.Now())
			s.events <- final
			if accepted := readValue(t, decision); accepted != tc.accept {
				t.Fatalf("waiting=%v accepted=%v", tc.waiting, accepted)
			}
			if tc.drained {
				kind(t, r, TranscriptFinal)
			} else if tc.accept {
				kind(t, r, PlaybackFlush)
			} else {
				kind(t, r, PlaybackUnduck)
			}
		})
	}
}

func TestInkBaseOnlyReachesLocalDrawingHandler(t *testing.T) {
	var got ToolTurn
	r := &Runtime{contextSelector: true, options: RuntimeOptions{OptionalTools: map[string]ToolHandler{
		AnnotateScreen: {Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
			got, _ = ToolTurnFrom(ctx)
			return nil, nil
		}},
	}}}
	req := toolRequest{
		Event:      Event{Tool: AnnotateScreen, SelectedMode: "ink", Arguments: `{"op":"ink"}`, InkBase: "private-layer"},
		scopeBound: true, origin: task.FromTyped, haveUserInput: true,
	}
	data, err := json.Marshal(req.Event)
	var external Event
	if err != nil || json.Unmarshal(data, &external) != nil || external.InkBase != "" {
		t.Fatal("local binding escaped through the event")
	}
	if _, err := r.executeTool(t.Context(), req); err != nil || got.InkBase != req.InkBase || got.ReplacePriorInk || got.PriorInk != "" {
		t.Fatal("addition lost its binding or gained replacement authority", err)
	}
	for _, op := range []string{"object", "text", "window", "clear", "ink"} {
		req.Arguments = `{"op":"` + op + `"}`
		if op == "ink" {
			req.PriorInk = "conflicting"
		}
		if _, err := r.executeTool(t.Context(), req); err == nil {
			t.Fatal("accepted conflicting operation", op)
		}
	}
}

func TestPrivateDrawingTransitionScope(t *testing.T) {
	var got ToolTurn
	r := &Runtime{contextSelector: true, options: RuntimeOptions{OptionalTools: map[string]ToolHandler{
		AnnotateScreen: {Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
			got, _ = ToolTurnFrom(ctx)
			return nil, nil
		}},
	}}}
	req := toolRequest{
		Event: Event{Tool: AnnotateScreen, SelectedMode: "ink", Arguments: `{"op":"ink"}`,
			PriorInk: "revised", RetireInk: "duplicate", TranslateInk: true},
		scopeBound: true, origin: task.FromTyped, haveUserInput: true,
	}
	data, err := json.Marshal(req.Event)
	var external Event
	if err != nil || json.Unmarshal(data, &external) != nil || external.PriorInk != "" || external.RetireInk != "" || external.TranslateInk {
		t.Fatal("local transition escaped through the event")
	}
	if _, err := r.executeTool(t.Context(), req); err != nil || got.RetireInk != req.RetireInk || !got.TranslateInk || !got.ReplacePriorInk || got.PriorInk != req.PriorInk {
		t.Fatal("lost private transition", err)
	}
	for _, mutate := range []func(*Event){
		func(e *Event) { e.InkPreview = true }, func(e *Event) { e.PriorInk = "" }, func(e *Event) { e.RetireInk = e.PriorInk },
		func(e *Event) { e.InkBase = "other" }, func(e *Event) { e.Arguments = `{"op":"clear"}` }, func(e *Event) { e.SelectedMode = "clear" },
	} {
		bad := req
		mutate(&bad.Event)
		if _, err := r.executeTool(t.Context(), bad); err == nil {
			t.Fatal("accepted conflicting private transition")
		}
	}
}
