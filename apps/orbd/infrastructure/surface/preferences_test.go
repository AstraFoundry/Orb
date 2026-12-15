package surface

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/editorial"
	"orb.local/core/llm"
)

func TestSelectionInvalidationAndLateRevocation(t *testing.T) {
	s, db, _, _ := boardFixture(t)
	p := editorial.Defaults()
	p.Sources = []string{source}
	p.Instructions = "- focus: devices\n- style: old"
	save := func() {
		t.Helper()
		var err error
		p, err = s.Preferences(p, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	ev, d, a := sample(9)
	d.Relation, d.Alt = a.Relation, a.Alt
	calls, fetches := 0, 0
	var captured string
	research := Research{Store: s, Language: func() string { return "en" }, Fetch: func(context.Context, string) (string, error) { fetches++; return ev.Text, nil },
		Model: modelFunc(func(_ context.Context, r llm.Request) (<-chan llm.Delta, error) {
			calls++
			if len(r.Tools) != 0 {
				t.Fatal("tools leaked")
			}
			captured = r.Messages[1].Content
			text := "{}"
			if calls >= 2 {
				if calls == 2 {
					p.Paused = true
					save()
				}
				data, _ := json.Marshal(d)
				text = string(data)
			}
			out := make(chan llm.Delta, 1)
			out <- llm.Delta{Done: true, Text: text}
			close(out)
			return out, nil
		})}
	scan := func() {
		t.Helper()
		if err := research.Scan(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	scan()
	scan()
	if calls != 1 || fetches != 1 {
		t.Fatalf("first scan %d/%d", calls, fetches)
	}
	p.Instructions = "- focus: devices\n- style: brief"
	p.Action = "refresh"
	save()
	scan()
	if calls != 1 || fetches != 2 {
		t.Fatal("style change redrafted")
	}
	p.Instructions = "- focus: transfers\n- style: brief"
	p.Action = "refresh"
	save()
	scan()
	if calls != 2 || strings.Contains(captured, "devices") || !strings.Contains(captured, "brief") {
		t.Fatalf("wrong effective content (%d)", calls)
	}
	if all, err := db.Stories(); err != nil || len(all) > 0 {
		t.Fatal("stale draft published", err)
	}
	p.Paused = false
	save()
	scan()
	if calls != 3 {
		t.Fatal("missed retry", calls)
	}
	page, err := s.Stories("for-you", "")
	if err != nil || len(page.Stories) != 1 || page.Edition.Outcome != "published" {
		t.Fatal("missing edition", err)
	}
	p.Instructions = "- focus: new"
	p.Action = "refresh"
	save()
	scan()
	if calls != 3 {
		t.Fatal("republished accepted fingerprint")
	}
	old, err := db.ReaderSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	p.Sources = nil
	save()
	st := page.Stories[0]
	st.ID = "other"
	st.Subject = "other"
	if !errors.Is(db.PublishEdition(st, "other", &old), editorial.ErrUnavailable) {
		t.Fatal("transaction accepted revoked grant")
	}
	if err := db.FinishCheck(old, source, "late", "published"); err != nil {
		t.Fatal(err)
	}
	if key, _, err := db.LastCheck(source); key != "" || err != nil {
		t.Fatal("stale run restored deleted metadata")
	}
}

func TestVoteSnapshotIgnoresStoryAge(t *testing.T) {
	p := editorial.Defaults()
	p.Sources = []string{source}
	p.History = []string{"private old instructions"}
	at := time.Now()
	all := []editorial.Story{{ID: "old", At: at.AddDate(-1, 0, 0), Topic: "Audio", Source: source, Feedback: editorial.Feedback{Vote: 1, VotedAt: at}}}
	for i := range 45 {
		all = append(all, editorial.Story{ID: string(rune('a' + i)), At: at, Topic: "Music", Source: source, Feedback: editorial.Feedback{Vote: 1, VotedAt: at.Add(-time.Hour)}})
	}
	data, err := contextFor(editorial.Snapshot{Profile: p, Stories: all, At: at}, source, "en", "public evidence")
	if err != nil || !strings.Contains(string(data), `"audio":0.6`) || strings.Contains(string(data), "private old") {
		t.Fatal("mis-scoped profile", err)
	}
}

func TestReaderCursorExpiresWithRule(t *testing.T) {
	s, _, _, _ := boardFixture(t)
	p := editorial.Defaults()
	p.Sources = []string{source}
	until := time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	p.Instructions = "- only: transfers | until=" + until.Format(time.RFC3339)
	p, err := s.Preferences(p, false)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Stories("for-you", "")
	if err != nil || !page.ValidUntil.Equal(until) {
		t.Fatal(page.ValidUntil, err)
	}
	s.cursors = map[string]readingCursor{"expired": {mode: "for-you", revision: p.Revision, validUntil: time.Now().Add(-time.Minute)}}
	if _, err = s.Stories("for-you", "expired"); !errors.Is(err, editorial.ErrConflict) {
		t.Fatal("stale cursor accepted", err)
	}
	latest, err := s.Stories("latest", "")
	if err != nil || !latest.ValidUntil.IsZero() {
		t.Fatal("chronology depended on instructions", err)
	}
}
