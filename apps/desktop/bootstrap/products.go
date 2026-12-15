package bootstrap

import (
	"net/http"
	"net/url"
	"strconv"

	"orb.local/core/editorial"
	"orb.local/core/goal"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/runtime"
)

// Require the destination to understand this intent before sending it.
// An older daemon may treat ordinary discussion as a work request.
func (s *liveSurfaces) supports(product string) error {
	var versions map[string]int
	if err := s.do(http.MethodGet, "/surface/capabilities", nil, &versions); err != nil {
		return err
	}
	if versions[product] != 1 {
		return errOffline
	}
	return nil
}

func (s *liveSurfaces) Stories(mode, cursor string) (editorial.Page, error) {
	return s.SearchStories(mode, cursor, "")
}
func (s *liveSurfaces) SearchStories(mode, cursor, query string) (editorial.Page, error) {
	var page editorial.Page
	if cursor == "" {
		if err := s.supports("reader"); err != nil {
			return page, err
		}
	}
	err := s.do(http.MethodGet, "/surface/feed/stories?mode="+url.QueryEscape(mode)+"&cursor="+url.QueryEscape(cursor)+"&q="+url.QueryEscape(query), nil, &page)
	return page, err
}
func (s *liveSurfaces) Vote(id string, v editorial.Vote) (editorial.Feedback, error) {
	var out editorial.Feedback
	path, err := surfacePath(surface.Post, id, "vote")
	if err == nil {
		err = s.do(http.MethodPut, path, v, &out)
	}
	return out, err
}
func (s *liveSurfaces) Preferences(p editorial.Profile, reset bool) (editorial.Profile, error) {
	var out editorial.Profile
	if p.Instructions != "" || p.Action != "" {
		if err := s.supports("readerInstructions"); err != nil {
			return out, err
		}
	}
	path := "/surface/feed/preferences"
	if reset {
		path += "?reset=1"
	}
	err := s.do(http.MethodPut, path, p, &out)
	return out, err
}
func (s *liveSurfaces) Receipts(ids []string, through map[string]uint64) error {
	return s.do(http.MethodPost, "/surface/feed/receipts", map[string]any{"ids": ids, "through": through}, nil)
}
func (s *liveSurfaces) Board(id string, revision int64) (goal.Board, error) {
	var out goal.Board
	path, err := surfacePath(surface.Goal, id, "board")
	if err == nil {
		if revision > 0 {
			path += "?revision=" + strconv.FormatInt(revision, 10)
		}
		err = s.do(http.MethodGet, path, nil, &out)
	}
	return out, err
}
func (s *liveSurfaces) ChangeBoard(id string, c goal.Change) (goal.Board, error) {
	var out goal.Board
	path, err := surfacePath(surface.Goal, id, "commands")
	if err == nil {
		err = s.do(http.MethodPost, path, c, &out)
	}
	return out, err
}
func (s *liveSurfaces) Discuss(t runtime.SurfaceTarget, d runtime.Discussion) error {
	product := "boards"
	if t.Kind == surface.Post {
		product = "reader"
	}
	if err := s.supports(product); err != nil {
		return err
	}
	path, err := surfacePath(t.Kind, t.ID, "comments")
	if err != nil {
		return err
	}
	return s.do(http.MethodPost, path, d, nil)
}
func (s *liveSurfaces) Actions() (runtime.ActionIndex, error) {
	var out runtime.ActionIndex
	if err := s.supports("actions"); err != nil {
		return out, err
	}
	err := s.do(http.MethodGet, "/surface/actions?compact=1", nil, &out)
	return out, err
}

func (s *liveSurfaces) ResultBody(id, receipt string) (string, error) {
	var body string
	err := s.do(http.MethodGet, "/surface/results?goal="+url.QueryEscape(id)+"&receipt="+url.QueryEscape(receipt), nil, &body)
	return body, err
}
