package domain

import "time"

// ProjectID names a project.
type ProjectID string

// ProjectSourceKind is what a project's source is.
type ProjectSourceKind string

const (
	// SourceRepo is a git repository, by the absolute path of its main
	// working tree (a linked worktree resolves to it).
	SourceRepo ProjectSourceKind = "repo"
	// SourceFolder is a folder that is not a repository.
	SourceFolder ProjectSourceKind = "folder"
	// SourceSite is a website or app the work happens in, by its host.
	SourceSite ProjectSourceKind = "site"
)

// ProjectSource is one place a project's work happens.
type ProjectSource struct {
	Kind ProjectSourceKind `json:"kind"`
	Ref  string            `json:"ref"`
}

// Project is a lasting thing the user cares about: a product, a move, a
// trip. It is not a repository: it can span several repositories or none.
// Orb's superagent files goals into projects; its sources are signals for
// that filing and material for its icon.
type Project struct {
	ID      ProjectID       `json:"id"`
	Name    string          `json:"name"`
	Sources []ProjectSource `json:"sources,omitempty"`
	// Icon is the absolute path of an image file that marks the project,
	// empty when none was found.
	Icon string `json:"icon,omitempty"`
	// Glyph and Color mark a project no image marks: an icon from the
	// library in project.Glyphs and a #RRGGBB color, both the superagent's
	// choice.
	Glyph     string    `json:"glyph,omitempty"`
	Color     string    `json:"color,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
