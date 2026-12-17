package realtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"orb.local/core/inputgate"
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
	s.events <- Event{Kind: ToolCall, ResponseID: "one", CallID: "review", Tool: name, Arguments: "{}"}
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
			s.events <- Event{Kind: ToolCall, Tool: "computer_step", ResponseID: "step", CallID: "id", Arguments: "{}"}
			readValue(t, ready)
			s.events <- Event{Kind: SpeechStarted}
			kind(t, r, PlaybackDuck)
			close(approve)
			noValue(t, result)
			requireOK(t, r.SendAudio([]byte{0, 0}))
			readValue(t, s.sounds)
			s.events <- Event{Kind: TranscriptFinal, Text: text}
			s.events <- Event{Kind: SpeechStopped}
			got := readValue(t, result)
			if text == "okay" {
				if got.err != nil || !got.again {
					t.Fatalf("missing revalidation after acknowledgement: %+v", got)
				}
			} else if got.err != context.Canceled {
				t.Fatalf("redirect left old review valid: %+v", got)
			}
		})
	}
}

func TestGuidanceIsLimitedToTheCurrentUserRequest(t *testing.T) {
	for _, test := range []struct {
		text    string
		limited bool
	}{
		{"Just point to it.", true},
		{"Show the options. Don't click anything.", true},
		{"Add a freehand outline.", true},
		{"Draw a line on the overlay.", true},
		{"请手绘一条曲线。", true},
		{"Open the freehand editor.", false},
		{"Highlight the affected paragraph.", true},
		{"Highlight the button and click it.", false},
		{"请高亮那一段文字。", true},
		{"高亮，然后打开窗口。", false},
		{"Please show me the toolbar.", true},
		{"Where is the legend?", true},
		{"Show me how to insert a sheet.", false},
		{"Show me the dialog and move it.", false},
		{"图例在哪里？", true},
		{"先点击编辑，然后告诉我格式在哪。", false},
		{"No, don't click. Only circle it.", true},
		{"不要点击，帮我指出来。", true},
		{"只需要圈出按钮。", true},
		{"Don't click Cancel, choose Apply.", false},
		{"Click the highlighted control.", false},
		{"打开菜单，然后标出按钮。", false},
	} {
		if GuidanceOnly(test.text) != test.limited {
			t.Fatalf("unexpected restriction for %q", test.text)
		}
	}
	c := &conversation{Runtime: &Runtime{}}
	c.beginInput("")
	c.addUserText("Only point to it.")
	if !c.guidanceOnly {
		t.Fatal("missing limit")
	}
	c.beginInput("")
	c.addUserText("Now click it.")
	if c.guidanceOnly {
		t.Fatal("inherited an old limit")
	}
}

func TestCorrectionPrefixDoesNotCreateAnExtraStep(t *testing.T) {
	for _, tc := range []struct {
		text           string
		multi, limited bool
	}{
		{"No, just point to the toolbar.", false, true},
		{"Actually, show me the grid.", false, true},
		{"不对，只圈出这个按钮。", false, true},
		{"Sorry, point to it and then explain.", true, false},
		{"不对，先标出按钮，然后点一下。", true, false},
		{"No, just circle it and explain why.", true, true},
		{"No clicks. Mark the tab.", true, true},
		{"Don't take a screenshot. Just point to the new tab button.", false, true},
		{"Never change the file, only mark the icon.", false, true},
		{"Do not edit and do not save. Just point to the icon.", true, true},
		{"Don't type. Just point to the field and explain.", true, true},
		{"不要录屏，只圈出菜单。", false, true},
		{"不要操作，只指出按钮，然后解释。", true, true},
		{"No, switch windows.", false, false},
	} {
		c := &conversation{Runtime: &Runtime{}}
		c.beginInput("")
		c.addUserText(tc.text)
		if c.multiStep != tc.multi || c.guidanceOnly != tc.limited {
			t.Errorf("%q multi=%v guidance=%v", tc.text, c.multiStep, c.guidanceOnly)
		}
	}
}

func TestCaptureRequestExpiresAndDoesNotCrossModes(t *testing.T) {
	c := &conversation{Runtime: &Runtime{}}
	for _, tc := range []struct {
		text        string
		still, clip bool
	}{
		{"Take a screenshot of the front window.", true, false},
		{"Now confirm the change.", false, false},
		{"Record the current window.", false, true},
		{"How do I record the screen?", false, false},
		{"Don't take a screenshot.", false, false},
		{"请帮我截个图。", true, false},
		{"不要录屏，指一下就好。", false, false},
		{"录制当前窗口", false, true},
		{"Open the record and check the screenshot.", false, false},
	} {
		c.beginInput("")
		if c.capture.Matches("snapshot") || c.capture.Matches("record") {
			t.Fatal("old turn leaked")
		}
		c.addUserText(tc.text)
		if c.capture.Matches("snapshot") != tc.still || c.capture.Matches("record") != tc.clip || !c.capture.Matches("observe") {
			t.Error(tc.text)
		}
	}
}

