package realtime

import (
	"context"
	"encoding/json"
	"testing"
)

type previewVoice struct {
	*fakeVoice
	id string
}

func (p previewVoice) ID() string { return p.id }
func TestAuthorizePreviewOnlyForLiveCascadeVoice(t *testing.T) {
	for _, tc := range []struct {
		id, screen  string
		typed, want bool
	}{
		{"cascade", "live", false, true}, {"cascade", "live", true, false}, {"cascade", "on-demand", false, false}, {"remote", "live", false, false},
	} {
		p := previewVoice{newVoice(), tc.id}
		preview := func(context.Context, string, string) []byte { return nil }
		tools := map[string]ToolHandler{"computer_step": {Tool: Tool{Name: "computer_step"}, WindowPreview: preview, Run: func(context.Context, json.RawMessage) (any, error) { return nil, nil }}}
		r, err := OpenRuntime(t.Context(), p, Config{TextOnly: tc.typed, WindowPreview: preview}, nil, RuntimeOptions{Profile: Profile{Screen: tc.screen}, OptionalTools: tools})
		if err != nil {
			t.Fatal(err)
		}
		r.Close()
		if (p.Config.WindowPreview != nil) != tc.want {
			t.Fatalf("unexpected preview for %+v", tc)
		}
	}
}

func TestInformationalQuestionsDoNotAuthorizeInputOrDrawing(t *testing.T) {
	for _, q := range []string{"Why is this dimmed?", "Which is larger?", "What does this mean?", "这是什么？", "哪个更大？"} {
		if !InspectionOnly(q) {
			t.Error(q)
		}
	}
	for _, q := range []string{"Please highlight a word", "What is it? Then click it.", "Which one? Show me.", "Where is it?", "在哪里？", "哪个最大？帮我圈一下。", "请高亮这行。"} {
		if InspectionOnly(q) {
			t.Error(q)
		}
	}
}
