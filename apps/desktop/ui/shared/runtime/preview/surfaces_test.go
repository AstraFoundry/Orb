package preview

import (
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/runtime"
)

func newStore(t *testing.T, lang application.Language) (*runtime.Store, *Orb) {
	t.Helper()
	orb := New(lang, false)
	orb.Static = true
	store := runtime.New(orb)
	store.Dispatch = func(func()) {}
	store.Surfaces = orb.Surfaces()
	if err := store.SyncSurfaces(); err != nil {
		t.Fatal(err)
	}
	return store, orb
}

func TestSurfacesInBothLanguages(t *testing.T) {
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		store, _ := newStore(t, lang)
		if len(store.Surface.Posts) != 5 || len(store.Surface.Goals) != 2 {
			t.Fatalf("%s: %d posts, %d goals", lang, len(store.Surface.Posts), len(store.Surface.Goals))
		}
		for target, d := range store.Surface.Details {
			if d.Headline == "" {
				t.Errorf("%s: %v has no headline", lang, target)
			}
		}
	}
}

func TestGoalGroups(t *testing.T) {
	store, _ := newStore(t, application.English)
	goals, orphans := store.GoalGroups()
	if len(goals) != 2 || goals[0].ID != "g-upload-race" {
		t.Fatalf("goals = %+v", goals)
	}
	upload := goals[0]
	if len(upload.Sessions) != 2 || upload.Sessions[0].ID != "s-codex" || upload.Branch != "orb/upload-race-a1b2" {
		t.Fatalf("upload goal = %+v", upload)
	}
	if len(upload.Agents) != 2 || upload.Agents[0] != "codex" || upload.Agents[1] != "cursor" {
		t.Fatalf("agents = %v", upload.Agents)
	}
	if !upload.Waiting() || len(upload.Posts) != 2 || upload.Posts[0].ID != "p-upload-race" {
		t.Fatalf("upload goal posts = %+v", upload.Posts)
	}
	if len(orphans) != 1 || orphans[0].ID != "s-opencode" {
		t.Fatalf("orphans = %+v", orphans)
	}
}

func TestDerivedGoalsWithoutSurfaces(t *testing.T) {
	store, _ := newStore(t, application.English)
	store.Surface = runtime.SurfaceSnapshot{}
	goals, orphans := store.GoalGroups()
	if len(goals) != 4 || len(orphans) != 0 {
		t.Fatalf("goals = %d, orphans = %d", len(goals), len(orphans))
	}
	if goals[0].Status != domain.GoalNeedsYou || goals[0].Title != "Fix the flaky upload test" {
		t.Fatalf("lead goal = %+v", goals[0])
	}
}

func TestFeedCardsFoldItemsIntoPosts(t *testing.T) {
	store, _ := newStore(t, application.English)
	cards := store.FeedCards()
	if len(cards) != 5 {
		for _, c := range cards {
			t.Logf("card post=%q item=%q", c.Post.ID, c.Item.ID)
		}
		t.Fatalf("cards = %d", len(cards))
	}
	lead := cards[0]
	if lead.Post.ID != "p-upload-race" || lead.Rank != domain.FeedBlocking {
		t.Fatalf("lead card = %+v", lead)
	}
	if len(lead.Actions) != 2 || !lead.Actions[0].Urgent || lead.Actions[0].Action.ID != "allow" {
		t.Fatalf("lead actions = %+v", lead.Actions)
	}
	if store.FeedBadge() != 1 {
		t.Fatalf("badge = %d", store.FeedBadge())
	}
}

func TestCommentsAnswersAndReviews(t *testing.T) {
	store, orb := newStore(t, application.English)
	s := orb.Surfaces()
	changed := 0
	stop := s.Watch(func(runtime.SurfaceTarget) { changed++ })
	defer stop()
	if err := s.PostComment(surface.Post, "p-upload-race", "Looks good", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.PostComment(surface.Post, "p-upload-race", "Why once?", "", "fix", "once.Do"); err != nil {
		t.Fatal(err)
	}
	if err := s.PostComment(surface.Post, "p-upload-race", "Nope", "", "fix", "not in the block"); err == nil {
		t.Fatal("annotation of a missing quote was accepted")
	}
	if err := s.PostAnswer(surface.Post, "p-upload-race", "run-tests", "allow"); err != nil {
		t.Fatal(err)
	}
	if err := s.PostAnswer(surface.Post, "p-upload-race", "run-tests", "reject"); err == nil {
		t.Fatal("a second answer was accepted")
	}
	if err := s.AskReview(surface.Post, "p-upload-race", "", "Please review this."); err != nil {
		t.Fatal(err)
	}
	if changed != 4 {
		t.Fatalf("changed = %d", changed)
	}
	if err := store.SyncSurfaces(); err != nil {
		t.Fatal(err)
	}
	d, _ := store.Detail(runtime.PostTarget("p-upload-race"))
	if d.Answers["run-tests"].Value != "allow" || d.CommentCount() != 8 {
		t.Fatalf("answers = %v, comments = %d", d.Answers, d.CommentCount())
	}
}

func TestReviewRequestMentionsAFreshReviewer(t *testing.T) {
	store, _ := newStore(t, application.English)
	upload := runtime.PostTarget("p-upload-race")
	if got := store.ReviewRequest(upload, "Please review."); got != "@claude Please review." {
		t.Errorf("upload review %q", got)
	}
	if got := store.ReviewRequest(upload, "@codex look again"); got != "@codex look again" {
		t.Errorf("named review %q", got)
	}
	if got := runtime.Mention("mail me@example.com"); got != "" {
		t.Errorf("an address is no mention: %q", got)
	}
}
