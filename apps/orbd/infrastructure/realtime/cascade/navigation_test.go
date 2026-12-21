package cascade

import (
	"context"
	"slices"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func readbackRequest(key, image string) llm.Request {
	return llm.Request{
		Tools: []llm.Tool{{Name: "computer_step"}},
		Messages: []llm.Message{
			{Role: "user", Content: "Move forward."},
			{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "one", Name: "computer_step", Arguments: `{"op":"key","key":"` + key + `"}`}}},
			{Role: "tool", ToolCallID: "one", Content: `{"status":"input_delivered but no visible change in controls","items":[{"id":1}]}`},
		}, WindowPreview: func(context.Context) []byte { return []byte(image) },
	}
}

func TestNavigationProgressRequiresAdjacentDeliveredPreviews(t *testing.T) {
	var h windowHistory
	before := readbackRequest("", "first")
	if h.track(&before) != nil {
		t.Fatal("no initial image")
	}
	before.WindowPreview(t.Context())
	var earlier func() int
	for i, test := range []struct {
		key, image string
		want       int
	}{
		{"right", "second", 1}, {"right", "third", 2}, {"left", "second", 1}, {"left", "second", 0},
		{"return", "changed", 0}, {"right", "", 0}, {"left", "new", 0}, {"left", "next", 2},
	} {
		r := readbackRequest(test.key, test.image)
		progress := h.track(&r)
		if progress != nil && progress() != 0 {
			t.Fatal("assumed capture")
		}
		r.WindowPreview(t.Context())
		if progress == nil && test.want != 0 || progress != nil && progress() != test.want {
			t.Fatal(i, test)
		}
		if i == 0 {
			earlier = progress
		}
	}
	if earlier() != 1 {
		t.Fatal("later action rewrote history")
	}
	skipped := readbackRequest("left", "late")
	h.track(&skipped)
	next := readbackRequest("right", "now")
	if h.track(&next) != nil {
		t.Fatal("skipped frame")
	}
	skipped.WindowPreview(t.Context())
	c, cancel := context.WithCancel(t.Context())
	cancel()
	next.WindowPreview(c)
	r := readbackRequest("right", "final")
	if h.track(&r) != nil {
		t.Fatal("late or canceled frame was counted")
	}
}

func TestNavigationRejectsUnrelatedOrStaleReceipts(t *testing.T) {
	for _, change := range []func([]llm.Message){
		func(m []llm.Message) { m[1].ToolCalls[0].Name = "other" },
		func(m []llm.Message) { m[1].ToolCalls[0].Arguments = `{"op":"click","key":"left"}` },
		func(m []llm.Message) { m[1].ToolCalls = append(m[1].ToolCalls, llm.ToolCall{Name: "other", ID: "b"}) },
		func(m []llm.Message) { m[2].ToolCallID = "another" },
		func(m []llm.Message) {
			m[2].Content = `{"expired":true,"status":"input_delivered but no visible change","items":[{}]}`
		},
		func(m []llm.Message) {
			m[2].Content = `{"status":"observed","items":[{"label":"input_delivered but no visible change"}]}`
		},
	} {
		r := readbackRequest("left", "a")
		change(r.Messages)
		if navigationKey(r.Messages) != "" {
			t.Fatal(r.Messages)
		}
	}
}

type readingModel struct{ *scriptModel }

func (m readingModel) Stream(ctx context.Context, r llm.Request) (<-chan llm.Delta, error) {
	r.WindowPreview(ctx)
	return m.scriptModel.Stream(ctx, r)
}

func TestNavigationReadbackGuardsSpeechAndText(t *testing.T) {
	for _, tc := range []struct {
		key, image, text string
		allow            bool
	}{
		{"right", "new", "Page 4 of 8.", true}, {"left", "new", "I see Introduction.", true},
		{"page_up", "new", "画面显示第3页。", true}, {"control_left", "new", "January 2027.", true},
		{"left", "same", "Page 4.", false}, {"return", "new", "Page 4.", false}, {"right", "", "Page 4.", false},
		{"right", "new", "I see payment confirmed.", false}, {"right", "new", "I see order 123 sent.", false},
		{"right", "new", "I see a saved draft.", false}, {"left", "new", "画面显示已提交。", false},
		{"left", "new", "I see page 4. I submitted the form.", false},
		{"left", "new", "I see page 4 — the first key failed.", false},
		{"left", "new", "I see 2 messages sent.", false},
	} {
		var h windowHistory
		before := readbackRequest("", "same")
		h.track(&before)
		before.WindowPreview(t.Context())
		m := readingModel{&scriptModel{script: [][]llm.Delta{{{Text: tc.text, Done: true}}}}}
		s := &session{provider: &Provider{model: m}, cfg: realtime.Config{Language: "en"}}
		var seen, spoken string
		reply, err := s.stream(t.Context(), readbackRequest(tc.key, tc.image), func(_ realtime.EventKind, text string) { seen += text }, func(text string) error { spoken += text; return nil }, false, &h)
		want := "The keystroke went through, but the window didn’t confirm its effect."
		if tc.allow {
			want = tc.text
		}
		if err != nil || seen != want || spoken != want || reply.Content != want {
			t.Fatal(tc, seen, spoken, err)
		}
	}
}

func TestKeyboardSchemaRespectsOtherRestrictions(t *testing.T) {
	values := []string{"click", "type", "key", "circle", "observe", "stop"}
	props := map[string]any{"op": map[string]any{"enum": values}, "target": true, "key": true, "text": true}
	tool := realtime.Tool{Name: "computer_step", Parameters: map[string]any{"properties": props}}
	for _, request := range []string{"Only press Right.", "Keyboard only. Just point to the icon."} {
		fields := desktopTool(tool, request).Parameters["properties"].(map[string]any)
		ops := fields["op"].(map[string]any)["enum"].([]string)
		want := []string{"key", "observe", "stop"}
		if realtime.GuidanceOnly(request) {
			want = want[1:]
		}
		if !slices.Equal(ops, want) || fields["target"] != nil || fields["text"] != nil || len(props) != 4 {
			t.Fatal(fields)
		}
	}
}

func TestSameWindowProgressIncludesChangedControls(t *testing.T) {
	r := readbackRequest("up", "new")
	r.Messages[2].Content = `{"status":"input_delivered: verify effect from items before continuing","items":[{}]}`
	if navigationKey(r.Messages) != "up" {
		t.Fatal("lost fresh view")
	}
	r.Messages[2].Content = `{"status":"input_delivered: new window in same app. Verify using these new items","items":[{}]}`
	if navigationKey(r.Messages) != "" {
		t.Fatal("crossed window boundary")
	}
}
