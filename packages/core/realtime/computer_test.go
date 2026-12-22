package realtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/inputgate"
	"orb.local/core/task"
)

func TestSpokenInterruptionCancelsComputerReview(t *testing.T) {
	voice := newVoice()
	started := make(chan ToolTurn, 1)
	stopped := make(chan struct{})
	const name = "computer_step"
	tool := ToolHandler{Tool: Tool{Name: name}, Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
		turn, _ := ToolTurnFrom(ctx)
		started <- turn
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	r := openTest(t, voice, nil, RuntimeOptions{OptionalTools: map[string]ToolHandler{name: tool}})
	s := voice.Session
	s.events <- Event{Kind: SpeechStarted}
	s.events <- Event{Kind: TranscriptFinal, Text: "Click the button"}
	s.events <- Event{Kind: SpeechStopped}
	s.events <- Event{Kind: ResponseStarted, ResponseID: "one"}
	s.events <- Event{Kind: ToolCall, ResponseID: "one", CallID: "review", Tool: name, Arguments: `{"mode":"control","request":"Click the button","keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"click"}}`}
	select {
	case turn := <-started:
		if !turn.User {
			t.Fatal("lost spoken origin")
		}
	case <-time.After(time.Second):
		t.Fatal("no review")
	}
	requireOK(t, r.SendAudio([]byte{0, 0}))
	select {
	case <-s.sounds:
	case <-time.After(time.Second):
		t.Fatal("mic stalled during review")
	}
	s.events <- Event{Kind: SpeechStarted}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("speech did not cancel review")
	}
}

func TestApprovalDuringSpeechHold(t *testing.T) {
	for _, text := range []string{"okay", "stop that"} {
		t.Run(text, func(t *testing.T) {
			voice := newVoice()
			voice.Session.classify = func(context.Context, string) bool {
				t.Error("classified speech during a pending approval")
				return true
			}
			ready := make(chan struct{})
			approve := make(chan struct{})
			type decision struct {
				again bool
				err   error
			}
			result := make(chan decision, 1)
			tool := ToolHandler{Tool: Tool{Name: "computer_step"}, Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
				close(ready)
				select {
				case <-approve:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				again, err := inputgate.BeforeDispatch(ctx)
				result <- decision{again, err}
				return nil, err
			}}
			r := openTest(t, voice, nil, RuntimeOptions{Arbitration: ArbitrationPolicy{MinBargeInDuration: 3 * time.Second, BackchannelGuard: true}, OptionalTools: map[string]ToolHandler{"computer_step": tool}})
			requireOK(t, r.SendText("click"))
			s := voice.Session
			s.events <- Event{Kind: ResponseStarted, ResponseID: "step"}
			s.events <- Event{Kind: ResponseAudio, ResponseID: "step", Audio: []byte{1, 2}}
			kind(t, r, ResponseAudio)
			requireOK(t, r.PlaybackStarted("step"))
			s.events <- Event{Kind: ToolCall, Tool: "computer_step", ResponseID: "step", CallID: "id", Arguments: `{"mode":"control","request":"click","keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"click"}}`}
			readValue(t, ready)
			s.events <- Event{Kind: SpeechStarted}
			kind(t, r, PlaybackDuck)
			close(approve)
			noValue(t, result)
			requireOK(t, r.SendAudio([]byte{0, 0}))
			readValue(t, s.sounds)
			final, accept := PendingTranscript(text, time.Now())
			s.events <- final
			if !readValue(t, accept) {
				t.Fatal("pending approval suppressed the new input")
			}
			got := readValue(t, result)
			// A word alone cannot release input while a review is open.
			if got.err != context.Canceled {
				t.Fatalf("redirect left old review valid: %+v", got)
			}
		})
	}
}

