package runtime

import (
	"sync"

	"orb.local/core/application"
)

// Lifecycle is the daemon side of a packaged update. The host asks it to exit
// only when the voice session is closed and every task is finished.
type Lifecycle struct {
	engine *engine
	exit   func()
	once   sync.Once
}

// BindLifecycle returns the shutdown gate for the engine Open just started.
// exit cancels the process after the host has been told the daemon is idle.
func BindLifecycle(orb application.Orb, exit func()) *Lifecycle {
	engine, ok := orb.(*engine)
	if !ok || exit == nil {
		return nil
	}
	return &Lifecycle{engine: engine, exit: exit}
}

// PrepareShutdown closes admission. It returns true when the daemon is idle
// and will keep admission closed until Exit. It returns false when a voice
// session or a non-terminal task is still live; admission is open again then.
func (l *Lifecycle) PrepareShutdown() bool {
	if l == nil || l.engine == nil {
		return false
	}
	return l.engine.prepareShutdown()
}

// Exit cancels the process. Repeated calls are one exit.
func (l *Lifecycle) Exit() {
	if l == nil || l.exit == nil {
		return
	}
	l.once.Do(l.exit)
}

func (e *engine) prepareShutdown() bool {
	e.mu.Lock()
	if e.shutting {
		e.mu.Unlock()
		return true
	}
	// held blocks setLive for the whole check, including the task scan below.
	e.held = true
	voice := e.live != nil
	e.mu.Unlock()

	liveTask := e.tasks != nil && e.tasks.HoldAdmission()

	e.mu.Lock()
	if e.shutting {
		e.mu.Unlock()
		return true
	}
	if voice || e.live != nil || liveTask {
		e.held = false
		e.mu.Unlock()
		if e.tasks != nil {
			e.tasks.ReleaseAdmission()
		}
		return false
	}
	e.shutting = true
	e.mu.Unlock()
	return true
}
