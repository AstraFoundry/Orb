package editorial

import (
	"testing"
	"time"
)

func TestReversiblePreferences(t *testing.T) {
	now := time.Now()
	p := Defaults()
	p.Sources = []string{"https://one.example", "https://two.example"}
	a := Story{ID: "a", Source: p.Sources[0], Topic: "voice", At: now.Add(-time.Hour)}
	b := Story{ID: "b", Source: p.Sources[1], Topic: "compiler", At: now}
	c := Story{ID: "c", Source: p.Sources[0], Topic: "Voice", At: now.Add(-24 * time.Hour)}
	check := func(id string) {
		t.Helper()
		if got := Rank(p, []Story{a, b, c}, "for-you", now); len(got) == 0 || got[0].ID != id {
			t.Fatalf("expected %s, got %+v", id, got)
		}
	}
	check("b")
	c.Participated = true
	check("b")
	var err error
	for _, v := range []int{1, -1, 0} {
		c.Feedback, err = c.Feedback.Apply(Vote{RequestID: "intent", Base: c.Feedback.Revision, Value: v})
		if err != nil {
			t.Fatal(err)
		}
		if v == 1 {
			check("a")
		} else {
			check("b")
		}
	}
	p.Interests = []string{"VOICE"}
	check("a")
	p.MutedSources = []string{c.Source}
	check("b")
	p.Sources = nil
	if len(Rank(p, []Story{a, b, c}, "latest", now)) != 0 {
		t.Fatal("revoked stories survived")
	}
}

func TestInterestPrecisionAndRevocation(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	p := Defaults()
	p.Sources = []string{"https://one.example"}
	p.Interests = []string{"Go", "编译器"}
	var stories []Story
	for i, title := range []string{"Golf", "Ongoing talks", "Goal setting", "Go语言", "Learn GO!", "新编译器发布"} {
		stories = append(stories, Story{ID: title, Title: title, Source: p.Sources[0], Topic: "news", At: now.Add(-time.Duration(i) * time.Hour)})
	}
	ranked := Rank(p, stories, "for-you", now)
	hits := 0
	for _, s := range ranked[:3] {
		if s.ID == stories[3].ID || s.ID == stories[4].ID || s.ID == stories[5].ID {
			hits++
		}
	}
	if hits != 3 {
		t.Errorf("precision@3 = %d/3", hits)
	}
	stories[3].Feedback.Reason = "duplicate"
	stories[4].Topic = "blocked"
	p.MutedTopics = []string{"Blocked"}
	if got := Rank(p, stories, "for-you", now); len(got) != 4 || got[0].ID != stories[5].ID {
		t.Error("suppression or ranking failed")
	}
	p.MutedSources = p.Sources
	if len(Rank(p, stories, "for-you", now)) != 0 {
		t.Error("muted source visible")
	}
}
