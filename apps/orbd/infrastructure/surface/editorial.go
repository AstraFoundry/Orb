package surface

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	contract "orb.local/core/surface"
)

type Observation struct {
	CorrectionOf                                                               string
	Subject, Title, Summary, Topic, Quote, Why, Analysis, Limit, Relation, Alt string
	Timely                                                                     bool
}
type Evidence struct {
	Source, Text, Author string
	At                   time.Time
}
type readingCursor struct {
	mode, query string
	revision    int64
	validUntil  time.Time
	remaining   []editorial.Story
}

func (s *Store) Publish(e Evidence, d Observation, art Artwork) (editorial.Story, error) {
	return s.publishEdition(e, d, art, nil)
}
func (s *Store) publishEdition(e Evidence, d Observation, art Artwork, snap *editorial.Snapshot) (editorial.Story, error) {
	var st editorial.Story
	db := s.options.Journal
	if db == nil {
		return st, editorial.ErrUnavailable
	}
	for _, v := range []string{d.Subject, d.Title, d.Summary, d.Topic, d.Quote, d.Why, d.Analysis, d.Limit, e.Author} {
		if strings.TrimSpace(v) == "" || len(v) > 12000 {
			return st, editorial.ErrInvalid
		}
	}
	if strings.TrimSpace(d.Title) == strings.TrimSpace(d.Summary) || e.At.IsZero() || e.At.After(time.Now().Add(time.Minute)) || len([]rune(d.Quote)) < 8 || len([]rune(d.Quote)) > 500 || !strings.Contains(e.Text, d.Quote) || d.Title == art.Alt || len(d.Title) > 512 || len(d.Summary) > 1500 || d.Analysis == d.Quote {
		return st, editorial.ErrInvalid
	}
	p, err := db.Profile()
	if err != nil {
		return st, err
	}
	id := "story-" + editorial.Key(d.Subject)
	st = editorial.Story{ID: id, Subject: editorial.Key(d.Subject), Title: d.Title, Summary: d.Summary, Topic: d.Topic, Quote: d.Quote, Why: d.Why, Author: e.Author, Source: e.Source, At: time.Now().UTC(), SourceAt: e.At, Timely: d.Timely}
	if !p.Visible(st) || p.Paused {
		return st, editorial.ErrUnavailable
	}
	if _, err = db.Story(id); err == nil {
		return st, editorial.ErrConflict
	} else if !errors.Is(err, editorial.ErrUnavailable) {
		return st, err
	}
	preview, large, err := preparePreview(art, id)
	if err != nil {
		return st, err
	}
	st.Preview = preview
	target := Target{Kind: contract.Post, ID: id}
	doc := eventDocument(ComposeEvent{TopicKey: id, Kind: domain.PostBrief, Rank: domain.FeedQuiet, Headline: d.Title, Text: d.Summary, Why: d.Why})
	for _, text := range []string{d.Quote, d.Analysis, d.Limit, e.Source} {
		doc.Blocks = append(doc.Blocks, contract.Block{Tag: "p", Text: text})
	}
	data, err := contract.Serialize(doc)
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if snap != nil {
		current, err := db.Profile()
		if err != nil {
			return st, err
		}
		if !snap.Current(current, time.Now()) {
			return st, editorial.ErrUnavailable
		}
	}
	if !contract.ValidAssetPath(preview.Asset) || len(large) > maxAssetBytes {
		return st, editorial.ErrInvalid
	}
	if err = s.writeAsset(target, preview.Asset, large); err != nil {
		return st, err
	}
	if _, err = s.createDocument(target, data); errors.Is(err, contract.ErrConflict) {
		// Resume an interrupted publication only for the same document.
		prior, readErr := s.detail(target)
		if readErr != nil {
			return st, readErr
		}
		actual, readErr := contract.Serialize(prior.Document)
		if readErr != nil {
			return st, readErr
		}
		parsed, readErr := contract.Parse(data)
		if readErr != nil {
			return st, readErr
		}
		wanted, readErr := contract.Serialize(parsed)
		if readErr != nil {
			return st, readErr
		}
		if !bytes.Equal(actual, wanted) {
			return st, editorial.ErrConflict
		}
	} else if err != nil {
		return st, err
	}
	if err = db.PublishEdition(st, editorial.Key(e.Text), snap); err != nil {
		return st, err
	}
	return st, s.emitStories()
}
func (s *Store) emitStories() error {
	return s.options.Journal.DrainSurfaceEvents("story", func(id string, rev int64) {
		s.publish(Update{Target: Target{Kind: contract.Post, ID: id}, Type: "feed.updated", Revision: rev})
	})
}
func (s *Store) isStory(t Target) bool {
	return t.Kind == contract.Post && s.options.Journal != nil && strings.HasPrefix(t.ID, "story-")
}
func (s *Store) checkStory(t Target) error {
	if s.isStory(t) {
		_, err := s.options.Journal.Story(t.ID)
		return err
	}
	return nil
}
func (s *Store) preview(st *editorial.Story) bool {
	p := &st.Preview
	small, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.Small, "data:image/jpeg;base64,"))
	if err == nil && decodable(small, p.SmallDigest) {
		return true
	}
	root, err := s.openTarget(Target{Kind: contract.Post, ID: st.ID}, false)
	if err != nil {
		return false
	}
	defer root.Close()
	data, err := readAsset(root, p.Asset)
	if err != nil || !decodable(data, p.Digest) {
		if p.Kind != "illustration" {
			return false
		}
		fixed, large, err := preparePreview(Artwork{Relation: p.Relation, Alt: p.Alt}, st.ID)
		if err != nil || fixed.Digest != p.Digest {
			return false
		}
		assets, err := openDir(root, "assets", false)
		if err != nil {
			return false
		}
		defer assets.Close()
		if err = atomicWrite(assets, strings.TrimPrefix(p.Asset, "assets/"), large); err != nil {
			return false
		}
		*p = fixed
		return s.options.Journal.RepairSmall(st.ID, p.Small, p.SmallDigest) == nil
	}
	im, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	small, err = rendition(im, 384)
	if err != nil {
		return false
	}
	p.Small = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(small)
	p.SmallDigest = fmt.Sprintf("%x", sha256.Sum256(small))
	return s.options.Journal.RepairSmall(st.ID, p.Small, p.SmallDigest) == nil
}

