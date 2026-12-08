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
	if len(f.Posts) != 6 || len(f.Goals) == 0 {
		t.Fatalf("posts %d goals %d", len(f.Posts), len(f.Goals))
	}
	lead := f.Posts[0]
	if lead.ID != "p-upload-race" || lead.Rank != "blocking" || lead.GoalTitle == "" || lead.Branch == "" || lead.Why == "" {
		t.Errorf("lead post %+v", lead)
	}
	g := f.Goals[0]
	if g.ID != "g-upload-race" || len(g.Tasks) < 2 || g.Progress == "" || g.Now == "" || len(g.Requests) == 0 {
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
	b, ok := ctx.Branches["s-codex"]
	if !ok || b.GoalID != "g-upload-race" || b.Task == "" {
		t.Fatalf("context %+v", ctx)
	}
	data, err := json.Marshal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "agent") {
		t.Errorf("the shell context names an agent: %s", data)
	}
}
