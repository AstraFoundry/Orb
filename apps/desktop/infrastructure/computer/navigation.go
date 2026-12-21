package computer

import (
	"net/url"
	"regexp"
	"strings"

	"orb.local/core/protocol"
)

// The automatic path accepts only a simple site root. No scheme handlers,
// credentials, port, query, fragment, or document path.
var homepage = regexp.MustCompile(`(?i)^(?:https://)?(?:[a-z0-9][a-z0-9-]{0,62}\.)+[a-z]{2,24}/?$`)

// Adapt the ChatGPT Mac helper's app-scoped approval to Orb's shorter
// user-turn lifetime. The existing standing preference retains its narrower
// scope. A decision to browse never authorizes a general web form or button.
func browserReview(full, projected Window, p protocol.ComputerStep, detail, searchScope string, navigation bool) bool {
	if p.ReviewScope == "" || !protocol.BrowserApp(full.App) || full.Dialog || full.NoPreview {
		return false
	}
	if navigation {
		return true
	}
	switch p.Op {
	case "click":
		if p.Target < 1 || p.Target > len(projected.Items) {
			return false
		}
		item := projected.Items[p.Target-1]
		return item.Searchable(full) || item.BrowsableLink()
	case "type", "replace":
		return searchEdit(full, p, detail)
	case "key":
		field := focusedField(full)
		return p.Key == "return" && searchScope == p.ReviewScope && field.Searchable(full) && searchTerms(field.Value)
	}
	return false
}

// Searchable reports whether a native focus action can target this browser field.
func (item Item) Searchable(w Window) bool {
	if !protocol.BrowserApp(w.App) || w.Dialog || w.NoPreview || item.ReadOnly || item.Truncated || item.VisualOnly {
		return false
	}
	return item.AddressBar && w.App == "com.apple.Safari" && item.Role == "AXTextField" ||
		item.SearchField && (item.Role == "AXTextField" || item.Role == "AXComboBox")
}

func searchEdit(w Window, p protocol.ComputerStep, value string) bool {
	return p.UserTextMatched && p.Text == value && searchTerms(value) && focusedField(w).Searchable(w)
}

func verifiedSearch(before, after Window, p protocol.ComputerStep) bool {
	old, fresh := focusedField(before), focusedField(after)
	if !fresh.Searchable(after) || old.SearchField != fresh.SearchField || old.AddressBar != fresh.AddressBar {
		return false
	}
	return old.AddressBar && homepage.MatchString(fresh.Value) || searchEdit(before, p, fresh.Value)
}

func sameSearchTarget(a, b Window) bool {
	field := focusedField(a)
	return sameSurface(a, b) && field.Searchable(a) && field == focusedField(b)
}

// Never compose user terms with existing field contents or pass a scheme,
// credential, arbitrary URL or a control character as a search query.
var plainTerms = regexp.MustCompile(`^[\pL\pM\pN _+\-]+$`)

func searchTerms(value string) bool {
	return strings.TrimSpace(value) != "" && plainTerms.MatchString(value)
}

// Require a native, fully identified HTTPS document link. Leave queries,
// redirects with parameters, account actions and downloads to individual
// review. A web page's visible label alone cannot identify a destination.
var documentPath = regexp.MustCompile(`^(/[a-zA-Z0-9_~-]+)*/?$`)
var actionPath = regexp.MustCompile(`(?i)(^|[/_-])(delete|remove|logout|signout|unsubscribe|subscribe|confirm|approve|authorize|login|download|pay|checkout|purchase|buy|send|star|unstar|follow|unfollow)([/_-]|$)`)

func (it Item) BrowsableLink() bool {
	if it.Role != "AXLink" || it.LinkURL == "" || it.Label == "" || it.Label == it.Role || it.VisualOnly || it.Truncated || it.ReadOnly {
		return false
	}
	u, err := url.Parse(it.LinkURL)
	return err == nil && u.Scheme == "https" && u.User == nil && homepage.MatchString(u.Host) &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.RawPath == "" &&
		documentPath.MatchString(u.Path) && !actionPath.MatchString(u.Path)
}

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
