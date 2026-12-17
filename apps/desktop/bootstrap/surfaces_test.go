package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/goal"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/runtime"
	journal "orb.local/orbd/infrastructure/store"
	orbd "orb.local/orbd/infrastructure/surface"
)

const (
	testToken = "host-token"
	testGoal  = `<goal status="active"><headline id="headline">Goal</headline><section id="scope"><p id="detail">Original</p></section></goal>`
	testPost  = `<post topic="checks" goal="goal-a" kind="deliverable" rank="blocking"><headline id="headline">Checks</headline><ask id="next"><option value="review">Review</option><option value="wait">Wait</option></ask></post>`
)

// liveFixture runs orbd's own surface server, so the client is tested
// against the contract it reads.
func liveFixture(t *testing.T) (*liveSurfaces, *orbd.Store, func() []string) {
	t.Helper()
	store, err := orbd.NewStore(t.TempDir(), orbd.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var replies []string
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server := httptest.NewServer(&orbd.Server{Store: store, Token: testToken, Context: ctx,
		// Every reply reaches Orb; record which were review requests, and
		// fail one that asks for it, as an unreachable runtime would.
		OnReply: func(ctx context.Context, _ orbd.Target, text, _ string) error {
			mu.Lock()
			defer mu.Unlock()
			kind := "reply"
			if info, ok := orbd.ReplyInfoFromContext(ctx); ok && info.Review {
				kind = "review"
			}
			replies = append(replies, kind)
			if strings.Contains(text, "unreachable") {
				return errors.New("orb is unreachable")
			}
			return nil
		}})
	t.Cleanup(server.Close)
	for target, src := range map[orbd.Target]string{
		{Kind: surface.Goal, ID: "goal-a"}: testGoal,
		{Kind: surface.Post, ID: "p-1"}:    testPost,
	} {
		if _, err := store.CreateDocument(target, []byte(src)); err != nil {
			t.Fatal(err)
		}
	}
	client := newLiveSurfaces(func() (string, string, bool) { return server.URL, testToken, true }, slog.New(slog.DiscardHandler))
	return client, store, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), replies...)
	}
}

func TestLiveSurfacesReadAndWrite(t *testing.T) {
	client, _, replies := liveFixture(t)
	snap, err := runtime.LoadSurfaces(client)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Posts) != 1 || len(snap.Goals) != 1 || snap.Posts[0].GoalID != "goal-a" || snap.Posts[0].Rank != "blocking" {
		t.Fatalf("lists %+v %+v", snap.Posts, snap.Goals)
	}
	if d := snap.Details[runtime.PostTarget("p-1")]; d.Headline != "Checks" || len(d.Document.Blocks) == 0 {
		t.Fatalf("detail %+v", d)
	}

	if err := client.PostComment(surface.Post, "p-1", "@codex please rerun", "", "headline", "Checks"); err != nil {
		t.Fatal(err)
	}
	if err := client.AskReview(surface.Goal, "goal-a", "", "review this while Orb is unreachable"); !errors.Is(err, runtime.ErrNotDelivered) {
		t.Fatalf("undelivered review: %v", err)
	}
	if err := client.PostAnswer(surface.Post, "p-1", "next", "review"); err != nil {
		t.Fatal(err)
	}
	d, err := client.GetDetail(surface.Post, "p-1")
	if err != nil {
		t.Fatal(err)
	}
	if n := d.CommentCount(); n != 1 {
		t.Errorf("comments %d, want one on the post", n)
	}
	if th := d.Comments.Threads[0]; th.BlockID != "headline" || th.Quote != "Checks" {
		t.Errorf("thread anchor %+v", th)
	}
	if a := d.Answers["next"]; a.Value != "review" {
		t.Errorf("answer %+v", a)
	}
	if got := replies(); len(got) != 3 || got[0] != "reply" || got[1] != "review" || got[2] != "reply" {
		t.Errorf("handed to Orb as %q", got)
	}

	if err := client.SetDelivery("p-1", true, false); err != nil {
		t.Fatal(err)
	}
	if d, _ := client.GetDetail(surface.Post, "p-1"); d.Delivery == nil || !d.Delivery.Pinned || d.Delivery.Muted {
		t.Errorf("delivery %+v", d.Delivery)
	}
	if _, err := client.GetDetail(surface.Post, "missing"); err == nil || strings.Contains(err.Error(), testToken) {
		t.Errorf("missing post: %v", err)
	}
	if _, err := client.GetDetail("feed", "p-1"); !errors.Is(err, surface.ErrInvalid) {
		t.Errorf("bad kind: %v", err)
	}
}

