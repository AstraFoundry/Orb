package runtime

import (
	"crypto/rand"
	"slices"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/goal"
	"orb.local/core/surface"
)

type LoadStatus struct {
	Loading  bool
	Stale    bool
	Revision uint64
}
type StorySearch interface {
	SearchStories(mode, cursor, query string) (editorial.Page, error)
}
type ReaderState struct {
	Query string
	LoadStatus
	Mode     string
	Page     editorial.Page
	Open     string
	Article  *SurfaceDetail
	Incoming bool
}
type ActionIndex struct {
	Selected *SurfaceDetail    `json:"-"`
	Pending  []SurfaceDetail   `json:"pending"`
	Notices  []domain.FeedItem `json:"notices"`
	Results  []goal.Result     `json:"results"`
	Legacy   []SurfaceSummary  `json:"legacy"`
}
type Discussion struct {
	SetNext        bool   `json:"setNext,omitempty"`
	Text           string `json:"text"`
	RequestID      string `json:"requestId"`
	ParentID       string `json:"parentId,omitempty"`
	BlockID        string `json:"blockId,omitempty"`
	Quote          string `json:"quote,omitempty"`
	CardID         string `json:"cardId,omitempty"`
	AnchorRevision int64  `json:"anchorRevision,omitempty"`
	Delegate       bool   `json:"delegate,omitempty"`
}
type ReaderProvider interface {
	Stories(mode, cursor string) (editorial.Page, error)
	Vote(id string, v editorial.Vote) (editorial.Feedback, error)
	Preferences(p editorial.Profile, reset bool) (editorial.Profile, error)
	Receipts(ids []string, through map[string]uint64) error
}

// ExpandResult loads only the selected receipt. The caller owns its view
// cache and must bind a late response to the original receipt identity.
func (s *Store) ExpandResult(id string, r goal.Result, receive func(string)) {
	if !r.Managed {
		receive(r.Body)
		return
	}
	p, ok := s.Surfaces.(ResultProvider)
	if !ok {
		return
	}
	go func() {
		body, err := p.ResultBody(id, r.ID)
		if err != nil {
			s.Notice(Notice{Text: s.Copy().Text("work.failed"), Type: "error"})
			return
		}
		s.Apply(func() { receive(body) })
	}()
}

type ResultProvider interface {
	ResultBody(id, receipt string) (string, error)
}
type BoardProvider interface {
	Board(id string, revision int64) (goal.Board, error)
	ChangeBoard(id string, c goal.Change) (goal.Board, error)
}
type DiscussionProvider interface {
	Discuss(t SurfaceTarget, d Discussion) error
}
type ActionProvider interface{ Actions() (ActionIndex, error) }

func (s *Store) Discuss(t SurfaceTarget, d Discussion) error {
	if p, ok := s.Surfaces.(DiscussionProvider); ok {
		if d.RequestID == "" {
			d.RequestID = rand.Text()
		}
		return p.Discuss(t, d)
	}
	if d.Delegate || d.CardID != "" {
		return surface.ErrInvalid
	}
	return s.Surfaces.PostComment(t.Kind, t.ID, d.Text, d.ParentID, d.BlockID, d.Quote)
}

// Status and projections are only changed on the main thread. A late
// response can never replace a newer route, error or permission change.
func (s *Store) RefreshReader(mode string, more bool) {
	p, ok := s.Surfaces.(ReaderProvider)
	if !ok {
		return
	}
	if mode == "" {
		mode = "for-you"
	}
	cursor := ""
	if more && mode == s.Reader.Mode {
		cursor = s.Reader.Page.Cursor
		if cursor == "" {
			return
		}
	}
	s.Reader.Revision++
	version := s.Reader.Revision
	query := s.Reader.Query
	s.Reader.Loading = true
	go func() {
		var page editorial.Page
		var err error
		if sp, ok := p.(StorySearch); ok {
			page, err = sp.SearchStories(mode, cursor, query)
		} else {
			page, err = p.Stories(mode, cursor)
		}
		s.Dispatch(func() {
			if s.Reader.Revision != version {
				return
			}
			s.Reader.Loading = false
			s.Reader.Stale = err != nil
			if err == nil {
				if cursor != "" {
					page.Stories = slices.Concat(s.Reader.Page.Stories, page.Stories)
				}
				if s.Reader.Page.Profile.Revision != page.Profile.Revision {
					s.Reader.Open = ""
					s.Reader.Article = nil
				}
				s.Reader.Mode = mode
				s.Reader.Page = page
				s.Reader.Incoming = false
			}
			s.invalidate()
			if s.OnReader != nil {
				s.OnReader()
			}
		})
	}()
}

