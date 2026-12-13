package plugin

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Web draws a plugin's web entry in a web view of its own: the shell's
// plugin host, which runs the entry in a sandboxed frame with the window's
// theme and speaks orb-bridge/1 for it (docs/plugins/ui-contract.md §3).
// The entry sets its own height; until it does, height is used (560 when
// 0). Where the window has no web views it says so in one line.
func Web(c *ui.Context, t theme.Tokens, store *runtime.Store, v domain.PluginView, height float32) {
	if store.PluginWeb == nil {
		ui.Text(c, store.Copy().Text(copy.ViewWebOff)).FontSize(theme.Body).TextColor(t.Faint)
		return
	}
	wv, asked := store.PluginWeb(v)
	if wv == nil {
		ui.Text(c, store.Copy().Text(copy.ViewWebOff)).FontSize(theme.Body).TextColor(t.Faint)
		return
	}
	switch {
	case asked > 0:
		height = asked
	case height <= 0:
		height = 560
	}
	ui.WebView(c.Key(string(v.Plugin)+"/"+v.ID), wv).FillWidth().Height(height).Radius(theme.RadiusCard).Border(1, t.Hairline)
}

// Text is what a view says, as plain lines, for Orb to read when the user
// asks about what is on screen.
func Text(n domain.ViewNode) string {
	var b strings.Builder
	var walk func(n domain.ViewNode)
	walk = func(n domain.ViewNode) {
		if b.Len() > 2000 {
			return
		}
		var parts []string
		for _, s := range []string{n.Title, n.Label, n.Text, n.Value, n.Detail, n.Trailing} {
			if s != "" {
				parts = append(parts, s)
			}
		}
		if n.Type == "time" && !n.Until.IsZero() {
			parts = append(parts, n.Until.Format("2006-01-02 15:04:05"))
		}
		if len(parts) > 0 {
			b.WriteString(strings.Join(parts, " · "))
			b.WriteByte('\n')
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}
