package goals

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
	if len(f.Posts) != 7 || len(f.Goals) == 0 {
		t.Fatalf("posts %d goals %d", len(f.Posts), len(f.Goals))
	}
	lead := f.Posts[0]
	if lead.ID != "p-upload-race" || lead.Rank != "blocking" || lead.GoalTitle == "" || lead.Branch == "" || lead.Why == "" {
		t.Errorf("lead post %+v", lead)
	}
	g := f.Goals[0]
	if g.ID != "g-upload-race" || len(g.Tasks) < 2 || g.Progress == "" || g.Now == "" || len(g.FollowUps) == 0 {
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

// TestGoalLinksItsPosts: a goal's comments link to the posts written about
// it, so the shell can open them in the Feed.
func TestGoalLinksItsPosts(t *testing.T) {
	f := FeedOf(previewStore(t))
	posts := map[string]ShellRow{}
	for _, p := range f.Posts {
		posts[p.ID] = p
	}
	var linked bool
	for _, g := range f.Goals {
		for _, link := range g.Posts {
			p, ok := posts[link.ID]
			if !ok || string(p.GoalID) != g.ID || link.Headline != p.Headline {
				t.Errorf("goal %s links post %+v, which is not one of its posts", g.ID, link)
			}
		}
		for _, p := range f.Posts {
			if string(p.GoalID) == g.ID && !hasPostLink(g.Posts, p.ID) {
				t.Errorf("goal %s does not link its post %s", g.ID, p.ID)
			}
		}
		if g.ID == "g-upload-race" {
			linked = hasPostLink(g.Posts, "p-upload-race")
		}
	}
	if !linked {
		t.Fatal("g-upload-race does not link p-upload-race")
	}
	for _, p := range f.Posts {
		if len(p.Posts) != 0 {
			t.Errorf("post %s links posts: %+v", p.ID, p.Posts)
		}
	}
}

func hasPostLink(links []ShellPostLink, id string) bool {
	for _, link := range links {
		if link.ID == id {
			return true
		}
	}
	return false
}

// The task tree's strip counts each goal's branches and estimates only while
// one runs; the running branch carries its own estimate.
func TestFeedOfPacesGoals(t *testing.T) {
	rows := map[string]ShellRow{}
	for _, g := range FeedOf(previewStore(t)).Goals {
		rows[g.ID] = g
	}
	upload := rows["g-upload-race"].Pace
	if upload == nil || upload.Done != 2 || upload.Waiting != 2 || upload.Running != 0 || upload.Left != "" {
		t.Errorf("upload pace %+v", upload)
	}
	dark := rows["g-dark-mode"]
	if p := dark.Pace; p == nil || p.Done != 1 || p.Running != 1 || p.Waiting != 1 ||
		!strings.HasPrefix(p.Left, "Roughly ") || p.LeftTip == "" {
		t.Errorf("dark mode pace %+v", p)
	}
	for _, task := range dark.Tasks {
		if running := task.Status == "running"; running != (task.Left != "") || running != (task.LeftTip != "") {
			t.Errorf("branch %s (%s) left %q tip %q", task.ID, task.Status, task.Left, task.LeftTip)
		}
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

// The Feed's queue lists every waiting question across goals, and goals
// and posts carry their project and tags (ADR 023).
func TestFeedQueuesDecisionsAndFilesByProject(t *testing.T) {
	store := previewStore(t)
	f := FeedOf(store)
	if len(f.Decisions) != 2 || f.Decisions[0].Key == "" || f.Decisions[0].AskID == "" {
		t.Fatalf("decisions = %+v", f.Decisions)
	}
	var trip ShellDecision
	for _, d := range f.Decisions {
		if d.ID == "g-trip-flights" {
			trip = d
		}
	}
	if trip.ProjectID != "p-trip" || trip.Recommended != "evening" || len(trip.Options) != 2 || trip.GoalID != "g-trip-flights" {
		t.Fatalf("trip decision = %+v", trip)
	}
	if len(f.Projects) != 3 || f.Projects[0].Icon == "" {
		t.Fatalf("projects = %+v", f.Projects)
	}
	layers := map[string]string{}
	for _, p := range f.Posts {
		layers[p.ID] = string(p.Layer)
		if p.GoalID == "g-upload-race" && p.ProjectID != "p-orb" {
			t.Fatalf("post %s project = %q", p.ID, p.ProjectID)
		}
	}
	if layers["p-upload-race"] != "now" || layers["p-dark-mode"] != "activity" || layers["p-pr-142"] != "brief" {
		t.Fatalf("layers = %v", layers)
	}
}
