package home

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/task"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/shared/typography"
)

func init() { typography.Register() }

func TestPromptsFallbackAndCustom(t *testing.T) {
	cat := copy.For("zh-Hans")
	defaults := Prompts(application.Settings{}, cat)
	wantDefaults := []string{cat.Text(copy.Suggest1), cat.Text(copy.Suggest2), cat.Text(copy.Suggest3)}
	if !reflect.DeepEqual(defaults, wantDefaults) {
		t.Fatalf("defaults = %#v, want %#v", defaults, wantDefaults)
	}

	// Blank-only entries fall back to defaults.
	if got := Prompts(application.Settings{Suggestions: []string{"  ", ""}}, cat); !reflect.DeepEqual(got, wantDefaults) {
		t.Fatalf("blank fallback = %#v, want %#v", got, wantDefaults)
	}

	// Custom prompts override defaults, trim whitespace, and cap at MaxSuggestions.
	custom := Prompts(application.Settings{
		Suggestions: []string{"  Ask A  ", "", "Ask B", "Ask B", "4", "5", "6", "7"},
	}, cat)
	wantCustom := []string{"Ask A", "Ask B", "Ask B", "4", "5", "6"}
	if !reflect.DeepEqual(custom, wantCustom) {
		t.Fatalf("custom = %#v, want %#v", custom, wantCustom)
	}
}

func TestHomeSuggestionsRenderAndClick(t *testing.T) {
	orb := preview.New(application.English, true)
	orb.Static = true
	store := runtime.New(orb)
	store.Dispatch = func(fn func()) { fn() }
	store.State = orb.Snapshot()
	store.State.Conversation = nil
	store.State.Settings.Suggestions = []string{"Check CI build", "Check CI build", "List open goals"}

	var st State
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		Render(c, theme.Resolve(c), store, &st, Props{Navigate: func(string) {}})
	}, 960, 720)
	tt.Frame()

	// Clicking a custom starter prompt sends it via Orb.Say.
	if err := tt.Click("“List open goals”"); err != nil {
		t.Fatalf("click custom suggestion: %v", err)
	}
	turns := orb.Snapshot().Conversation
	if len(turns) == 0 || turns[len(turns)-1].Text != "List open goals" {
		t.Fatalf("turns after click = %+v", turns)
	}
}

func TestReceiptLineRequiresMatchingDelivery(t *testing.T) {
	cat := copy.For("en")
	s := application.State{Tasks: []task.Task{{ID: "review", Origin: task.FromTyped, Agents: []string{"worker"}, State: task.Completed, Heard: true}}, Conversation: []domain.Turn{{Speaker: domain.SpeakerOrb, ResultTaskID: "other"}}}
	if line := ReceiptLine(cat, s, true); line != "" {
		t.Fatalf("wrong result credited %q", line)
	}
	s.Conversation[0].ResultTaskID = "review"
	if line := ReceiptLine(cat, s, true); line != "worker · "+cat.Text(copy.TaskDone) {
		t.Fatalf("missing credit %q", line)
	}
	if line := ReceiptLine(cat, s, false); line != "" {
		t.Fatalf("stale status away from home %q", line)
	}
}
