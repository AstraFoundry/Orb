package realtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/task"
)

func TestOnScreenOrBackground(t *testing.T) {
	for _, tc := range []struct {
		words                    string
		previous, spawn, desktop bool
	}{
		{"当前这个界面是啥呀？", false, false, true},
		{"你能看一下他的diff吗？", true, false, true},
		{"你能看一下他的diff吗？", false, true, true},
		{"对你，你点进去看一下。", true, false, true},
		{"不是你去操作鼠标去点一下呀。", false, false, true},
		{"不是要让你派活呀！你都说了多少遍了？", true, false, false},
		{"不要派活，直接点击这里", false, false, true},
		{"Please click the Codex button.", false, false, true},
		{"Don't delegate.", true, false, false},
		{"Show the diff", true, false, true},
		{"Ask Codex to review the diff on my screen.", true, true, true},
		{"Fix the click handler in the repository.", true, true, true},
		{"让 Claude 审查当前窗口里的代码。", true, true, true},
	} {
		limits := LimitTurn(tc.words, true, tc.previous)
		if limits.Allows(ToolSpawnThinking) != tc.spawn || limits.Allows(ToolUpdateTask) != tc.spawn || limits.Allows("computer_step") != tc.desktop {
			t.Errorf("%s: %+v", tc.words, limits)
		}
	}
}

// Neither a keyword nor an inferred referent selects the source of pixels.
func TestDisplayVocabularyLeavesModelChoice(t *testing.T) {
	for _, text := range []string{"What is a screen reader?", "What is a desktop environment?", "圈出屏幕上的东京塔。", "Circle it.", "你在我的屏幕上面画一个爱心，随便在哪一个位置。", "你看不到我的屏幕吗？"} {
		limits := LimitTurn(text, true, false)
		if !limits.Allows("look_at_screen") || !limits.Allows(AnnotateScreen) || !limits.Allows("computer_step") {
			t.Errorf("preselected a tool for %q", text)
		}
	}
}

func TestScreenFollowUpCannotSpawnFromProvider(t *testing.T) {
	voice, box := newVoice(), &taskBox{}
	look := ToolHandler{Tool: Tool{Name: "look_at_screen"}, Run: func(context.Context, json.RawMessage) (any, error) { return "A visible panel", nil }}
	r := openTest(t, voice, box, RuntimeOptions{Owner: "owner", OptionalTools: map[string]ToolHandler{"look_at_screen": look}})
	send := func(id, text, name string) string {
		requireOK(t, r.SendText(text))
		s := voice.Session
		s.events <- Event{Kind: ResponseStarted, ResponseID: id}
		s.events <- Event{Kind: ToolCall, ResponseID: id, CallID: id, Tool: name, Arguments: `{"objective":"read the diff"}`}
		output := readValue(t, s.reply)
		s.events <- Event{Kind: ResponseDone, ResponseID: id}
		kind(t, r, ResponseDone)
		return output
	}
	send("a", "Look at my screen", "look_at_screen")
	if got := send("b", "你能看一下他的diff吗？", ToolSpawnThinking); !strings.Contains(got, "error") || len(box.List()) != 0 {
		t.Fatal(got)
	}
	if got := send("c", "Ask Codex to review the code", ToolSpawnThinking); !strings.Contains(got, "accepted") || len(box.List()) != 1 {
		t.Fatal(got)
	}
}

func TestInterruptedPermissionStaysPendingWithoutSpeechRetry(t *testing.T) {
	p := newVoice()
	box := &taskBox{tasks: []task.Task{{ID: "one", Owner: "owner", ConversationID: "here", State: task.Running, Permission: &task.Permission{ID: "p", Title: "Capture?"}}}}
	r := openTest(t, p, box, RuntimeOptions{Owner: "owner", ConversationID: "here"})
	deliveryState(t, r, DeliveryAccepted)
	readValue(t, p.Session.spoken)
	p.Session.events <- Event{Kind: SpeechStarted}
	dropped := deliveryState(t, r, DeliveryDropped)
	if dropped.DeliveryID != "permission:one:p" || box.List()[0].Permission == nil {
		t.Fatal(dropped)
	}
}

func TestVoiceHandoffRequiresFinalWords(t *testing.T) {
	for _, name := range []string{ToolSpawnThinking, ToolUpdateTask, ToolCancelTask, "look_at_screen", "computer_step", AnnotateScreen} {
		r := &Runtime{options: RuntimeOptions{OptionalTools: map[string]ToolHandler{
			name: {Run: func(context.Context, json.RawMessage) (any, error) {
				t.Fatal("dispatched without final words")
				return nil, nil
			}},
		}}}
		if _, err := r.executeTool(t.Context(), toolRequest{Event: Event{Tool: name}, origin: task.FromVoice}); err == nil {
			t.Fatal("missing final instruction")
		}
	}
}

func TestSingleWindowQuestionCannotWidenCapture(t *testing.T) {
	for _, text := range []string{"能读到当前窗口吗？", "请读一下这个窗口。", "这个窗口显示什么？", "Read this window.", "What is in the active window?"} {
		l := LimitTurn(text, true, true)
		if !InspectionOnly(text) || !l.Allows("computer_step") || l.Allows("look_at_screen") || l.Allows(ToolSpawnThinking) {
			t.Errorf("wrong window scope for %q", text)
		}
	}
	for _, text := range []string{"Click the button in this window.", "先看看当前窗口，然后打开设置。", "Read the whole screen."} {
		if windowRead(desktopRequest(text)) {
			t.Errorf("unexpected window-only scope for %q", text)
		}
	}
}

func TestContextLimitsLeaveSemanticsToModel(t *testing.T) {
	for _, text := range []string{"你又读不到了？把图里的塔圈出来。", "我没看到，再给它套个圈。", "你是不是又说看不见？再瞅一眼。", "Encercle-la.", "请独立检查屏幕上的报告。"} {
		l := ContextLimits(text)
		if !l.Allows(AnnotateScreen) || !l.Allows("look_at_screen") || !l.Allows(ToolSpawnThinking) {
			t.Errorf("preempted model for %q", text)
		}
	}
	for _, text := range []string{"不要查！不要查！", "不要在屏幕上圈微信。", "Stop searching.", "请不要在我的屏幕上面画画。", "你在屏幕上面别画了。", "你别画了", "不要再画个爱心。", "Don't draw a heart."} {
		if !ContextLimits(text).FeedbackOnly() {
			t.Errorf("lost explicit refusal in %q", text)
		}
	}
	if ContextLimits("Don't delegate.").Allows(ToolSpawnThinking) || ContextLimits("Read this window.").Allows("look_at_screen") {
		t.Fatal("widened explicit restriction")
	}
}

func TestToolOutcomeUsesEnvelope(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"summary":"an error message","details":{"error":true}}`: true,
		`{"ok":false}`: false, `{"success":false}`: false, `"error"`: true,
		`{"error":null}`: true, `{"error":"rejected"}`: false, `{`: false,
	} {
		if got := toolSucceeded(raw); got != want {
			t.Errorf("%s: %t", raw, got)
		}
	}
}
