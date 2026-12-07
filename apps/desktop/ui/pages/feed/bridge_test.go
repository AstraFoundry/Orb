package feed

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
)

func previewStore(t *testing.T) *runtime.Store {
	t.Helper()
	orb := preview.New(application.English, false)
	orb.Static = true
	store := runtime.New(orb)
	store.Surfaces = orb.Surfaces()
	if err := store.SyncSurfaces(); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestFeedOf(t *testing.T) {
	f := FeedOf(previewStore(t))
	if len(f.Posts) != 5 || len(f.Goals) == 0 {
		t.Fatalf("posts %d goals %d", len(f.Posts), len(f.Goals))
	}
	lead := f.Posts[0]
	if lead.ID != "p-upload-race" || lead.Rank != "blocking" || lead.GoalTitle == "" || lead.Branch == "" || lead.Why == "" {
		t.Errorf("lead post %+v", lead)
	}
	if len(lead.Agents) == 0 {
		t.Error("lead post has no agents")
	}
	g := f.Goals[0]
	if g.ID != "g-upload-race" || len(g.Sessions) == 0 || g.Progress == "" || g.Derived {
		t.Errorf("lead goal %+v", g)
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"postKind":"deliverable"`) {
		t.Errorf("json %s", data)
	}
}

func TestContextOf(t *testing.T) {
	ctx := ContextOf(previewStore(t))
	if len(ctx.Mentions) != len(mentionable) || len(ctx.Sessions) == 0 {
		t.Fatalf("context %+v", ctx)
	}
	for _, id := range []string{"claude", "codex", "cursor"} {
		m, ok := ctx.Marks[id]
		if !ok || !strings.HasPrefix(m.Src, "data:image/svg+xml;base64,") {
			t.Errorf("mark %s: %+v", id, m)
		}
	}
	if !ctx.Marks["claude"].Color || ctx.Marks["cursor"].Color {
		t.Error("claude's mark keeps its colors; cursor's takes the ink")
	}
}
