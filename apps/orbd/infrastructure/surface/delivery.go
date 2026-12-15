package surface

import (
	contract "orb.local/core/surface"
	"strings"
)

// Persist the exact intent with the human comment. A retry cannot upgrade a
// discussion to work or change its anchor. Claim before task admission, and
// release only after a definite failure so an unknown outcome never replays.
type commentDelivery struct {
	Fingerprint string `json:"fingerprint"`
	Claimed     bool   `json:"claimed"`
}

func (s *Store) retryComment(t Target, id, fingerprint string) (contract.Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkStory(t); err != nil {
		return contract.Comment{}, err
	}
	root, err := s.openTarget(t, false)
	if err != nil {
		return contract.Comment{}, err
	}
	defer root.Close()
	var state diskComments
	if err := readState(root, "comments.json", &state); err != nil {
		return contract.Comment{}, err
	}
	if state.Deliveries[id].Fingerprint == fingerprint {
		for _, th := range state.Threads {
			for _, c := range th.Comments {
				if c.ID == id {
					return c, nil
				}
			}
		}
	}
	return contract.Comment{}, contract.ErrConflict
}
func (s *Store) claimComment(t Target, id, fingerprint string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(t, false)
	if err != nil {
		return false, err
	}
	defer root.Close()
	var state diskComments
	if err := readState(root, "comments.json", &state); err != nil {
		return false, err
	}
	intent, ok := state.Deliveries[id]
	if !ok || fingerprint != "" && intent.Fingerprint != fingerprint {
		return false, contract.ErrConflict
	}
	if intent.Claimed == (fingerprint != "") {
		return false, nil
	}
	intent.Claimed = fingerprint != ""
	state.Deliveries[id] = intent
	return true, writeState(root, "comments.json", state)
}
func (s *Store) retryDelivery(t Target, id string) error {
	if !strings.HasPrefix(id, "human-") {
		return nil
	}
	_, err := s.claimComment(t, id, "")
	return err
}
