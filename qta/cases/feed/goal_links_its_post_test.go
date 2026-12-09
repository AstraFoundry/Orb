package feed

import (
	"context"
	"path/filepath"
	"testing"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: Orb works on a goal and a branch result becomes a Feed post about that goal.
// Goal: From the goal, the post written about it can be found by the goal's ID, and each keeps its own comments.
// Flow:
// 1. Open a surface store in a temp data directory and create a goal. Expected: the goal exists with no comments.
// 2. Compose a branch result for that goal. Expected: one post that names the goal.
// 3. Find the goal's posts from the post list, as the goal's comments link them. Expected: exactly that post, under its headline.
// 4. Reply on the goal and compose a follow-up on the post. Expected: the reply stays on the goal and the follow-up on the post.
// Value: The user can open the post about a goal from the goal's comments, and no comment is stored twice.
func TestGoalLinksItsPost(t *testing.T) {
	catalog.Bind(t, "feed.goal-links-its-post")
	ctx := context.Background()
	const goalID = "g-qta-upload"
	goalTarget := surface.Target{Kind: contract.Goal, ID: goalID}

	qt.Step(t, "Open a surface store in a temp data directory and create a goal.")
	store, err := surface.NewStore(filepath.Join(t.TempDir(), "data"), surface.StoreOptions{})
	qt.NoError(t, "open store", err)
	_, err = store.CreateDocument(goalTarget, []byte(`<goal status="active"><headline>Fix the upload race</headline></goal>`))
	qt.NoError(t, "create goal", err)
	goal, err := store.Detail(goalTarget)
	qt.NoError(t, "read goal", err)
	qt.Equal(t, "a new goal has no comments", comments(goal), 0)

	qt.Step(t, "Compose a branch result for that goal.")
	composer := &surface.PostComposer{Store: store}
	post, err := composer.Compose(ctx, surface.ComposeEvent{
		ID: "task:qta-2", TopicKey: "task:qta-2", GoalID: goalID, Headline: "Upload fix shipped", Text: "The retry test passes.",
	})
	qt.NoError(t, "compose the branch result", err)
	qt.Equal(t, "the post names the goal", post.GoalID, domain.GoalID(goalID))

	qt.Step(t, "Find the goal's posts from the post list, as the goal's comments link them.")
	posts, err := store.List(contract.Post)
	qt.NoError(t, "list posts", err)
	var linked []surface.Summary
	for _, p := range posts {
		if p.GoalID == goalID {
			linked = append(linked, p)
		}
	}
	qt.Equal(t, "the goal links exactly one post", len(linked), 1)
	var link surface.Summary
	if len(linked) > 0 {
		link = linked[0]
	}
	qt.Equal(t, "the goal links the composed post", link.ID, post.ID)
	qt.Equal(t, "the link reads as the post's headline", link.Headline, "Upload fix shipped")

	qt.Step(t, "Reply on the goal and compose a follow-up on the post.")
	_, err = store.AddComment(goalTarget, domain.FeedComment{ID: "c-qta-human", Role: domain.CommentHuman, Text: "Ship it today."}, contract.AddCommentOptions{})
	qt.NoError(t, "reply on the goal", err)
	post, err = composer.Compose(ctx, surface.ComposeEvent{ID: "watch:qta-2", TopicKey: "task:qta-2", GoalID: goalID,
		Role: domain.CommentWatcher, Text: "CI is green on main."})
	qt.NoError(t, "compose the follow-up", err)
	goal, err = store.Detail(goalTarget)
	qt.NoError(t, "reread goal", err)
	qt.Equal(t, "the reply stays on the goal", comments(goal), 1)
	qt.Equal(t, "the goal does not hold the post's follow-up", firstComment(goal), "Ship it today.")
	qt.Equal(t, "the follow-up stays on the post", comments(post), 1)
	qt.Equal(t, "the post does not hold the goal's reply", firstComment(post), "CI is green on main.")
}
