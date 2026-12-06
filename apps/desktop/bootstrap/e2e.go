package bootstrap

import (
	"os"
	"slices"

	"orb.local/core/domain"
)

// closeWindowDuringTest closes only the main window when recorded work reaches
// a mounted agent. The host must stay connected to play the ensuing result.
func (a *App) closeWindowDuringTest() {
	agent := os.Getenv("ORB_E2E_CLOSE_WINDOW")
	if os.Getenv("ORB_IT") != "1" || agent == "" {
		return
	}
	closed := false
	a.store.Watch(func() {
		if closed || a.main == nil {
			return
		}
		state := a.store.State
		for _, session := range state.Sessions {
			if string(session.AgentID) == agent && session.Status == domain.SessionWorking {
				a.closeTestWindow(&closed)
				return
			}
		}
		for _, receipt := range state.Tasks {
			if !receipt.State.Terminal() && slices.Contains(receipt.Agents, agent) {
				a.closeTestWindow(&closed)
				return
			}
		}
	})
}

func (a *App) closeTestWindow(closed *bool) {
	*closed = true
	a.main.OnClosed(func() { a.opts.Log.Info("recorded speech test main window closed") })
	a.main.Close()
}
