package feed

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"orb.local/core/domain"
	"orb.local/core/editorial"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
	"strings"
	"testing"
	"time"
)

// Scene: A reader with no goals receives an independent observation.
// Goal: Verify the first preview, reversible votes and the return path to discussion.
// Flow:
// 1. Enable one source and publish an observation. Expected: the list carries a decodable image.
// 2. Replace a like with a dislike and undo. Expected: only the effective vote remains.
// 3. Ask about the observation and receive a reply. Expected: Discussions contains the same illustrated article and no goals exist.
// Value: A reader can discover and discuss without creating work.
func TestIllustratedDiscussion(t *testing.T) {
	catalog.Bind(t, "feed.illustrated-discussion")
	qt.Step(t, "Enable one source and publish an observation.")
	dir := t.TempDir()
	db, err := store.Open(dir)
	qt.NoError(t, "open journal", err)
	t.Cleanup(func() { db.Close() })
	s, err := surface.NewStore(dir, surface.StoreOptions{Journal: db})
	qt.NoError(t, "open surfaces", err)
	p := editorial.Defaults()
	p.Sources = []string{"https://example.org/news"}
	_, err = s.Preferences(p, false)
	qt.NoError(t, "grant one source", err)
	const quote = "The new bridge joins the two networks."
	st, err := s.Publish(surface.Evidence{Text: quote, Source: p.Sources[0], At: time.Now(), Author: "Orb"}, surface.Observation{Subject: "bridge", Title: "A shorter route", Topic: "Networks", Summary: "The networks are connected.", Quote: quote, Analysis: "This could remove an extra hop.", Why: "Traffic may take a different route.", Limit: "No latency data is available."}, surface.Artwork{Relation: "bridge", Alt: "Two networks linked by a single bridge"})
	qt.NoError(t, "publish", err)
	page, err := s.Stories("for-you", "")
	qt.NoError(t, "read summaries", err)
	qt.Equal(t, "one story", len(page.Stories), 1)
	if len(page.Stories) > 0 {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(page.Stories[0].Preview.Small, "data:image/jpeg;base64,"))
		qt.NoError(t, "decode bytes", err)
		_, err = jpeg.Decode(bytes.NewReader(raw))
		qt.NoError(t, "decode first preview", err)
	}
	qt.Step(t, "Replace a like with a dislike and undo.")
	for i, v := range []int{1, -1, 1} {
		f, err := db.Vote(st.ID, editorial.Vote{RequestID: []string{"up", "down", "undo"}[i], Base: int64(i), Value: v})
		qt.NoError(t, "save vote", err)
		qt.Equal(t, "effective vote", f.Vote, v)
	}
	qt.Step(t, "Ask about the observation and receive a reply.")
	target := surface.Target{Kind: contract.Post, ID: st.ID}
	c, err := s.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: "How fast?"}, contract.AddCommentOptions{})
	qt.NoError(t, "ask", err)
	_, err = s.AddComment(target, domain.FeedComment{Role: domain.CommentExecutor, Text: "No data yet.", ParentID: c.ID}, contract.AddCommentOptions{})
	qt.NoError(t, "reply", err)
	page, err = s.Stories("discussions", "")
	qt.NoError(t, "read discussions", err)
	qt.Equal(t, "one discussion", len(page.Stories), 1)
	if len(page.Stories) > 0 {
		qt.Equal(t, "same article", page.Stories[0].ID, st.ID)
		qt.Equal(t, "same cover", page.Stories[0].Preview.Digest, st.Preview.Digest)
	}
	goals, err := s.List(contract.Goal)
	qt.NoError(t, "inspect goals", err)
	qt.Equal(t, "no implicit work", len(goals), 0)
}
