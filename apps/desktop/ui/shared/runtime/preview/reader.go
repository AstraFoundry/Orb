package preview

import (
	"encoding/base64"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/goal"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Preview stories are illustrative data, never seeded in the live reader.
func (s *Surfaces) seedReader(zh bool, now time.Time) {
	lang := "en"
	if zh {
		lang = "zh-Hans"
	}
	labels := copy.ProductLabels(lang, "reader")
	s.profile = editorial.Defaults()
	for i, name := range []string{"Cache", "Voice", "Git"} {
		key := strings.ToLower(name)
		data, err := editorial.Motif(key)
		if err != nil {
			panic(err)
		}
		src := "https://example.org/" + key
		s.profile.Sources = append(s.profile.Sources, src)
		at := now.Add(-[]time.Duration{12, 38, 75}[i] * time.Minute)
		title, summary := labels["sample"+name], labels["sample"+name+"Body"]
		id := "story-" + key
		st := editorial.Story{ID: id, Subject: key, Title: title, Summary: summary, Topic: name, Source: src, At: at, SourceAt: at, Quote: summary, Author: labels["author"+name], Why: labels["discovery"], Preview: editorial.Preview{Alt: labels["sample"+name+"Alt"], Credit: "Orb", Kind: "illustration", Small: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), Fit: "contain"}}
		s.stories = append(s.stories, st)
		t := runtime.PostTarget(id)
		s.entries[t] = &entry{summary: runtime.SurfaceSummary{SurfaceTarget: t, Headline: title, UpdatedAt: at}, doc: surface.Document{Kind: surface.Post, Blocks: []surface.Block{{ID: "title", Tag: "headline", Text: title}, {ID: "summary", Tag: "p", Text: summary}}}}
	}
}
func (s *Surfaces) Stories(mode, cursor string) (editorial.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []editorial.Story
	for _, st := range s.stories {
		e := s.entries[runtime.PostTarget(st.ID)]
		if !e.deletedAt.IsZero() {
			continue
		}
		st.Comments = int(e.comments.Snapshot)
		st.Participated = st.Comments > 0
		list = append(list, st)
	}
	return editorial.Page{Signals: editorial.Learn(s.profile, list, time.Now()).Signals, Profile: s.profile, Stories: editorial.Rank(s.profile, list, mode, time.Now())}, nil
}
func (s *Surfaces) Vote(id string, v editorial.Vote) (editorial.Feedback, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, st := range s.stories {
		if st.ID == id {
			next, err := st.Feedback.Apply(v)
			s.stories[i].Feedback = next
			return next, err
		}
	}
	return editorial.Feedback{}, editorial.ErrInvalid
}
func (s *Surfaces) Preferences(p editorial.Profile, reset bool) (editorial.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.profile.Edit(p, reset)
	if err != nil {
		return s.profile, err
	}
	if reset {
		for i := range s.stories {
			f := &s.stories[i].Feedback
			f.Vote = 0
			f.Reason = ""
			f.VotedAt = time.Time{}
			f.Revision++
		}
	}
	s.profile = next
	return next, nil
}
func (s *Surfaces) Receipts(ids []string, through map[string]uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, st := range s.stories {
		if n, ok := through[st.ID]; ok {
			s.stories[i].Feedback.ReadThrough = n
		}
		for _, id := range ids {
			if st.ID == id {
				s.stories[i].Feedback.SeenAt = time.Now()
			}
		}
	}
	return nil
}
func previewBoard(d runtime.SurfaceDetail) *goal.Board {
	if d.Kind != surface.Goal {
		return nil
	}
	g := domain.Goal{ID: domain.GoalID(d.ID), Title: d.Headline, Brief: d.Why(), Status: d.Status}
	if d.Tasks != nil {
		g.Tasks = d.Tasks.Tasks
	}
	b := &goal.Board{UpdatedAt: d.UpdatedAt}
	b.Project(g)
	b.Revision = 1
	return b
}
