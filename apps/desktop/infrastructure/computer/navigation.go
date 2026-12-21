package computer

import (
	"orb.local/core/protocol"
	"regexp"
)

// The automatic path accepts only a simple site root. No scheme handlers,
// credentials, port, query, fragment, or document path.
var homepage = regexp.MustCompile(`(?i)^(?:https://)?(?:[a-z0-9][a-z0-9-]{0,62}\.)+[a-z]{2,24}/?$`)

func navigationReview(w Window, p protocol.ComputerStep, pane Item, detail string, addressReady bool) bool {
	if w.Dialog || w.NoPreview {
		return false
	}
	switch p.Op {
	case "scroll_down", "scroll_up":
		return true
	case "click":
		return w.App == "com.apple.systempreferences" && pane.NativeSelect && pane.paneTarget() && !pane.Selected
	case "key":
		if p.Key == "address_bar" || p.Key == "new_tab" {
			return protocol.BrowserApp(w.App)
		}
		field := focusedField(w)
		return p.Key == "return" && addressReady && w.App == "com.apple.Safari" && field.AddressBar && homepage.MatchString(field.Value)
	case "type", "replace":
		field := focusedField(w)
		return w.App == "com.apple.Safari" && field.AddressBar && !field.ReadOnly && !field.Truncated && homepage.MatchString(detail)
	}
	return false
}