func TestLiveSurfacesArchive(t *testing.T) {
	client, _, _ := liveFixture(t)
	if err := client.SetArchived(surface.Post, "p-1", true); err != nil {
		t.Fatal(err)
	}
	if err := client.SetArchived(surface.Goal, "goal-a", true); err != nil {
		t.Fatal(err)
	}
	snap, err := runtime.LoadSurfaces(client)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Posts) != 0 || len(snap.Goals) != 1 || snap.Goals[0].Status != domain.GoalArchived {
		t.Fatalf("archive: posts %+v goals %+v", snap.Posts, snap.Goals)
	}
	if len(snap.Archived) != 2 {
		t.Fatalf("archived list: %+v", snap.Archived)
	}
	if err := client.SetArchived(surface.Post, "p-1", false); err != nil {
		t.Fatal(err)
	}
	if err := client.SetArchived(surface.Goal, "goal-a", false); err != nil {
		t.Fatal(err)
	}
	back, err := runtime.LoadSurfaces(client)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Posts) != 1 || len(back.Goals) != 1 || back.Goals[0].Status == domain.GoalArchived || len(back.Archived) != 0 {
		t.Fatalf("unarchive: posts %+v goals %+v", back.Posts, back.Goals)
	}
}

func TestLiveSurfacesSoftDelete(t *testing.T) {
	client, _, _ := liveFixture(t)
	if err := client.SetDeleted(surface.Post, "p-1", true); err != nil {
		t.Fatal(err)
	}
	if err := client.SetDeleted(surface.Goal, "goal-a", true); err != nil {
		t.Fatal(err)
	}
	snap, err := runtime.LoadSurfaces(client)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Posts) != 0 || len(snap.Goals) != 0 {
		t.Fatalf("deleted surfaces still listed: posts %+v goals %+v", snap.Posts, snap.Goals)
	}
	again, err := runtime.LoadSurfaces(client)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Posts) != 0 || len(again.Goals) != 0 {
		t.Fatalf("reload listed deleted surfaces: posts %+v goals %+v", again.Posts, again.Goals)
	}
	if err := client.SetDeleted(surface.Post, "p-1", false); err != nil {
		t.Fatal(err)
	}
	if err := client.SetDeleted(surface.Goal, "goal-a", false); err != nil {
		t.Fatal(err)
	}
	restored, err := runtime.LoadSurfaces(client)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Posts) != 1 || restored.Posts[0].ID != "p-1" || len(restored.Goals) != 1 || restored.Goals[0].ID != "goal-a" {
		t.Fatalf("restore: posts %+v goals %+v", restored.Posts, restored.Goals)
	}
}

func TestLiveSurfacesWatch(t *testing.T) {
	client, store, _ := liveFixture(t)
	got := make(chan runtime.SurfaceTarget, 8)
	stop := client.Watch(func(target runtime.SurfaceTarget) { got <- target })
	defer stop()
	next := func() runtime.SurfaceTarget {
		select {
		case target := <-got:
			return target
		case <-time.After(5 * time.Second):
			t.Fatal("no update")
		}
		return runtime.SurfaceTarget{}
	}
	if target := next(); target != (runtime.SurfaceTarget{}) {
		t.Fatalf("a connection first reloads everything, got %+v", target)
	}
	if _, err := store.CreateDocument(orbd.Target{Kind: surface.Post, ID: "p-2"}, []byte(strings.Replace(testPost, "checks", "other", 1))); err != nil {
		t.Fatal(err)
	}
	if target := next(); target != runtime.PostTarget("p-2") {
		t.Fatalf("update %+v", target)
	}
}

