package account

import "orb.local/desktop/infrastructure/oauthloopback"

func newPKCE() (verifier, challenge string, err error) { return oauthloopback.NewPKCE() }

func newState() (string, error) { return oauthloopback.NewState() }

func matchState(expected, got string) error {
	if !oauthloopback.MatchState(expected, got) {
		return ErrStateMismatch
	}
	return nil
}
