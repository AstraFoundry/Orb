package surface

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/store"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	contract "orb.local/core/surface"
)

const source = "https://example.org/updates"

func sample(i int) (Evidence, Observation, Artwork) {
	text := fmt.Sprintf("The prototype now transfers files directly to device %d.", i)
	return Evidence{source, text, "Orb", time.Now()}, Observation{Subject: fmt.Sprintf("transfer %d", i), Title: "The direct route", Summary: "One step disappears from a file transfer.", Topic: "Transfers", Quote: text, Why: "A different path between devices", Analysis: "Direct transfer avoids a second copy on a server.", Limit: "There is no performance data yet."}, Artwork{Relation: "bridge", Alt: "A single connection joins two groups of devices."}
}
func TestReader(t *testing.T) {
	s, db, _, _ := boardFixture(t)
	p := editorial.Defaults()
	p.Sources = []string{source}
	p, err := s.Preferences(p, false)
	if err != nil {
		t.Fatal(err)
	}
	e, d, a := sample(0)
	for _, art := range []Artwork{{}, {Alt: a.Alt, Original: []byte("corrupt"), Kind: "poster", Reviewed: true, Rights: "owned", Credit: "test"}, {Alt: a.Alt, Relation: "placeholder"}} {
		if _, err := s.Publish(e, d, art); !errors.Is(err, editorial.ErrInvalid) {
			t.Fatal("ineligible cover accepted", err)
		}
	}
	d.Quote = "Not in the article"
	if _, err := s.Publish(e, d, a); !errors.Is(err, editorial.ErrInvalid) {
		t.Fatal("missing evidence accepted")
	}
	var first editorial.Story
	for i := 0; i < 51; i++ {
		first, err = s.Publish(sample(i))
		if err != nil {
			if v, ok := err.(*CheckError); ok {
				t.Fatalf("%+v", v.Issues)
			}
			t.Fatal(err)
		}
	}
	if _, err = s.Publish(sample(50)); !errors.Is(err, editorial.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	matches, err := s.searchStories("latest", "", "Device 0.")
	if err != nil || len(matches.Stories) != 1 {
		t.Fatal("search stopped at page one", err)
	}
	page, err := s.Stories("latest", "")
	if err != nil || len(page.Stories) != 16 || page.Stories[0].ID != first.ID {
		t.Fatal("first page", len(page.Stories), err)
	}
	if _, err = s.Publish(sample(51)); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	cursor := page.Cursor
	for {
		for _, st := range page.Stories {
			if seen[st.ID] || st.Preview.Small == "" || st.Preview.Alt == "" {
				t.Fatal("duplicate or missing preview")
			}
			seen[st.ID] = true
		}
		if page.Cursor == "" {
			break
		}
		page, err = s.Stories("latest", page.Cursor)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 51 {
		t.Fatal(len(seen))
	}
	target := Target{Kind: contract.Post, ID: first.ID}
	if err := s.WriteAsset(target, first.Preview.Asset, []byte("damaged")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadAsset(target, first.Preview.Asset); err == nil {
		t.Fatal("served corrupt image")
	}
	page, err = s.Stories("latest", "")
	if err != nil || page.Stories[1].Preview.Small == "" {
		t.Fatal("small lost")
	}
	if err = db.RepairSmall(first.ID, "damaged", "invalid"); err != nil {
		t.Fatal(err)
	}
	page, err = s.Stories("latest", "")
	if err != nil || page.Stories[1].ID != first.ID || page.Stories[1].Preview.SmallDigest != first.Preview.SmallDigest {
		t.Fatal("repair failed", err)
	}
	v := editorial.Vote{RequestID: "one", Value: -1, Reason: "evidence"}
	for range 2 {
		fb, err := db.Vote(first.ID, v)
		if err != nil || fb.Revision != 1 || fb.Vote != -1 {
			t.Fatal("idempotency", fb, err)
		}
	}
	if err = db.MarkRead([]string{first.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Vote(first.ID, editorial.Vote{RequestID: "two", Base: 1}); err != nil {
		t.Fatal(err)
	}
	c, err := s.AddComment(target, domain.FeedComment{Text: "Any limitations?", Role: domain.CommentHuman}, contract.AddCommentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddComment(target, domain.FeedComment{Text: "We still need measurements.", ParentID: c.ID, Role: domain.CommentReviewer}, contract.AddCommentOptions{}); err != nil {
		t.Fatal(err)
	}
	page, err = s.Stories("discussions", "")
	if err != nil || len(page.Stories) != 1 || page.Stories[0].Comments != 2 || page.Stories[0].Feedback.Vote != 0 || page.Stories[0].Feedback.SeenAt.IsZero() {
		t.Fatal("participation", err)
	}
	h := Server{Store: s, Token: "test"}
	req := httptest.NewRequest(http.MethodGet, "/surface/feed/stories?mode=for-you", nil)
	req.Header.Set("X-Orb-Token", "test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "data:image/jpeg;base64,") || strings.Contains(w.Body.String(), "document") {
		t.Fatal(w.Code)
	}
	p.Sources = nil
	if _, err = s.Preferences(p, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Stories("latest", cursor); !errors.Is(err, editorial.ErrConflict) {
		t.Fatal("cursor not revoked")
	}
	if _, err = s.ReadAsset(target, first.Preview.Asset); err == nil {
		t.Fatal("revoked preview")
	}
	if _, err = s.Detail(target); err == nil {
		t.Fatal("revoked detail")
	}
	if page, err = s.Stories("discussions", ""); err != nil || len(page.Stories) > 0 {
		t.Fatal("revoked story")
	}
}

func TestIndependentResearchAndDiscussion(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := testStore(t, dir, StoreOptions{Journal: db})
	p := editorial.Defaults()
	p.Sources = []string{source}
	p.Interests = []string{"devices"}
	if _, err = s.Preferences(p, false); err != nil {
		t.Fatal(err)
	}
	ev, d, a := sample(3)
	d.Relation, d.Alt = a.Relation, a.Alt
	calls := 0
	model := modelFunc(func(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
		calls++
		if len(req.Tools) > 0 {
			t.Fatal("work tools leaked")
		}
		data, _ := json.Marshal(d)
		if calls > 1 {
			data = []byte("Only a prototype has been measured.")
		}
		out := make(chan llm.Delta, 1)
		out <- llm.Delta{Done: true, Text: string(data)}
		close(out)
		return out, nil
	})
	research := Research{Store: s, Model: model, Language: func() string { return "en" }, Fetch: func(ctx context.Context, url string) (string, error) {
		if url != source {
			t.Fatal("unapproved source")
		}
		return ev.Text, nil
	}}
	for range 2 {
		if err := research.Scan(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.Stories("for-you", "")
	if err != nil || len(page.Stories) != 1 || calls != 1 {
		t.Fatal("discovery without work", err, calls)
	}
	target := Target{Kind: contract.Post, ID: page.Stories[0].ID}
	user, err := s.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: "What about production?"}, contract.AddCommentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Discuss(t.Context(), model, target, user.ID); err != nil {
			t.Fatal(err)
		}
	}
	detail, err := s.Detail(target)
	if err != nil || detail.Comments.Snapshot != 2 || calls != 2 || detail.Comments.Threads[0].Comments[1].ParentID != user.ID {
		t.Fatal("duplicate dispatch or lost thread", err)
	}
	if n, e := db.UnreadDiscussions(); e != nil || n != 1 {
		t.Fatal("reply missing", n, e)
	}
	if err := db.MarkRead(nil, map[string]uint64{target.ID: 2}); err != nil {
		t.Fatal(err)
	}
	if n, e := db.UnreadDiscussions(); e != nil || n != 0 {
		t.Fatal("reply still unread", n, e)
	}
}

func TestCorrectionKeepsArticle(t *testing.T) {
	s, _, _, _ := boardFixture(t)
	p := editorial.Defaults()
	p.Sources = []string{source}
	if _, err := s.Preferences(p, false); err != nil {
		t.Fatal(err)
	}
	st, err := s.Publish(sample(6))
	if err != nil {
		t.Fatal(err)
	}
	e, d, _ := sample(7)
	d.CorrectionOf = st.ID
	for range 2 {
		if err := s.correct(e, d); err != nil {
			t.Fatal(err)
		}
	}
	detail, err := s.Detail(Target{Kind: contract.Post, ID: st.ID})
	if err != nil || len(detail.Comments.Threads) != 1 || detail.Comments.Threads[0].Comments[0].Role != domain.CommentExecutor {
		t.Fatal("lost correction", err)
	}
	for _, motif := range []string{"cache", "voice", "git"} {
		p, large, err := preparePreview(Artwork{Relation: motif, Alt: "Illustrated relationship"}, "story")
		if err != nil || !decodable(large, p.Digest) || p.Small == "" {
			t.Fatal(motif, err)
		}
	}
}
