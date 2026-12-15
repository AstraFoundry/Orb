package surface

import (
	"orb.local/core/domain"
	"orb.local/core/goal"
	contract "orb.local/core/surface"
)

type Actions struct {
	Pending []Detail          `json:"pending"`
	Notices []domain.FeedItem `json:"notices"`
	Results []goal.Result     `json:"results"`
	Legacy  []Summary         `json:"legacy"`
}

func (s *Store) ActionsChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publish(Update{Type: "action.updated"})
}

// Read owner state without relying on a reader page, polling window, or a
// duplicate answer store. Legacy asks retain their original answer handler.
func (s *Server) actions() (Actions, error) {
	var index Actions
	if s.Notices != nil {
		for _, item := range s.Notices() {
			if item.ResolvedAt.IsZero() {
				index.Notices = append(index.Notices, item)
			}
		}
	}
	db := s.Store.options.Journal
	if db != nil {
		results, err := db.HomeResults("local")
		if err != nil {
			return index, err
		}
		index.Results = results
	}
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	for _, kind := range []contract.Kind{contract.Goal, contract.Post} {
		items, err := s.Store.list(kind)
		if err != nil {
			return index, err
		}
		if kind == contract.Post {
			index.Legacy = items
		}
		for _, item := range items {
			d, err := s.Store.detail(item.Target)
			if err != nil {
				return index, err
			}
			if hasPending(d) {
				index.Pending = append(index.Pending, d)
			}
		}
	}
	return index, nil
}
