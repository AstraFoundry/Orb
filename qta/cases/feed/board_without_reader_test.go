package feed

import (
	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
	"strings"
	"testing"
	"time"
)

// Scene: A user works with an agent on a board without enabling reading.
// Goal: A long delivery and a human reply survive recovery on their card.
// Flow:
// 1. Open a local journal and a goal with a bound request. Expected: the board is available.
// 2. Complete a branch and discuss its evidence. Expected: the human reply has an agent parent.
// 3. Save a long terminal receipt and restart before notification. Expected: the report is intact on one board and there are no posts.
// Value: A delivery never depends on editorial discovery or a reader request.
func TestBoardWithoutReader(t *testing.T) {
	catalog.Bind(t, "feed.board-without-reader")
	qt.Step(t, "Open a local journal and a goal with a bound request.")
	dir := t.TempDir()
	db, err := store.Open(dir)
	qt.NoError(t, "open journal", err)
	t.Cleanup(func() { db.Close() })
	opts := surface.StoreOptions{Journal: db}
	s, err := surface.NewStore(dir, opts)
	qt.NoError(t, "open surfaces", err)
	book := surface.NewGoalBook(s, nil)
	g, err := book.OpenRequest(t.Context(), "local", "Verify uploads", "All builds pass", domain.GoalRequest{Text: "Check retries", TaskID: "receipt"})
	qt.NoError(t, "open outcome", err)
	target := surface.Target{Kind: contract.Goal, ID: string(g.ID)}
	_, err = s.Board(target, 0)
	qt.NoError(t, "board available", err)
	qt.Step(t, "Complete a branch and discuss its evidence.")
	_, err = book.UpsertTask(t.Context(), "local", domain.GoalTask{GoalID: g.ID, ID: "tests", Title: "Check retries", Status: domain.GoalTaskDone, Outcome: "Every build passed", Receipt: "receipt"})
	qt.NoError(t, "complete branch", err)
	root, err := s.AddComment(target, domain.FeedComment{Role: domain.CommentExecutor, Text: "The retry path passed."}, contract.AddCommentOptions{CardID: "tests"})
	qt.NoError(t, "start card discussion", err)
	reply, err := s.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: "What about cold starts?", ParentID: root.ID}, contract.AddCommentOptions{})
	qt.NoError(t, "follow up", err)
	qt.Equal(t, "reply stays under the agent", reply.ParentID, root.ID)
	qt.Step(t, "Save a long terminal receipt and restart before notification.")
	body := strings.Repeat("verified\n", 600)
	err = db.SaveTask(t.Context(), task.Task{ID: "receipt", Owner: "local", State: task.Completed, Result: body, UpdatedAt: time.Now()})
	qt.NoError(t, "commit the receipt", err)
	restarted, err := surface.NewStore(dir, opts)
	qt.NoError(t, "reopen surfaces", err)
	qt.NoError(t, "recover", restarted.ReconcileBoards(t.Context()))
	d, err := restarted.Detail(target)
	qt.NoError(t, "read latest", err)
	qt.Equal(t, "one report", len(d.Results), 1)
	if len(d.Results) > 0 {
		qt.Equal(t, "all report text", d.Results[0].Body, body)
	}
	qt.Equal(t, "two comments", d.Comments.Snapshot, uint64(2))
	posts, err := restarted.List(contract.Post)
	qt.NoError(t, "inspect history", err)
	qt.Equal(t, "no post created", len(posts), 0)
}
