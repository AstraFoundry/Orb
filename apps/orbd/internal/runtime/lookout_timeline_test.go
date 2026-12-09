package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/proactive"
	contract "orb.local/core/surface"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

// A goal's branch session keeps its entries in the branch journal only. The
// Lookout must find them, and the composer must accept them as evidence, so
// a stalled goal gets a post tied to it.
func TestLookoutPostsAboutGoalBranch(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	journal := map[domain.SessionID][]domain.Entry{
		"branch-1": {{Seq: 4, Kind: domain.EntryPermission, At: time.Now().UTC()}},
	}
	timeline := sessionTimeline{app: st, branches: func(id domain.SessionID) []domain.Entry { return journal[id] }}

	patrol := func(reader interface {
		Timeline(domain.SessionID) ([]domain.Entry, error)
	}) []surface.Summary {
		var surfaces *surface.Store
		surfaces, err := surface.NewStore(filepath.Join(t.TempDir(), "surfaces"), surface.StoreOptions{
			EvidenceExists: evidenceChecker(ctx, st, reader, nil, nil, &surfaces),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := surfaces.CreateDocument(surface.Target{Kind: contract.Goal, ID: "goal-upload"}, []byte(
			`<goal id="goal-upload" status="needs-you"><headline>Fix the upload race</headline></goal>`,
		)); err != nil {
			t.Fatal(err)
		}
		if err := surfaces.SetGoalSessions("goal-upload", surface.GoalSessions{SessionIDs: []domain.SessionID{"branch-1"}}); err != nil {
			t.Fatal(err)
		}
		composer := &surface.PostComposer{Store: surfaces}
		lookout, err := proactive.NewLookout(proactive.LookoutConfig{
			Source: proactiveDisk.DaemonLookoutSource{Tasks: staticTasks(nil), TimelineReader: reader, Surfaces: surfaces},
			Emit: func(emitCtx context.Context, idea proactive.LookoutIdea) error {
				_, err := composer.Compose(emitCtx, surface.ComposeEvent{
					ID: idea.ID, TopicKey: idea.TopicKey, GoalID: idea.GoalID, Kind: idea.Kind, Rank: idea.Rank,
					Headline: idea.Title, Text: idea.Summary, Why: idea.Why, Role: domain.CommentWatcher, EvidenceRefs: idea.Evidence,
				})
				return err
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := lookout.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		posts, err := surfaces.List(contract.Post)
		if err != nil {
			t.Fatal(err)
		}
		return posts
	}

	if posts := patrol(st); len(posts) != 0 {
		t.Fatalf("the App timeline alone holds no branch entries, posts = %+v", posts)
	}
	posts := patrol(timeline)
	if len(posts) != 1 || posts[0].GoalID != "goal-upload" || posts[0].PostKind != domain.PostIdea {
		t.Fatalf("posts = %+v", posts)
	}
}
