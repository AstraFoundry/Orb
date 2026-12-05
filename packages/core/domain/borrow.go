package domain

// BorrowKind classifies configuration Orb can import from another agent.
type BorrowKind string

const (
	// BorrowMCP is an MCP server definition.
	BorrowMCP BorrowKind = "mcp"
	// BorrowSkill is a skill or slash command directory.
	BorrowSkill BorrowKind = "skill"
	// BorrowRule is an instructions file (CLAUDE.md, AGENTS.md, rules).
	BorrowRule BorrowKind = "rule"
)

// Borrowable is one piece of configuration found in another agent's files.
type Borrowable struct {
	// ID is stable across scans: kind + origin + name.
	ID     string
	Kind   BorrowKind
	Name   string
	Origin AgentID
	// Path of the file it was read from.
	Path string
	// Summary is a short description: the command for an MCP server (secrets
	// redacted), a skill's description, a rule's first heading.
	Summary string
	// Borrowed is set once Orb registered it for itself.
	Borrowed bool
	// Conflict names an existing item with the same name, if any.
	Conflict string
}