func TestSelectedControlIgnoresVocabularyInNames(t *testing.T) {
	turns := make(chan ToolTurn, 1)
	provider := previewVoice{newVoice(), "cascade"}
	runtime, err := OpenRuntime(t.Context(), provider, Config{TextOnly: true}, nil, RuntimeOptions{
		OptionalTools: map[string]ToolHandler{"computer_step": {Tool: Tool{Name: "computer_step"}, Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
			turn, _ := ToolTurnFrom(ctx)
			turns <- turn
			return true, nil
		}}},
	})
	requireOK(t, err)
	defer runtime.Close()
	for _, text := range []string{
		"Highlight.js", "What If?", "No, the overlay sketch.", "Where is the legend?",
		"在 Safari 搜索「保存」的英文", "在 Safari 搜索「保管」的英文",
		"Search for Save the Children in this browser.", "Search for Help the Children in this browser.",
		"不对，搜 Save the Children", "不对，搜 Help the Children", "在 Safari 搜索「不要画圈」", "在 Safari 搜索「怎么画圈」",
		"在当前窗口搜索「什么是 OAuth」", "在当前窗口搜索 OAuth", "搜索「只用键盘」", "搜索「不用键盘」",
		"搜索「不要点击」", "搜索「点击」", "Search for Save the Children", "Search for Help the Children",
		"Find a document called 'Take a screenshot'.", "搜索「录制当前窗口」", "Search for 'do not delegate'", "搜索「不要查」",
	} {
		requireOK(t, runtime.SendText(text))
		s := provider.Session
		s.events <- Event{Kind: ResponseStarted, ResponseID: text}
		s.events <- Event{Kind: ToolCall, ResponseID: text, CallID: text, SelectedMode: "control", Tool: "computer_step", Arguments: `{"op":"observe"}`}
		if got := readValue(t, s.reply); got != "true" {
			t.Fatalf("unexpected rejection %q: %s", text, got)
		}
		got := readValue(t, turns)
		if got.InspectionOnly || got.GuidanceOnly || got.OverlayOnly || got.ReplacePriorInk || got.KeyboardOnly || got.SaveRequested || got.Capture != (CaptureRequest{}) || !got.MultiStep || !got.MatchesUserText(text) {
			t.Fatalf("runtime reclassified %q", text)
		}
		s.events <- Event{Kind: ResponseDone, ResponseID: text}
		kind(t, runtime, ResponseDone)
	}
}

func TestDesktopConstraintsBoundToCurrentRequest(t *testing.T) {
	var got ToolTurn
	r := &Runtime{contextSelector: true, options: RuntimeOptions{OptionalTools: map[string]ToolHandler{"computer_step": {Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
		got, _ = ToolTurnFrom(ctx)
		return nil, nil
	}}}}}
	for _, tc := range []struct {
		text   string
		limits DesktopConstraints
		ok     bool
	}{
		{"Do not click. Only point.", DesktopConstraints{GuidanceOnly: true}, true},
		{"请只用键盘翻页。", DesktopConstraints{KeyboardOnly: true}, true},
		{"Read this window.", DesktopConstraints{InspectionOnly: true}, true},
		{"Take a screenshot.", DesktopConstraints{Snapshot: "Take a screenshot"}, true},
		{"录制当前窗口", DesktopConstraints{Recording: "录制当前窗口"}, true},
		{"Sauvegarde ce fichier.", DesktopConstraints{Save: "Sauvegarde ce fichier"}, true},
		{"改完后保存并截个图", DesktopConstraints{Save: "保存", Snapshot: "截个图"}, true},
		{"Keep working.", DesktopConstraints{Snapshot: "Take a screenshot"}, false},
		{"Keep working.", DesktopConstraints{Recording: "录制当前窗口"}, false},
		{"Continue.", DesktopConstraints{Save: "保存"}, false},
		{"Save this file", DesktopConstraints{Save: " "}, false},
		{"Save this file", DesktopConstraints{InspectionOnly: true, Save: "Save"}, false},
		{"Take a screenshot", DesktopConstraints{KeyboardOnly: true, Snapshot: "Take a screenshot"}, false},
		{"Record it", DesktopConstraints{GuidanceOnly: true, Recording: "Record it"}, false},
		{strings.Repeat("a", 257), DesktopConstraints{Save: strings.Repeat("a", 257)}, false},
	} {
		got = ToolTurn{}
		call := toolRequest{Event: Event{SelectedMode: "control", Constraints: tc.limits, Tool: "computer_step", Arguments: `{"op":"observe"}`}, scopeBound: true, origin: task.FromTyped, haveUserInput: true, currentWords: tc.text}
		_, err := r.executeTool(t.Context(), call)
		if tc.ok != (err == nil) || got.User != tc.ok {
			t.Fatalf("constraints on %q: %v", tc.text, err)
		}
		if tc.ok && (got.SaveRequested != (tc.limits.Save != "") || got.Capture.Matches("record") != (tc.limits.Recording != "") ||
			got.Capture.Matches("snapshot") != (tc.limits.Snapshot != "") || !got.Capture.Matches("observe") ||
			got.KeyboardOnly != tc.limits.KeyboardOnly || got.GuidanceOnly != tc.limits.GuidanceOnly || got.InspectionOnly != tc.limits.InspectionOnly) {
			t.Fatalf("lost scope for %q", tc.text)
		}
	}
}