func TestKeyLimitBelongsToCurrentTurn(t *testing.T) {
	for _, text := range []string{"Only press Control Left twice, no clicking.", "Please use the keyboard only.", "请只用键盘翻页。", "仅按下右键。"} {
		c := &conversation{Runtime: &Runtime{}}
		c.beginInput("")
		c.addUserText(text)
		c.addUserText("Continue.")
		if !c.keyboardOnly || c.guidanceOnly {
			t.Fatal(text)
		}
		c.beginInput("")
		c.addUserText("Click the menu.")
		if c.keyboardOnly {
			t.Fatal("keyboard limit persisted")
		}
	}
	if !GuidanceOnly("No clicking. Show me the icon.") || KeyboardOnly("Press the button and click next.") {
		t.Fatal("wrong interaction mode")
	}
}

func TestExplicitSwitchRequest(t *testing.T) {
	for _, tc := range []struct{ prompt, label, want string }{
		{"Turn on Highlight current line.", "Highlight Current Line", "on"},
		{"Actually, turn highlight current line off!", "Highlight Current Line", "off"},
		{"不对，请开启高亮当前行。", "高亮当前行", "on"},
		{"Please disable audio", "Audio", "off"},
		{"Please turn on Sound and then click Save.", "Sound", ""},
		{"Turn off sound but keep Notifications on.", "Sound", ""},
		{"Do not enable Sound.", "Sound", ""},
		{"Turn on Sound", "Sound effects", ""},
		{"Is audio on?", "Audio", ""},
	} {
		if got := RequestedSwitch(tc.prompt, tc.label); got != tc.want || got != "" && GuidanceOnly(tc.prompt) {
			t.Errorf("%q got %q guidance=%v", tc.prompt, got, GuidanceOnly(tc.prompt))
		}
	}
	for _, prompt := range []string{"Just highlight Enable.", "Only show me how to turn on Highlight.", "Turn on Highlight. Do not click."} {
		if !GuidanceOnly(prompt) {
			t.Errorf("lost instruction: %q", prompt)
		}
	}
}

func TestSaveIntentIsScopedToUserText(t *testing.T) {
	c := &conversation{Runtime: &Runtime{}}
	c.beginInput("")
	c.addUserText("Save this note.")
	if !c.saveRequested {
		t.Fatal("lost request to save")
	}
	c.addUserText("Change the title only.")
	c.appendDialogue("Assistant", "Save the document.")
	if c.saveRequested {
		t.Fatal("earlier request or assistant supplied save intent")
	}
	c.addUserText("Save the changes.")
	c.beginInput("")
	if c.saveRequested {
		t.Fatal("new turn inherited save intent")
	}
	for _, text := range []string{"Keep the other lines as they are.", "Do not save yet.", "Don't save this.", "改完先别保存。", "Please leave this unsaved."} {
		if requestedSave(text) {
			t.Error(text)
		}
	}
	for _, text := range []string{"Save the document.", "Update this and save it.", "请保存文件。", "Press Command S."} {
		if !requestedSave(text) {
			t.Error(text)
		}
	}
}

func TestOverlayRequestRemovesPhysicalInput(t *testing.T) {
	for _, text := range []string{
		"Sketch a loop on the overlay.",
		"Replace the previous sketch with a curve.",
		"Write text on the overlay, don't type into the window.",
		"在透明图层画条线，不要修改文件。",
		"修改刚才的笔迹，换成红色。",
	} {
		if !OverlayOnly(text) || !GuidanceOnly(text) {
			t.Error(text)
		}
	}
	for _, text := range []string{
		"Open the drawing editor.",
		"Draw on the overlay then press Escape.",
		"Change the drawing and save the file.",
		"Replace this line with the word drawing.",
		"先打开文档然后手绘一个圈。",
	} {
		if OverlayOnly(text) {
			t.Error(text)
		}
	}
}

func TestReplaceDrawingIntentIsScoped(t *testing.T) {
	for _, text := range []string{"Replace the previous sketch.", "Actually, replace this drawing with a circle.", "请替换刚才的笔迹。"} {
		if !ReplacePriorInk(text) {
			t.Fatal(text)
		}
	}
	for _, text := range []string{"Don't replace this drawing.", "How do I replace that drawing?", "Open the drawing file.", "Replace that drawing then save the file.", "Add an overlay."} {
		if ReplacePriorInk(text) {
			t.Fatal(text)
		}
	}
	c := &conversation{Runtime: &Runtime{}}
	c.beginInput("")
	c.addUserText("Replace my sketch.")
	if !c.replacePriorInk || !c.guidanceOnly {
		t.Fatal("missing correction scope")
	}
	c.beginInput("")
	if c.replacePriorInk || c.overlayOnly {
		t.Fatal("leaked across user turns")
	}
}
