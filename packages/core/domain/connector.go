package domain

// ConnectorID identifies a connector.
type ConnectorID string

// Connector is a tool server Orb can use (an MCP server), whether the user
// added it or Orb took it over from another agent's setup. Where it came
// from is not part of it: once Orb has a connector, it is Orb's own.
type Connector struct {
	ID   ConnectorID
	Name string
	// Transport is "stdio", "http" or "sse".
	Transport string
	// Summary is the command or URL it runs, with secret values redacted.
	Summary string
	Enabled bool
	// Icons are the server's own icons, as MCP's serverInfo.icons declares
	// them (spec "Icon"); empty when it declares none.
	Icons []Icon
}

// Icon is one of an MCP server's icons (MCP spec, common type "Icon").
// orbd fetches and checks every icon before it reaches State, so Src is
// always a data: URI of an allowed image type, never a remote URL.
type Icon struct {
	Src string
	// MimeType is the checked type: image/png, image/jpeg, image/webp or
	// image/svg+xml.
	MimeType string
	// Sizes are "WxH" strings ("48x48") or "any" for a scalable icon; empty
	// means any size.
	Sizes []string
	// Theme is the background the icon is drawn for: "light", "dark", or
	// empty for either.
	Theme string
}
