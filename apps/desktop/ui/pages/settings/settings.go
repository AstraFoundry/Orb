// Package settings is Orb's Settings directory views: General, Appearance,
// Behavior, Voice, Computer use, Permissions, Hands, and Status. Each section
// renders as its own focused page inside the Settings sidebar chrome; Models
// and Plugins remain sibling routes navigated via SetNavigate.
package settings

import (
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/features/settingsnav"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

const highlightDuration = 900 * time.Millisecond

// State is the page's own state.
type State struct {
	section         string
	anchor          string
	pendingScroll   bool
	highlightAnchor string
	highlightUntil  time.Time
	navigate        func(path string)

	workspace   string
	editing     bool
	proSel      kit.SelectState
	selfSel     kit.SelectState
	look        appearanceState
	suggestions suggestionsState
}

// Section returns the active internal section ID (defaulting to "general").
func (st *State) Section() string {
	if isInternalSection(st.section) {
		return st.section
	}
	return "general"
}

// SetNavigate registers the callback used by in-page cross-links to navigate
// to sibling routes (/models, /plugins, /settings/*).
func (st *State) SetNavigate(fn func(path string)) { st.navigate = fn }

// Reveal resolves raw via settingsnav.ResolveSection, switches the active
// internal section when applicable, and records any anchor for a one-shot
// scroll and temporary highlight.
func (st *State) Reveal(raw string) {
	sec, anchor := settingsnav.ResolveSection(raw)
	if isInternalSection(sec) {
		st.section = sec
	}
	if anchor != "" {
		st.anchor = anchor
		st.pendingScroll = true
		st.highlightAnchor = anchor
		st.highlightUntil = time.Time{}
	} else {
		st.clearHighlight()
	}
}

func (st *State) clearHighlight() {
	st.anchor = ""
	st.pendingScroll = false
	st.highlightAnchor = ""
	st.highlightUntil = time.Time{}
}

func (st *State) goTo(path string) {
	if st.navigate != nil {
		st.navigate(path)
	}
}

// applyAnchor scrolls el into view once when st targets id and draws a
// temporary semantic highlight until highlightDuration elapses.
func (st *State) applyAnchor(c *ui.Context, t theme.Tokens, el ui.Element, id string, isRow bool) {
	if id == "" || st.highlightAnchor != id {
		return
	}
	if st.pendingScroll && st.anchor == id {
		el.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		st.pendingScroll = false
		st.highlightUntil = c.Now().Add(highlightDuration)
	}
	if st.highlightUntil.IsZero() {
		st.highlightUntil = c.Now().Add(highlightDuration)
	}
	rem := st.highlightUntil.Sub(c.Now())
	if rem <= 0 {
		st.clearHighlight()
		return
	}
	c.After(rem)
	if isRow {
		el.Background(t.AccentSoft.Mix(t.Card, 0.35)).Border(1.5, t.AccentInk).Radius(theme.RadiusMD)
	} else {
		el.Border(1.5, t.AccentInk)
	}
}

func isInternalSection(id string) bool {
	switch id {
	case "general", "appearance", "behavior", "voice", "computer", "permissions", "agents", "status":
		return true
	default:
		return false
	}
}

// sectionMeta returns the heading and concise subtitle for an internal section.
func sectionMeta(id string) (title, sub copy.Key) {
	switch id {
	case "appearance":
		return copy.Appearance, copy.SettingsNavAppearanceD
	case "behavior":
		return copy.SettingsNavBehavior, copy.SettingsNavBehaviorD
	case "voice":
		return copy.SettingsNavVoice, copy.SettingsNavVoiceD
	case "computer":
		return copy.ComputerTitle, copy.SettingsNavComputerD
	case "permissions":
		return copy.SettingsNavPermissions, copy.SettingsNavPermissionsD
	case "agents":
		return copy.SettingsNavAgents, copy.SettingsNavAgentsD
	case "status":
		return copy.SettingsHealth, copy.SettingsNavStatusD
	default:
		return copy.SettingsNavGeneral, copy.SettingsNavGeneralD
	}
}

// Render draws the active Settings section.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	sec := st.Section()
	titleKey, subKey := sectionMeta(sec)

	var trailing func()
	if sec == "appearance" {
		trailing = appearanceTrailing(c, t, store)
	}

	// Keying the page on sec resets the scroll container cleanly on section switch.
	kit.Page(c.Key("settings-"+sec), t, cat.Text(titleKey), cat.Text(subKey), trailing, func() {
		switch sec {
		case "appearance":
			appearance(c, t, store, st)
		case "behavior":
			behaviorSection(c, t, store, st)
		case "voice":
			voiceSection(c, t, store, st)
		case "computer":
			computerSection(c, t, store, st)
		case "permissions":
			permissionsSection(c, t, store, st)
		case "agents":
			agentsSection(c, t, store, st)
		case "status":
			statusSection(c, t, store, st)
		default:
			generalSection(c, t, store, st)
		}
	})
}

func label(c *ui.Context, t theme.Tokens, text string) {
	ui.Text(c, text).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
}

func index[T comparable](list []T, v T, fallback int) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return fallback
}

// linkRow renders a clickable navigation row pointing to another Settings
// section or sibling route.
func linkRow(c *ui.Context, t theme.Tokens, icon *ui.SVG, text string, statusDot ui.Color, statusText string, onClick func()) ui.Element {
	e := ui.ButtonBase(c).FillWidth().MinHeight(56).Padding(12, 16).Gap(12).AlignItems(ui.Center).
		Label(text).Cursor(ui.CursorPointer)
	if onClick != nil {
		e.OnClick(onClick)
	}
	if e.Hovered() {
		e.Background(t.FlatFace)
	}
	chevron := t.Faint
	if e.Hovered() {
		chevron = t.Muted
	}
	return e.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(16, 16).TextColor(t.Muted)
		}
		ui.Text(c, text).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1)
		if statusText != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				kit.Dot(c, statusDot, 7)
				ui.Text(c, statusText).FontSize(theme.Body).TextColor(t.Muted)
			})
		}
		ui.Icon(c, icons.ChevronRight).Size(15, 15).TextColor(chevron)
	})
}
