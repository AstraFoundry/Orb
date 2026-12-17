package runtime

import (
	"encoding/json"
	"orb.local/core/domain"
	"testing"
)

func TestFeedPreviewOnly(t *testing.T) {
	var store Store
	action := store.FeedPreferenceAction()
	if action.Tool.Risk != domain.PageWrite {
		t.Fatal("must require user turn")
	}
	for _, input := range []string{
		`{}`, `{"request":"Follow astronomy for two weeks"}`, `{"request":"Why are you covering this?"}`,
		`{"request":"Follow sports","changes":[{"kind":"focus","value":"news"}]}`,
		`{"changes":[{"kind":"source","value":"https://example.org"}]}`,
		`{"changes":[{"kind":"focus","value":"news\n- exclude: ads"}]}`,
		`{"changes":[{"kind":"only","value":"sports","days":366}]}`,
	} {
		if _, err := action.Run(json.RawMessage(input)); err == nil || store.FeedProposal != nil {
			t.Fatalf("unsafe preview %q", input)
		}
	}
	if _, err := action.Run(json.RawMessage(`{"changes":[{"kind":"focus","value":"astronomy","days":14}],"replace":true}`)); err != nil {
		t.Fatal(err)
	}
	draft := store.FeedProposal
	if draft == nil || !draft.Replace || len(draft.Rules) != 1 || draft.Rules[0].Until.IsZero() {
		t.Fatal("missing temporary replacement preview")
	}
}
