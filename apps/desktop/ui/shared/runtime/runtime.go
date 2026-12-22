// Package runtime is the boundary between the native UI and Orb's core: it
// holds the latest State snapshot on the main thread and forwards the
// actions views request to the application facade. Core values enter the
// UI only through this package.
package runtime

import (
	"sync"

	"github.com/egoist/mygo"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
)

// Store is the UI's view of Orb. Read State on the main thread; call
// actions through Orb.
type Store struct {
	Orb   application.Orb
	State application.State
	// Guard controls this Mac’s microphone only. Nil in previews.
	Guard application.VoiceGuard
	// ShortcutUnavailable means MyGo failed to register the global listening key.
	ShortcutUnavailable bool

	// Dispatch runs a function on the main thread without waiting for it;
	// tests replace it to run without an app loop.
	Dispatch func(func())

	// Surfaces reaches goals and posts; nil until the host sets it.
	Surfaces SurfaceProvider
	// Surface is the latest snapshot of goals and posts. Main thread.
	Surface        SurfaceSnapshot
	Reader         ReaderState
	Reading        bool
	OnReading      func(bool)
	ReaderView     *mygo.WebView
	Actions        ActionIndex
	GoalsStatus    LoadStatus
	ActionsStatus  LoadStatus
	OnEditFeed     func(string)
	FeedProposal   *FeedProposal
	OnReader       func()
	OnReaderSearch func(string)
	OnReaderMode   func(string)
	ReadEpoch      uint64
	// SurfaceView is the feed's embedded web shell in the live window; nil
	// headless, where the feed page draws itself natively.
	SurfaceView *mygo.WebView
	// PluginWeb gives the web view that shows a plugin view's web entry
	// (ADR 031): the shell's sandboxed plugin host around its signed URL,
	// one per view, and the height the entry asked for (0 until it asks).
	// Nil where there are no web views (headless, previews); the web view
	// is nil while orbd is out of reach.
	PluginWeb func(v domain.PluginView) (*mygo.WebView, float32)
	// OnSurfaceTheme and OnSurfaceFocus let the host tell the shell what
	// ReportSurfaceTheme and FocusSurface record.
	OnSurfaceTheme func(SurfaceTheme)
	OnSurfaceFocus func(SurfaceTarget)
	ReaderUnread   *int
	OnCardFocus    func(domain.GoalID, domain.GoalTaskID)
	// OnSurfaces runs on the main thread after a refresh replaced Surface.
	OnSurfaces func()
	// Shell is what the web shell shows; OnSurfaceFilter sets its filter.
	Shell           ShellView
	OnSurfaceFilter func(string)
	// OnSurfaceSearch carries Orb's search to the shell (ADR 023).
	OnSurfaceSearch func(string)

	// ShellCmd is true while ⌘ is held in the web shell, whose key events
	// the window never sees. OnHints tells the shell when the window shows
	// shortcut hints. Shortcut runs a window shortcut by its key ("1"…"7",
	// "n", ","), for the shell to forward ⌘-keys it receives. Main thread.
	ShellCmd bool
	OnHints  func(bool)
	Shortcut func(key string)

	// Guide is the System Settings guide the host shows. OpenGuide opens
	// System Settings on a privacy list with the guide under it, reporting
	// false where it cannot (headless, outside an .app); CloseGuide closes
	// it. Both nil until the host sets them.
	Guide              Guide
	OpenGuide          func(GuidePane) bool
	CloseGuide         func()
	ReadAccess         func() ComputerAccess
	ToggleComputer     func()
	ComposeInstruction func(bool)
	ComputerEnabled    bool
	AutoNavigation     bool
	SetComputerPolicy  func(enabled, autoNavigation bool)
	ComputerActive     bool
	ComputerSession    uint64 // Scopes local frame-sharing approvals to the current session.
	ComputerSpeed      int
	AutoScroll         bool
	ShareFrames        bool
	SetShareFrames     func(bool)
	SetControlOptions  func(int, bool)
	GuideFailed        bool

	// Account is the AstraFoundry account (ADR 025); Accounts signs in and
	// out, nil until the host binds it. Main thread.
	Account  Account
	Accounts AccountActions

	mu      sync.Mutex
	windows []func()
	pending bool
	notices []Notice

	// changesSeen and lastChange track the history for NewChanges. Main thread.
	changesSeen bool
	lastChange  domain.ChangeID

	// page is the open page Orb can see and use (ADR 013). Main thread.
	page pageRecord

	surfaceMu sync.Mutex
	loading   bool
	reload    bool
	theme     SurfaceTheme
	focus     SurfaceTarget
}

// New wraps a facade and takes its first snapshot.
func New(orb application.Orb) *Store {
	s := &Store{ComputerEnabled: true, Orb: orb, State: orb.Snapshot(), Dispatch: func(fn func()) { go mygo.RunOnMain(fn) }}
	orb.Subscribe(s.changed)
	return s
}

// Watch registers a function that redraws a window when the state changes.
func (s *Store) Watch(invalidate func()) {
	s.mu.Lock()
	s.windows = append(s.windows, invalidate)
	s.mu.Unlock()
}

// changed runs on any goroutine: it schedules one refresh on the main thread.
func (s *Store) changed() {
	s.mu.Lock()
	if s.pending {
		s.mu.Unlock()
		return
	}
	s.pending = true
	s.mu.Unlock()
	s.Dispatch(s.refresh)
}

func (s *Store) refresh() {
	s.mu.Lock()
	s.pending = false
	s.mu.Unlock()
	s.State = s.Orb.Snapshot()
	s.invalidate()
}

// invalidate redraws every watching window. Main thread.
func (s *Store) invalidate() {
	s.mu.Lock()
	windows := append([]func(){}, s.windows...)
	s.mu.Unlock()
	for _, w := range windows {
		w()
	}
}

// Apply runs fn on the main thread and redraws the windows; safe from any
// goroutine.
func (s *Store) Apply(fn func()) {
	s.Dispatch(func() {
		fn()
		s.invalidate()
	})
}

// Refresh takes a new snapshot now, for tests and previews.
func (s *Store) Refresh() { s.State = s.Orb.Snapshot() }

// Copy returns the catalog of the user's language.
func (s *Store) Copy() copy.Catalog { return copy.For(string(s.State.Settings.Language)) }

// ToggleVoice is for explicit gestures only. Guard decisions are local
// to the microphone host, before the daemon receives the gesture.
func (s *Store) ToggleVoice(on bool) {
	if on && s.State.Onboarded && s.Guard != nil {
		status := s.Guard.Status()
		if host, ok := s.Orb.(interface{ ListenWithBriefing() }); ok && !status.Restricted && !status.Wake && !status.Recording && status.Problem == "" {
			host.ListenWithBriefing()
			return
		}
	}
	s.Orb.Listen(on)
}