func (s *Store) Stories(mode, cursor string) (editorial.Page, error) {
	return s.searchStories(mode, cursor, "")
}
func (s *Store) searchStories(mode, cursor, query string) (editorial.Page, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if len(query) > 512 {
		return editorial.Page{}, editorial.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	db := s.options.Journal
	page := editorial.Page{Stories: []editorial.Story{}}
	if db == nil {
		return page, editorial.ErrUnavailable
	}
	if mode == "" {
		mode = "for-you"
	}
	if !slices.Contains([]string{"for-you", "latest", "saved", "discussions"}, mode) {
		return page, editorial.ErrInvalid
	}
	p, err := db.Profile()
	if err != nil {
		return page, err
	}
	page.Profile = p
	c, ok := s.cursors[cursor]
	if cursor == "" {
		stories, err := db.Stories()
		if err != nil {
			return page, err
		}
		now := time.Now()
		signals := editorial.Learn(p, stories, now).Signals
		page.Signals = signals[:min(32, len(signals))]
		if mode == "for-you" {
			plan, err := editorial.Compile(p.Instructions, now)
			if err != nil {
				return page, err
			}
			page.ValidUntil = plan.Expires
			if len(signals) > 0 {
				expiry := signals[len(signals)-1].Expires
				if page.ValidUntil.IsZero() || expiry.Before(page.ValidUntil) {
					page.ValidUntil = expiry
				}
			}
		}
		page.Edition, err = db.Edition(p)
		if err != nil {
			return page, err
		}
		ranked := editorial.Rank(p, stories, mode, now)
		if query != "" {
			ranked = slices.DeleteFunc(ranked, func(st editorial.Story) bool {
				return !strings.Contains(strings.ToLower(strings.Join([]string{st.Title, st.Summary, st.Topic, st.Author, st.Source, st.Quote}, " ")), query)
			})
		}
		c = readingCursor{mode, query, p.Revision, page.ValidUntil, ranked}
	} else if !ok || query != c.query || mode != c.mode || c.revision != p.Revision || !c.validUntil.IsZero() && !time.Now().Before(c.validUntil) {
		return page, editorial.ErrConflict
	}
	page.ValidUntil = c.validUntil
	for len(c.remaining) > 0 && len(page.Stories) < 16 {
		ranked := c.remaining[0]
		c.remaining = c.remaining[1:]
		st, err := db.Story(ranked.ID)
		if errors.Is(err, editorial.ErrUnavailable) {
			continue
		}
		if err != nil {
			return page, err
		}
		if !s.preview(&st) {
			continue
		}
		st.Signals = ranked.Signals
		page.Stories = append(page.Stories, st)
	}
	if len(c.remaining) > 0 {
		if len(s.order) >= 128 {
			delete(s.cursors, s.order[0])
			s.order = s.order[1:]
		}
		if s.cursors == nil {
			s.cursors = make(map[string]readingCursor)
		}
		page.Cursor = rand.Text()
		s.order = append(s.order, page.Cursor)
		s.cursors[page.Cursor] = c
	}
	return page, nil
}
func (s *Store) Preferences(p editorial.Profile, reset bool) (editorial.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.savePreferencesLocked(p, reset)
	if err == nil {
		s.preferencesChanged(next)
		select {
		case s.research <- struct{}{}:
		default:
		}
	}
	return next, err
}
func (s *Store) preferencesChanged(next editorial.Profile) {
	s.cursors = nil
	s.order = nil
	s.publish(Update{Target: Target{Kind: contract.Post, ID: "preferences"}, Type: "feed.updated", Revision: next.Revision})
}
func (s *Server) serveReader(w http.ResponseWriter, r *http.Request, route []string) {
	db := s.Store.options.Journal
	if db == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	var data any
	var err error
	switch {
	case len(route) == 2 && route[1] == "unread" && r.Method == http.MethodGet:
		s.Store.mu.Lock()
		defer s.Store.mu.Unlock()
		data, err = db.UnreadDiscussions()
	case len(route) == 2 && route[1] == "stories" && r.Method == http.MethodGet:
		data, err = s.Store.searchStories(r.URL.Query().Get("mode"), r.URL.Query().Get("cursor"), r.URL.Query().Get("q"))
	case len(route) == 2 && route[1] == "preferences" && r.Method == http.MethodPut:
		var p editorial.Profile
		if err = decodeRequest(w, r, &p, true); err == nil {
			data, err = s.Store.Preferences(p, r.URL.Query().Get("reset") == "1")
		}
	case len(route) == 2 && route[1] == "receipts" && r.Method == http.MethodPost:
		var body struct {
			IDs     []string          `json:"ids"`
			Through map[string]uint64 `json:"through"`
		}
		if err = decodeRequest(w, r, &body, true); err == nil {
			s.Store.mu.Lock()
			defer s.Store.mu.Unlock()
			for _, id := range body.IDs {
				st, e := db.Story(id)
				if e != nil || !s.Store.preview(&st) {
					err = editorial.ErrUnavailable
					break
				}
			}
			for id := range body.Through {
				if _, e := db.Story(id); e != nil {
					err = editorial.ErrUnavailable
					break
				}
			}
			if err == nil {
				err = db.MarkRead(body.IDs, body.Through)
				if err == nil && len(body.Through) > 0 {
					s.Store.publish(Update{Target: Target{Kind: contract.Post, ID: "story-read"}, Type: "read"})
				}
				data = true
			}
		}
	case len(route) == 3 && route[2] == "vote" && r.Method == http.MethodPut:
		var vote editorial.Vote
		if err = decodeRequest(w, r, &vote, true); err == nil {
			s.Store.mu.Lock()
			defer s.Store.mu.Unlock()
			data, err = db.Vote(route[1], vote)
			if err == nil {
				s.Store.publish(Update{Target: Target{Kind: contract.Post, ID: route[1]}, Type: "feedback", Revision: data.(editorial.Feedback).Revision})
			}
		}
	default:
		err = fs.ErrNotExist
	}
	if errors.Is(err, editorial.ErrConflict) {
		writeJSON(w, http.StatusConflict, data)
		return
	}
	writeResult(w, http.StatusOK, data, err)
}

// Corrections stay with the original source, URL, votes and discussion.
// Preserve the initial quotation and make later evidence visible in context.
func (s *Store) correct(e Evidence, d Observation) error {
	return s.correctEdition(e, d, nil)
}
func (s *Store) correctEdition(e Evidence, d Observation, snap *editorial.Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if snap != nil {
		current, err := s.options.Journal.Profile()
		if err != nil {
			return err
		}
		if !snap.Current(current, time.Now()) {
			return editorial.ErrUnavailable
		}
	}
	st, err := s.options.Journal.Story(d.CorrectionOf)
	if err != nil {
		return err
	}
	if e.Source != st.Source || len([]rune(d.Quote)) < 8 || len([]rune(d.Quote)) > 500 || !strings.Contains(e.Text, d.Quote) || strings.TrimSpace(d.Analysis) == "" || len(d.Analysis) > 12000 {
		return editorial.ErrInvalid
	}
	if st.Quote == d.Quote {
		return nil
	}
	id := "correction-" + editorial.Key(d.Quote)
	_, err = s.addComment(Target{Kind: contract.Post, ID: st.ID}, domain.FeedComment{Role: domain.CommentExecutor, AgentID: "orb", ID: id, Text: "“" + d.Quote + "”\n\n" + d.Analysis}, contract.AddCommentOptions{}, "")
	if errors.Is(err, contract.ErrConflict) {
		return nil
	}
	return err
}
