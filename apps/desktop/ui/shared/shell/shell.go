// Package shell is the feed's embedded web shell: plain HTML, CSS and
// JavaScript with no network dependencies, served from the app at
// mygo://localhost/ and drawn in the feed page's web view. It reaches Orb
// only through the GoalsBridge Go service. plugin.html is the host of one
// plugin web entry (docs/plugins/ui-contract.md §3), which reaches Orb only
// through the PluginBridge Go service.
package shell

import (
	"embed"
	"io/fs"
	"strings"

	"orb.local/desktop/ui/shared/typography"
)

//go:embed board.js board.css reader.html reader.css reader.js index.html style.css icons.js i18n.js render.js flow.js menu.js app.js plugin.html plugin.js
var Assets embed.FS

// Frontend is the shell's files with Orb's bundled fonts under fonts/.
func Frontend() fs.FS { return frontend{} }

type frontend struct{}

func (frontend) Open(name string) (fs.File, error) {
	if name == "fonts" || strings.HasPrefix(name, "fonts/") {
		rest := strings.TrimPrefix(strings.TrimPrefix(name, "fonts"), "/")
		if rest == "" {
			rest = "."
		}
		return typography.Files().Open(rest)
	}
	return Assets.Open(name)
}
