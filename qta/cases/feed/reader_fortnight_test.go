package feed

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"orb.local/core/editorial"
	"orb.local/orbd/infrastructure/store"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A reader changes interests halfway through two weeks and removes a source.
// Goal: Keep the first three recommendations relevant, fresh and eligible across restarts.
// Flow:
// 1. Start an isolated journal with three sources and one interest.
// 2. Reopen daily, publish nine stories, rank, read and leave feedback. Expected: fresh topic hits beat newer distractors, even after the switch.
// 3. Restart after the last day and check saved and suppressed items. Expected: bookmarks survive and removed sources stay out.
// Value: The scorer must respond to changing intent without relying on an empty history.
func TestReaderFortnight(t *testing.T) {
	catalog.Bind(t, "feed.reader-fortnight")
	qt.Step(t, "Start an isolated journal with three sources and one interest.")
	dir := t.TempDir()
	open := func() *store.Store {
		db, err := store.Open(dir)
		qt.NoError(t, "open journal", err)
		if err != nil {
			t.FailNow()
		}
		return db
	}
	db := open()
	t.Cleanup(func() {
		if db != nil {
			qt.NoError(t, "close journal", db.Close())
		}
	})
	restart := func() { qt.NoError(t, "close before next visit", db.Close()); db = open() }
	p := editorial.Defaults()
	const removed = "https://c.example.org"
	p.Sources = []string{"https://a.example.org", "https://b.example.org", removed}
	p.Interests = []string{"Go"}
	p, err := db.SetProfile(p, false)
	qt.NoError(t, "save initial interest", err)
	qt.Step(t, "Reopen daily, publish nine stories, rank, read and leave feedback.")
	first := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	var hits, fresh, repeats int
	var saved, duplicate string
	for day := 1; day <= 14; day++ {
		restart()
		now := first.AddDate(0, 0, day-1)
		p, err = db.Profile()
		qt.NoError(t, "reload preferences", err)
		target := "systems"
		if day >= 8 {
			target = "astronomy"
		}
		if day == 8 || day == 11 {
			if day == 8 {
				p.Interests = []string{"orbit"}
			} else {
				p.Sources = p.Sources[:2]
			}
			p, err = db.SetProfile(p, false)
			qt.NoError(t, "persist new preference", err)
		}
		for i := 0; i < 9; i++ {
			id := fmt.Sprintf("story-%02d-%d", day, i)
			group := i / 3
			st := editorial.Story{ID: id, Subject: id, At: now.Add(time.Duration(i-9) * time.Minute),
				Source: p.Sources[i%len(p.Sources)], Author: fmt.Sprintf("author-%d", i%3),
				Topic:   []string{"systems", "astronomy", "other"}[group],
				Title:   []string{"Go runtime", "Low orbit", "Golf or orbital mechanics"}[group] + " " + id,
				Preview: editorial.Preview{Small: "preview", Digest: editorial.Key(id)}}
			qt.NoError(t, "publish "+id, db.PublishStory(st, editorial.Key(id)))
		}
		all, err := db.Stories()
		qt.NoError(t, "list retained history", err)
		qt.Equal(t, "history size", len(all), 9*day)
		ranked := editorial.Rank(p, all, "for-you", now)
		if len(ranked) < 3 {
			t.Fatal("missing top three recommendations")
		}
		for _, item := range ranked {
			qt.True(t, "no duplicate or revoked result", item.ID != duplicate && (day < 11 || item.Source != removed))
		}
		var seen []string
		for _, item := range ranked[:3] {
			if item.Topic == target {
				hits++
			}
			if now.Sub(item.At) < 24*time.Hour {
				fresh++
			}
			if !item.Feedback.SeenAt.IsZero() {
				repeats++
			}
			seen = append(seen, item.ID)
		}
		qt.NoError(t, "record exposures", db.MarkRead(seen, nil))
		if day == 1 {
			saved, duplicate = "story-01-0", "story-01-1"
			bookmark := true
			_, err = db.Vote("story-01-2", editorial.Vote{RequestID: "save-revoked", Saved: &bookmark})
			qt.NoError(t, "save from a source that will be revoked", err)
			_, err = db.Vote(saved, editorial.Vote{RequestID: "save", Saved: &bookmark})
			qt.NoError(t, "save from a retained source", err)
			_, err = db.Vote(saved, editorial.Vote{RequestID: "like", Base: 1, Value: 1})
			qt.NoError(t, "like initial topic", err)
			_, err = db.Vote(duplicate, editorial.Vote{RequestID: "duplicate", Value: -1, Reason: "duplicate"})
			qt.NoError(t, "suppress a duplicate", err)
		}
	}
	t.Logf("42 slots: %d target hits, %d fresh, %d seen", hits, fresh, repeats)
	qt.Equal(t, "top-three interest hits", hits, 42)
	qt.Equal(t, "top-three younger than one day", fresh, 42)
	qt.Equal(t, "repeated exposures", repeats, 0)
	qt.Step(t, "Restart after the last day and check saved and suppressed items.")
	restart()
	p, err = db.Profile()
	qt.NoError(t, "reload final profile", err)
	qt.True(t, "revocation persisted", !slices.Contains(p.Sources, removed))
	all, err := db.Stories()
	qt.NoError(t, "load articles", err)
	bookmarks := editorial.Rank(p, all, "saved", first.AddDate(0, 0, 14))
	qt.True(t, "one eligible saved item", len(bookmarks) == 1 && bookmarks[0].ID == saved && !bookmarks[0].Feedback.SeenAt.IsZero())
}