func TestDesktopConstraintsArePrivate(t *testing.T) {
	b, err := json.Marshal(Event{Constraints: DesktopConstraints{Save: "private-quote"}, ExpectedSurface: 471123, Observation: &DesktopObservation{}})
	if err != nil || strings.Contains(string(b), "private-quote") || strings.Contains(string(b), "471123") || strings.Contains(string(b), "Observation") {
		t.Fatal("leaked scope")
	}
	var ev Event
	if json.Unmarshal([]byte(`{"SelectedMode":"control","Constraints":{"save":"forged"},"ExpectedSurface":471123,"Observation":{}}`), &ev) != nil || !ev.Constraints.Empty() || ev.SelectedMode != "" || ev.ExpectedSurface != 0 || ev.Observation != nil {
		t.Fatal("accepted provider authority")
	}
}

func TestSelectedScopeCannotWidenWithinTurn(t *testing.T) {
	provider := previewVoice{newVoice(), "cascade"}
	turns := make(chan ToolTurn, 8)
	r, err := OpenRuntime(t.Context(), provider, Config{TextOnly: true}, nil, RuntimeOptions{
		OptionalTools: map[string]ToolHandler{"computer_step": {Tool: Tool{Name: "computer_step"}, Run: func(ctx context.Context, _ json.RawMessage) (any, error) {
			turn, _ := ToolTurnFrom(ctx)
			turns <- turn
			return true, nil
		}}},
	})
	requireOK(t, err)
	defer r.Close()
	s := provider.Session
	requireOK(t, r.SendText("Use only the keyboard. Search for Save the Children."))
	s.events <- Event{Kind: ResponseStarted, ResponseID: "first"}
	key := DesktopConstraints{KeyboardOnly: true}
	for _, tc := range []struct {
		id, mode, app, launch string
		limits                DesktopConstraints
		ok                    bool
	}{
		{"prime", "control", "", "", key, true},
		{"bound", "control", "front", "", key, true},
		{"dropped", "control", "", "", key, false},
		{"changed", "control", "other", "", key, false},
		{"switch", "control", "front", "new app", key, false},
		{"unrestricted", "control", "front", "", DesktopConstraints{}, false},
		{"save", "control", "front", "", DesktopConstraints{KeyboardOnly: true, Save: "Save"}, false},
		{"rerouted", "inspect", "front", "", key, false},
		{"same", "control", "front", "", key, true},
	} {
		s.events <- Event{Kind: ToolCall, ResponseID: "first", CallID: tc.id, Tool: "computer_step", SelectedMode: tc.mode, ExpectedApp: tc.app, RequestedApp: tc.launch, Constraints: tc.limits, Arguments: `{"op":"observe"}`}
		if got := readValue(t, s.reply); (got == "true") != tc.ok || (len(turns) != 0) != tc.ok {
			t.Fatalf("scope %s dispatch = %s", tc.id, got)
		}
		if tc.ok {
			if got := readValue(t, turns); !got.KeyboardOnly || got.SaveRequested || got.ExpectedApp != tc.app {
				t.Fatalf("scope %s changed", tc.id)
			}
		}
	}
	s.events <- Event{Kind: ResponseDone, ResponseID: "first"}
	kind(t, r, ResponseDone)
	requireOK(t, r.SendText("Save the current document."))
	s.events <- Event{Kind: ResponseStarted, ResponseID: "second"}
	s.events <- Event{Kind: ToolCall, ResponseID: "second", CallID: "fresh", Tool: "computer_step", SelectedMode: "control", Constraints: DesktopConstraints{Save: "Save the current document"}, Arguments: `{"op":"observe"}`}
	if got := readValue(t, s.reply); got != "true" {
		t.Fatal(got)
	}
	if got := readValue(t, turns); !got.SaveRequested || got.KeyboardOnly || got.ExpectedApp != "" {
		t.Fatal("scope leaked between user turns")
	}
}
