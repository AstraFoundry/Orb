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
	// Only the workflow canvas names agents: by name and LobeHub mark.
	if a := ctx.Agents["codex"]; a.Name != "Codex" || !strings.HasPrefix(a.Mark, "<svg") {
		t.Errorf("codex on the canvas = %+v", a)
	}
	if strings.Contains(string(data), "opencode") {
		t.Errorf("the shell context names an agent no branch uses: %s", data)
	}
}

func TestSessionOf(t *testing.T) {
	store := previewStore(t)
	s, ok := SessionInfo(store, "s-claude")
	if !ok || s.AgentID != "claude" || s.Status != "working" || len(s.Plan) != 3 {
		t.Fatalf("session = %+v %v", s, ok)
	}
	s = s.WithTimeline(store.Orb.Timeline("s-claude"))
	if len(s.Entries) != 3 || s.Entries[0].By != "orb" || s.Entries[2].Tool == nil || s.Entries[2].Tool.Status != "in_progress" {
		t.Fatalf("entries = %+v", s.Entries)
	}
	if _, ok := SessionInfo(store, "s-opencode"); ok {
		t.Fatal("a session no branch claims opens on the canvas")
	}
}