func (s *Store) RefreshActions() {
	p, ok := s.Surfaces.(ActionProvider)
	if !ok {
		return
	}
	s.ActionsStatus.Revision++
	version := s.ActionsStatus.Revision
	s.ActionsStatus.Loading = true
	go func() {
		index, err := p.Actions()
		if t := s.SurfaceFocus(); err == nil && t.Kind == surface.Post && t.ID != "" && !strings.HasPrefix(t.ID, "story-") {
			if d, e := s.Surfaces.GetDetail(t.Kind, t.ID); e == nil {
				index.Selected = &d
			}
		}
		s.Dispatch(func() {
			if version != s.ActionsStatus.Revision {
				return
			}
			s.ActionsStatus.Loading = false
			s.ActionsStatus.Stale = err != nil
			if err == nil {
				s.Actions = index
				if s.OnSurfaces != nil && s.SurfaceFocus().Kind == surface.Post && !strings.HasPrefix(s.SurfaceFocus().ID, "story-") && s.SurfaceFocus().ID != "" {
					s.OnSurfaces()
				}
			}
			s.invalidate()
		})
	}()
}
func (s *Store) RefreshGoals() {
	if s.Surfaces == nil {
		return
	}
	s.GoalsStatus.Revision++
	version := s.GoalsStatus.Revision
	s.GoalsStatus.Loading = true
	go func() {
		snap, err := loadGoals(s.Surfaces)
		s.Dispatch(func() {
			if version != s.GoalsStatus.Revision {
				return
			}
			s.GoalsStatus.Loading = false
			s.GoalsStatus.Stale = err != nil
			if err == nil {
				s.Surface = snap
			}
			s.invalidate()
			if s.OnSurfaces != nil {
				s.OnSurfaces()
			}
		})
	}()
}
func loadGoals(p SurfaceProvider) (SurfaceSnapshot, error) {
	snap := SurfaceSnapshot{Details: map[SurfaceTarget]SurfaceDetail{}}
	goals, err := p.ListGoals()
	if err != nil {
		return snap, err
	}
	snap.Goals = goals
	archived, err := p.ListArchived(surface.Goal)
	if err != nil {
		return snap, err
	}
	snap.Archived = archived
	for _, g := range goals {
		d, err := p.GetDetail(surface.Goal, g.ID)
		if err != nil {
			return snap, err
		}
		snap.Details[g.SurfaceTarget] = d
	}
	if ps, ok := p.(ProjectSource); ok {
		projects, err := ps.ListProjects()
		if err != nil {
			return snap, err
		}
		snap.Projects = projects
	}
	return snap, nil
}

// ActionItems removes notices that are already represented by the owner's
// question. An answer always goes through that owner's original handler.
func (s *Store) ActionItems() []domain.FeedItem {
	used := map[domain.FeedID]bool{}
	for _, d := range s.Actions.Pending {
		if key, ok := strings.CutPrefix(d.TopicKey, "feed:"); ok {
			used[domain.FeedID(key)] = true
		}
		if key, ok := strings.CutPrefix(d.TopicKey, "plugin:"); ok {
			for _, item := range s.State.Feed {
				if string(item.Plugin) == key {
					used[item.ID] = true
				}
			}
		}
	}
	var out []domain.FeedItem
	for _, item := range slices.Concat(s.State.Feed, s.Actions.Notices) {
		if used[item.ID] || !item.ResolvedAt.IsZero() || strings.HasPrefix(string(item.ID), "goalperm:") {
			continue
		}
		if item.SessionID != "" && item.Kind == domain.FeedNeedsYou {
			if _, _, ok := s.GoalOfSession(item.SessionID); ok {
				continue
			}
		}
		if len(item.Actions) == 0 && item.Kind != domain.FeedNeedsYou {
			continue
		}
		used[item.ID] = true
		out = append(out, item)
	}
	return out
}
func (s *Store) HomeBadge() int {
	if _, ok := s.Surfaces.(ActionProvider); !ok {
		return 0
	}
	return len(s.ActionItems()) + len(s.Actions.Pending)
}
