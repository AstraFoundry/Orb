package domain

import "encoding/json"

// Page is what the user has open in Orb's window, told to the voice agent
// so it can see and use it: AG-UI's "context" (what the page shows) and
// "frontend tools" (what Orb may do there, carried out by the window).
type Page struct {
	// Path is the route ("/feed/p-1", "/plugins").
	Path string `json:"path"`
	// Title names the page in the user's language ("动态").
	Title string `json:"title"`
	// Context is a compact JSON description of what the page shows now:
	// the list, the item open, its choices. Never secrets.
	Context json.RawMessage `json:"context,omitempty"`
	// Tools are what Orb may do on this page.
	Tools []PageTool `json:"tools,omitempty"`
	// Version grows with every change; a call names the version it was
	// made against, so a stale call is refused rather than misapplied.
	Version int64 `json:"version"`
}

// PageToolRisk says how much a page tool changes.
type PageToolRisk string

const (
	// PageRead only reads or moves the view (open, switch tab, filter).
	PageRead PageToolRisk = "read"
	// PageWrite changes something the user asked for aloud (reply, pin,
	// answer an ask, learn a skill).
	PageWrite PageToolRisk = "write"
	// PageDestructive removes something; Orb confirms aloud first.
	PageDestructive PageToolRisk = "destructive"
)

// PageTool is one thing Orb may do on the open page.
type PageTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Parameters is a JSON Schema object for the arguments.
	Parameters json.RawMessage `json:"parameters,omitempty"`
	Risk       PageToolRisk    `json:"risk"`
}

// PageToolCall asks the window to run a page tool.
type PageToolCall struct {
	CallID  string          `json:"call_id"`
	Name    string          `json:"name"`
	Args    json.RawMessage `json:"args,omitempty"`
	Version int64           `json:"version"`
}

// PageToolResult is what running a page tool came to: a short summary
// for the agent and the page as it is afterwards.
type PageToolResult struct {
	OK      bool   `json:"ok"`
	Summary string `json:"summary,omitempty"`
	Error   string `json:"error,omitempty"`
	Page    *Page  `json:"page,omitempty"`
}
