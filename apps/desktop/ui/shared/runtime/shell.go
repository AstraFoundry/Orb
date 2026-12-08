package runtime

// ShellView is what the Feed and Goals web shell shows: the post or goal
// selected in it and the Feed's filter. The shell reports it, so Orb sees
// the page as the user does (ADR 013). Main thread.
type ShellView struct {
	Selected SurfaceTarget
	// Filter is the Feed's filter: all, blocking, deliverables, watch, ideas.
	Filter string
}

// ReportShell records what the shell shows; safe from any goroutine.
func (s *Store) ReportShell(v ShellView) {
	s.Apply(func() { s.Shell = v })
}

// FilterSurface asks the shell to show the Feed through filter, as the
// user's chip does; OnSurfaceFilter carries it to the shell.
func (s *Store) FilterSurface(filter string) {
	s.Shell.Filter = filter
	if s.OnSurfaceFilter != nil {
		s.OnSurfaceFilter(filter)
	}
}
