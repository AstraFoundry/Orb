package runtime

// ShellView is what the Feed and Goals web shell shows: the post or goal
// selected in it, the view of its section and the search typed in it. The
// shell reports it, so Orb sees the page as the user does (ADR 013).
// Main thread.
type ShellView struct {
	Selected SurfaceTarget
	// Filter is the section's view: inbox, activity or archived in the
	// Feed (ADR 023); all or archived in the Goals.
	Filter string
	// Query is the search in the section's search field, if any.
	Query string
}

// ReportShell records what the shell shows; safe from any goroutine.
func (s *Store) ReportShell(v ShellView) {
	s.Apply(func() { s.Shell = v })
}

// FilterSurface asks the shell to show a view, as the user's view menu
// does; OnSurfaceFilter carries it to the shell.
func (s *Store) FilterSurface(filter string) {
	s.Shell.Filter = filter
	if s.OnSurfaceFilter != nil {
		s.OnSurfaceFilter(filter)
	}
}

// SearchSurface asks the shell to search, as typing in its search field
// does; OnSurfaceSearch carries it to the shell.
func (s *Store) SearchSurface(query string) {
	s.Shell.Query = query
	if s.OnSurfaceSearch != nil {
		s.OnSurfaceSearch(query)
	}
}