func TestLiveSurfacesAssets(t *testing.T) {
	client, store, _ := liveFixture(t)
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteAsset(orbd.Target{Kind: surface.Post, ID: "p-1"}, "assets/chart.png", img.Bytes()); err != nil {
		t.Fatal(err)
	}
	u, err := client.AssetURL(surface.Post, "p-1", "assets/chart.png")
	if err != nil || !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Fatalf("image %q %v", u, err)
	}
	if err := store.WriteAsset(orbd.Target{Kind: surface.Post, ID: "p-1"}, "assets/widget.html", []byte("<p>Measurements</p>")); err != nil {
		t.Fatal(err)
	}
	u, err = client.AssetURL(surface.Post, "p-1", "assets/widget.html")
	if err != nil || !strings.Contains(u, "/surface/sandbox/posts/p-1/widget.html?token=") {
		t.Fatalf("dynamic %q %v", u, err)
	}
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Measurements") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("sandbox %d %q", resp.StatusCode, body)
	}
	for _, src := range []string{"chart.png", "assets/../secret", "assets/", "/etc/passwd"} {
		if _, err := client.AssetURL(surface.Post, "p-1", src); err == nil {
			t.Errorf("%q was served", src)
		}
	}
}

func TestLiveSurfacesOffline(t *testing.T) {
	client := newLiveSurfaces(func() (string, string, bool) { return "", "", false }, slog.New(slog.DiscardHandler))
	if _, err := client.ListPosts(); !errors.Is(err, errOffline) {
		t.Errorf("offline list: %v", err)
	}
}

func TestIndependentLiveProducts(t *testing.T) {
	dir := t.TempDir()
	db, err := journal.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := orbd.NewStore(dir, orbd.StoreOptions{Journal: db})
	if err != nil {
		t.Fatal(err)
	}
	g, err := orbd.NewGoalBook(store, nil).Open(t.Context(), "local", "Build", "Pass", "Build")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&orbd.Server{Store: store, Token: testToken, Context: t.Context()})
	defer server.Close()
	client := newLiveSurfaces(func() (string, string, bool) { return server.URL, testToken, true }, slog.New(slog.DiscardHandler))
	b, err := client.Board(string(g.ID), 0)
	if err != nil || b.Revision != 1 {
		t.Fatal("head", err)
	}
	if _, err = client.ChangeBoard(string(g.ID), goal.Change{Op: "next", Base: 1, RequestID: "edit", Value: "Check"}); err != nil {
		t.Fatal(err)
	}
	if prior, err := client.Board(string(g.ID), 1); err != nil || prior.Next != "" {
		t.Fatal("history changed", err)
	}
	if page, err := client.SearchStories("latest", "", "build"); err != nil || len(page.Stories) != 0 {
		t.Fatal("board leaked into reader", err)
	}
	p := editorial.Defaults()
	p.Sources = []string{"https://example.org/feed"}
	p.Instructions = "- style: concise"
	before, err := client.Preferences(p, false)
	if err != nil {
		t.Fatal(err)
	}
	dispatch := make(chan func(), 8)
	window := &runtime.Store{Surfaces: client, Dispatch: func(f func()) { dispatch <- f }}
	window.Reader.Page.Profile = before
	action := window.FeedPreferenceAction()
	if _, err := action.Run([]byte(`{"changes":[{"kind":"focus","value":"astronomy"}],"replace":true}`)); err != nil {
		t.Fatal(err)
	}
	if original, err := db.Profile(); err != nil || original.Revision != before.Revision {
		t.Fatal("preview wrote to journal", err)
	}
	window.ApplyFeedProposal()
	select {
	case receipt := <-dispatch:
		receipt()
	case <-time.After(3 * time.Second):
		t.Fatal("no desktop receipt")
	}
	after, err := db.Profile()
	if err != nil || window.FeedProposal != nil || after.Revision != before.Revision+1 || after.Instructions != "- focus: astronomy" || !after.Allows(p.Sources[0]) || len(after.History) != len(before.History)+1 || after.History[0] != p.Instructions {
		t.Fatal("reviewed replacement failed to cross the desktop transport", err)
	}
}

func TestOldDaemonCannotTurnDiscussionIntoWork(t *testing.T) {
	client, _, replies := liveFixture(t)
	err := client.Discuss(runtime.GoalTarget("goal-a"), runtime.Discussion{Text: "Read only"})
	if !errors.Is(err, errOffline) || len(replies()) != 0 {
		t.Fatal("unsupported intent reached old owner", err, replies())
	}
}
