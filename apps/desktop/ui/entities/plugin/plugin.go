// Package plugin is the plugin entity of the window (ADR 031): a plugin's
// tile, its status in words, and the native renderer of the Orb Views
// running plugins put in the window's slots.
package plugin

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"
)

// Tile is a plugin's icon on a soft square, dimmed while it is not running.
func Tile(c *ui.Context, t theme.Tokens, p domain.Plugin, size float32) ui.Element {
	on := p.Status == domain.PluginOn
	return ui.Box(c).Size(size, size).Radius(size * 0.28).Center().Background(t.Subtle).Opacity(pick(on || p.Status == domain.PluginProposed, float32(1), 0.55)).
		Children(func() {
			ui.Icon(c, Icon(p.Icon, icons.Puzzle)).Size(size*0.47, size*0.47).TextColor(t.Text)
		})
}

// Status says how a plugin is in a word or two, and in which tone; ok is
// false while it simply runs, which needs no word.
func Status(cat copy.Catalog, p domain.Plugin) (text, tone string, ok bool) {
	switch p.Status {
	case domain.PluginProposed:
		return cat.Text(copy.PluginStatusAsk), "accent", true
	case domain.PluginInvalid:
		return cat.Text(copy.PluginStatusInvalid), "danger", true
	case domain.PluginFailed:
		return cat.Text(copy.PluginStatusFailed), "danger", true
	case domain.PluginDraft:
		return cat.Text(copy.PluginStatusDraft), "muted", true
	}
	return "", "", false
}

// Score says what the evals made of a version, in words.
func Score(cat copy.Catalog, s *domain.EvalScore) string {
	if s == nil {
		return ""
	}
	if s.Baseline >= 0 && s.Passed != s.Baseline {
		return fmt.Sprintf(cat.Text(copy.PluginScoreUp), s.Passed, s.Total, s.Passed-s.Baseline)
	}
	return fmt.Sprintf(cat.Text(copy.PluginScore), s.Passed, s.Total)
}

// KindIcon is the icon of a kind of contribution.
func KindIcon(k domain.ContributionKind) *ui.SVG {
	switch k {
	case domain.ContributeSkill:
		return icons.BookOpen
	case domain.ContributeConnector:
		return icons.Plug
	case domain.ContributePrompt:
		return icons.ScrollText
	case domain.ContributePatch:
		return icons.SlidersHorizontal
	case domain.ContributeHook:
		return icons.Workflow
	case domain.ContributeTrigger:
		return icons.Clock
	case domain.ContributeAgent:
		return icons.Bot
	case domain.ContributeContext:
		return icons.Layers
	case domain.ContributeIntent:
		return icons.Mic
	case domain.ContributeCard:
		return icons.LayoutDashboard
	case domain.ContributePage:
		return icons.AppWindow
	case domain.ContributeBlock:
		return icons.Blocks
	case domain.ContributeTool:
		return icons.Wrench
	case domain.ContributeTheme:
		return icons.Palette
	case domain.ContributeEval:
		return icons.Gauge
	}
	return icons.Puzzle
}

// PermissionIcon is the icon of a kind of permission.
func PermissionIcon(k domain.PermissionKind) *ui.SVG {
	switch k {
	case domain.PermitNetwork:
		return icons.Globe
	case domain.PermitRead:
		return icons.FolderOpen
	case domain.PermitWrite:
		return icons.Pencil
	case domain.PermitExec:
		return icons.SquareTerminal
	case domain.PermitFeed:
		return icons.Inbox
	case domain.PermitSpeak:
		return icons.Volume2
	case domain.PermitSettings:
		return icons.Settings
	case domain.PermitHarness:
		return icons.Brain
	case domain.PermitWindow:
		return icons.AppWindow
	case domain.PermitSecrets:
		return icons.KeyRound
	}
	return icons.Shield
}

// Can says what a permission lets a plugin do, in words.
func Can(cat copy.Catalog, p domain.PluginPermission) string {
	text := cat.Text(copy.Can(p.Kind))
	switch p.Kind {
	case domain.PermitNetwork, domain.PermitRead, domain.PermitWrite, domain.PermitSecrets:
		return fmt.Sprintf(text, p.Scope)
	}
	return text
}
