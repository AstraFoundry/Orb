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
		if len(store.Surface.Posts) != 7 || len(store.Surface.Goals) != 3 {
			t.Fatalf("%s: %d posts, %d goals", lang, len(store.Surface.Posts), len(store.Surface.Goals))
		}
		for target, d := range store.Surface.Details {
			if d.Headline == "" {
				t.Errorf("%s: %v has no headline", lang, target)
			}
		}
	}
}

func TestGoals(t *testing.T) {
	store, _ := newStore(t, application.English)
	goals := store.Goals()
	if len(goals) != 3 || goals[0].ID != "g-upload-race" {
		t.Fatalf("goals = %+v", goals)
	}
	upload := goals[0]
	if len(upload.Tasks) != 4 || len(upload.Requests) != 2 || upload.Branch != "orb/upload-race-a1b2" {
		t.Fatalf("upload goal = %+v", upload)
	}
	if !upload.Waiting() || upload.Status != domain.GoalNeedsYou || upload.Done() != 2 {
		t.Fatalf("upload goal status = %s, waiting %t, done %d", upload.Status, upload.Waiting(), upload.Done())
	}
	if lead, _ := upload.Lead(); lead.ID != "t-fix" {
		t.Fatalf("lead branch = %+v", lead)
	}
	rows := upload.TaskRows()
	if len(rows) != 4 || rows[1].Task.ID != "t-fix" || rows[2].Task.ID != "t-regress" || rows[2].Depth != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	if len(upload.Posts) != 2 || upload.Posts[0].ID != "p-upload-race" {
		t.Fatalf("upload goal posts = %+v", upload.Posts)
	}
	if upload.Project.Name != "Orb" || len(upload.Tags) != 1 {
		t.Fatalf("upload goal filing = %+v %v", upload.Project, upload.Tags)
	}
	if g, task, ok := store.GoalOfSession("s-codex"); !ok || g.ID != "g-upload-race" || task.ID != "t-fix" {
		t.Fatalf("goal of s-codex = %v %v %v", g.ID, task.ID, ok)
	}
	if _, _, ok := store.GoalOfSession("s-opencode"); ok {
		t.Fatal("a session no branch claims belongs to a goal")
	}
}

func TestSayOpensTheGoalItClaims(t *testing.T) {
	cases := []struct {
		lang     application.Language
		text     string
		headline string
	}{
		{application.English, "Find out why the nightly build times out on the docs job and fix it",
			"Find out why the nightly build …"},
		{application.SimplifiedChinese, "查一下为什么夜间构建在文档任务上总是超时，然后把它修好，再补一个回归测试防止以后再出现",
			"查一下为什么夜间构建在文档任务上总是超时，然后把它修好，再补一…"},
	}
	for _, c := range cases {
		_, orb := newStore(t, c.lang)
		s := orb.Surfaces()
		before, _ := s.ListGoals()
		if len(before) != 3 {
			t.Fatalf("%s: %d goals before Say, want the 3 fixtures", c.lang, len(before))
		}
		orb.Say(c.text)
		goals, _ := s.ListGoals()
		if len(goals) != 4 {
			t.Fatalf("%s: %d goals after Say, want 4", c.lang, len(goals))
		}
		if got := goals[0].Headline; got != c.headline {
			t.Fatalf("%s: newest goal headline = %q, want %q", c.lang, got, c.headline)
		}
		d, err := s.GetDetail(surface.Goal, goals[0].ID)
		if err != nil || d.Tasks == nil || len(d.Tasks.Requests) != 1 || d.Tasks.Requests[0].Text != c.text {
			t.Fatalf("%s: new goal detail = %+v, %v", c.lang, d.Tasks, err)
		}
	}
}

func TestNoGoalsWithoutSurfaces(t *testing.T) {
	store, _ := newStore(t, application.English)
	store.Surface = runtime.SurfaceSnapshot{}
	if goals := store.Goals(); len(goals) != 0 {
		t.Fatalf("sessions alone made goals: %+v", goals)
	}
}

func TestBranchesFromSessionsForOlderDaemons(t *testing.T) {
	store, _ := newStore(t, application.English)
	for target, d := range store.Surface.Details {
		d.Tasks = nil
		store.Surface.Details[target] = d
	}
	g, ok := store.Goal("g-upload-race")
	if !ok || len(g.Tasks) != 1 || g.Tasks[0].SessionID != "s-codex" || g.Status != domain.GoalNeedsYou {
		t.Fatalf("goal = %+v", g)
	}
}

func TestGoalStatusOf(t *testing.T) {
	task := func(s domain.GoalTaskStatus) domain.GoalTask { return domain.GoalTask{Status: s} }
	cases := []struct {
		tasks []domain.GoalTask
		want  domain.GoalStatus
	}{
		{nil, domain.GoalActive},
		{[]domain.GoalTask{task(domain.GoalTaskDone), task(domain.GoalTaskRunning)}, domain.GoalActive},
		{[]domain.GoalTask{task(domain.GoalTaskRunning), task(domain.GoalTaskNeedsYou)}, domain.GoalNeedsYou},
		{[]domain.GoalTask{task(domain.GoalTaskDone), task(domain.GoalTaskFailed)}, domain.GoalNeedsYou},
		{[]domain.GoalTask{task(domain.GoalTaskDone), task(domain.GoalTaskWaitingExternal)}, domain.GoalWaitingExternal},
		{[]domain.GoalTask{task(domain.GoalTaskDone), task(domain.GoalTaskCancelled)}, domain.GoalCompleted},
		{[]domain.GoalTask{task(domain.GoalTaskCancelled)}, domain.GoalArchived},
	}
	for i, c := range cases {
		if got := domain.GoalStatusOf(c.tasks); got != c.want {
			t.Errorf("case %d: %s, want %s", i, got, c.want)
		}
	}
}

func TestFeedCardsFoldItemsIntoPosts(t *testing.T) {
	store, _ := newStore(t, application.English)
	cards := store.FeedCards()
	// The cursor review's item folds into the upload goal, whose branch
	// runs in that session; the plugin proposal folds into its post.
	if len(cards) != 7 {
		for _, c := range cards {
			t.Logf("card post=%q item=%q", c.Post.ID, c.Item.ID)
		}
		t.Fatalf("cards = %d", len(cards))
	}
	lead := cards[0]
	if lead.Post.ID != "p-upload-race" || lead.Rank != domain.FeedBlocking {
		t.Fatalf("lead card = %+v", lead)
	}
	// Two questions wait: the upload tests (whose blocking post is that
	// same question) and the flight choice.
	if store.FeedBadge() != 0 || len(store.Decisions()) != 2 {
		t.Fatalf("badge = %d, decisions = %d", store.FeedBadge(), len(store.Decisions()))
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

func TestDecisionSettlesPreviewBranch(t *testing.T) {
	store, orb := newStore(t, application.English)
	old := store.Goals()[0]
	if err := orb.Surfaces().PostAnswer(surface.Goal, string(old.ID), "perm-upload-tests", "reject"); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncSurfaces(); err != nil {
		t.Fatal(err)
	}
	if !old.Waiting() {
		t.Fatal("earlier snapshot changed")
	}
	for _, g := range store.Goals() {
		if g.ID == old.ID {
			if g.Waiting() || g.Status == domain.GoalNeedsYou {
				t.Fatal("answered question still waiting")
			}
			return
		}
	}
	t.Fatal("goal missing")
}
