package domain

import (
	"encoding/json"
	"time"

	"orb.local/core/orbstyle"
)

// Plugins are how Orb grows (ADR 031). Everything Orb can change about
// itself is a plugin under one spec (docs/plugins/spec.md): skills,
// connectors, prompt fragments, patches to its own harness, hooks,
// triggers, worker presets, UI in the window, themes, and the evals that
// judge a change. Orb's own parts are built-in plugins with settings, so
// tuning Orb is a patch on one of them. Plugin code never runs inside Orb:
// it runs as a tool server, a hook command, or a sandboxed web view, and
// everything else is data Orb checks before it takes effect.

// PluginID identifies a plugin: lowercase letters, digits and dashes,
// with built-in plugins under "orb." ("orb.voice").
type PluginID string

// PluginSource is who made a plugin.
type PluginSource string

const (
	// PluginBuiltIn ships with Orb. It cannot be removed; it may be turned
	// off only when it is optional, and protected ones take no patches.
	PluginBuiltIn PluginSource = "builtin"
	// PluginUser was installed by the user: a folder, a link, a git URL.
	PluginUser PluginSource = "user"
	// PluginOrb was written by Orb itself.
	PluginOrb PluginSource = "orb"
)

// PluginStatus is where a plugin stands.
type PluginStatus string

const (
	// PluginDraft is being written; it has not been checked.
	PluginDraft PluginStatus = "draft"
	// PluginInvalid failed its check; Problems say why.
	PluginInvalid PluginStatus = "invalid"
	// PluginOff checked clean and is not running.
	PluginOff PluginStatus = "off"
	// PluginProposed waits for the user's answer in the Feed.
	PluginProposed PluginStatus = "proposed"
	// PluginOn is running.
	PluginOn PluginStatus = "on"
	// PluginFailed broke while running. Orb put the last good generation
	// back when there was one (Generation names it) and says what broke.
	PluginFailed PluginStatus = "failed"
)

// Plugin is one plugin as the window shows it. Text is in the user's
// language already.
type Plugin struct {
	ID          PluginID `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Version     string   `json:"version,omitempty"`
	// Icon is an icon name from Orb's set ("timer") or a checked data: URI.
	Icon   string       `json:"icon,omitempty"`
	Source PluginSource `json:"source"`
	Status PluginStatus `json:"status"`
	// Optional is false for a built-in part Orb cannot run without.
	Optional bool `json:"optional"`
	// Protected built-in plugins take no patches from other plugins
	// (the approval gate, the plugin host, the evaluator).
	Protected bool `json:"protected,omitempty"`
	// Generation is the live generation; 0 when it never ran.
	Generation int `json:"generation,omitempty"`
	// Contributes is what it adds to Orb, in manifest order.
	Contributes []PluginContribution `json:"contributes,omitempty"`
	// Permissions are what it may do beyond its own folder.
	Permissions []PluginPermission `json:"permissions,omitempty"`
	// Problems are why it failed its check or broke while running.
	Problems []PluginProblem `json:"problems,omitempty"`
	// Settings is the form of its settings and their values; nil when it
	// has none.
	Settings *PluginSettings `json:"settings,omitempty"`
	// Patched lists the settings of this plugin other plugins change, so
	// the user sees why a value is not the default.
	Patched []PluginPatch `json:"patched,omitempty"`
	// Generations are its versions, newest first (at most 20).
	Generations []PluginGeneration `json:"generations,omitempty"`
	// Path is its folder on this Mac; empty for a built-in plugin.
	Path      string    `json:"path,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ContributionKind is a kind of thing a plugin adds (spec §4).
type ContributionKind string

const (
	ContributeSkill     ContributionKind = "skill"     // a SKILL.md procedure
	ContributeConnector ContributionKind = "connector" // an MCP tool server
	ContributePrompt    ContributionKind = "prompt"    // a fragment in a prompt slot
	ContributePatch     ContributionKind = "patch"     // settings of another plugin, built-ins included
	ContributeHook      ContributionKind = "hook"      // a command run on a harness event
	ContributeTrigger   ContributionKind = "trigger"   // a schedule, watch or webhook
	ContributeAgent     ContributionKind = "agent"     // a worker preset for goal branches
	ContributeContext   ContributionKind = "context"   // context added to each turn
	ContributeIntent    ContributionKind = "intent"    // a spoken phrase mapped to an action
	ContributeCard      ContributionKind = "card"      // a view in a slot of the window
	ContributePage      ContributionKind = "page"      // a page, with a sidebar row if asked
	ContributeBlock     ContributionKind = "block"     // a widget agents place in goals and posts
	ContributeTool      ContributionKind = "tool"      // a page tool Orb can use (ADR 013)
	ContributeTheme     ContributionKind = "theme"     // an accent and an Orb look
	ContributeEval      ContributionKind = "eval"      // cases that judge a change
)

// PluginContribution is one thing a plugin adds, as the detail lists it.
type PluginContribution struct {
	Kind ContributionKind `json:"kind"`
	ID   string           `json:"id"`
	// Name is what the user reads ("Today", "Voice instructions").
	Name string `json:"name"`
	// Target is where it lands: a slot ("home.board"), a prompt slot
	// ("voice.instructions"), a setting ("orb.voice › endpoint_ms") or an
	// event ("tool.before").
	Target string `json:"target,omitempty"`
}

// PermissionKind is a kind of reach beyond the plugin's own folder.
type PermissionKind string

const (
	PermitNetwork  PermissionKind = "network"     // Scope: a host
	PermitRead     PermissionKind = "files.read"  // Scope: a folder
	PermitWrite    PermissionKind = "files.write" // Scope: a folder
	PermitExec     PermissionKind = "exec"        // run its own commands
	PermitFeed     PermissionKind = "feed"        // post to the Feed
	PermitSpeak    PermissionKind = "speak"       // make Orb say something unprompted
	PermitSettings PermissionKind = "settings"    // change the user's settings
	PermitHarness  PermissionKind = "harness"     // patch built-in plugins or add prompt fragments
	PermitWindow   PermissionKind = "window"      // add UI to Orb's window
	PermitSecrets  PermissionKind = "secrets"     // read named Keychain entries; Scope: the entry
)

// PluginPermission is one permission a plugin asks for.
type PluginPermission struct {
	Kind  PermissionKind `json:"kind"`
	Scope string         `json:"scope,omitempty"`
	// Granted is whether the user allowed it.
	Granted bool `json:"granted"`
}

// PluginProblem is one thing wrong with a plugin, as orb plugin check or a
// broken run reports it. Message is a short plain sentence.
type PluginProblem struct {
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	// Hint says how to fix it, for Orb when it repairs its own plugin.
	Hint string `json:"hint,omitempty"`
}

// PluginSettings is a plugin's settings form and values. Schema is a JSON
// Schema object limited to what the window can draw (spec §5): strings,
// enums, numbers with bounds, booleans, each with a title.
type PluginSettings struct {
	Schema json.RawMessage `json:"schema"`
	Values json.RawMessage `json:"values,omitempty"`
}

// PluginPatch is one setting another plugin changes.
type PluginPatch struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	By    PluginID        `json:"by"`
}

// PluginGeneration is one version of a plugin that ran or was proposed.
type PluginGeneration struct {
	N       int          `json:"n"`
	Version string       `json:"version,omitempty"`
	At      time.Time    `json:"at"`
	By      PluginSource `json:"by"`
	// Note says why this version exists, in one line.
	Note string `json:"note,omitempty"`
	// Score is what the evals made of it; nil when it was not evaluated.
	Score *EvalScore `json:"score,omitempty"`
	Live  bool       `json:"live,omitempty"`
}

// EvalScore is the result of running evals against a change.
type EvalScore struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
	// Baseline is how many the live version passed on the same cases;
	// -1 when there was nothing to compare with.
	Baseline int `json:"baseline"`
	// Summary is one plain line ("Replies 30% shorter, no task missed").
	Summary string `json:"summary,omitempty"`
}

// ChangeID identifies a change in the history.
type ChangeID string

// ChangeKind is what a change did to Orb.
type ChangeKind string

const (
	ChangeInstalled  ChangeKind = "installed" // a plugin was added
	ChangeEnabled    ChangeKind = "enabled"
	ChangeDisabled   ChangeKind = "disabled"
	ChangeUpdated    ChangeKind = "updated"  // a new generation went live
	ChangeRollback   ChangeKind = "rollback" // an earlier generation went live
	ChangeRemoved    ChangeKind = "removed"
	ChangeTuned      ChangeKind = "tuned"      // settings or a patch changed
	ChangeAppearance ChangeKind = "appearance" // theme or Orb look changed
)

// Change is one change to Orb itself, by the user or by Orb. The history
// keeps them newest first, so the user can see what Orb made of itself and
// undo any of it.
type Change struct {
	ID     ChangeID     `json:"id"`
	At     time.Time    `json:"at"`
	By     PluginSource `json:"by"`
	Kind   ChangeKind   `json:"kind"`
	Plugin PluginID     `json:"plugin,omitempty"`
	// Title says what changed, in one line ("Turned on Focus timer").
	Title string `json:"title"`
	// Why says why, in one line; empty for the user's own changes.
	Why   string     `json:"why,omitempty"`
	Score *EvalScore `json:"score,omitempty"`
	// Undoable is false once something later depends on it, or for a
	// removal whose files are gone.
	Undoable bool `json:"undoable"`
	// Undone names the change that undid this one.
	Undone ChangeID `json:"undone,omitempty"`
}

// ViewSlot is where in the window a plugin view goes.
type ViewSlot string

const (
	// SlotHomeBoard is a card on Home's rail, under what Orb's reply
	// talks about.
	SlotHomeBoard ViewSlot = "home.board"
	// SlotPage is a page of its own at /x/{plugin}/{view}.
	SlotPage ViewSlot = "page"
	// SlotPluginDetail is a section on the plugin's own detail page.
	SlotPluginDetail ViewSlot = "plugin.detail"
	// SlotWidget is a block a goal or post may place with <widget>
	// (ui-contract §4): ID is the block's name, Web its signed entry. The
	// feed shell draws it where a document places it, never the window.
	SlotWidget ViewSlot = "widget"
)

// PluginView is a piece of UI a plugin put in a slot of the window. orbd
// resolves its data and checks it, so the window draws Tree as it is; or
// it is a sandboxed web view at Web (pages only).
type PluginView struct {
	Plugin PluginID `json:"plugin"`
	ID     string   `json:"id"`
	Slot   ViewSlot `json:"slot"`
	Title  string   `json:"title"`
	Icon   string   `json:"icon,omitempty"`
	// Tree is the view, already checked (ValidateView).
	Tree *ViewNode `json:"tree,omitempty"`
	// Web is a signed loopback URL of a web entry, drawn in a sandboxed
	// frame with the window's theme (docs/plugins/ui-contract.md).
	Web string `json:"web,omitempty"`
	// Sidebar puts a page in the sidebar, under the sections.
	Sidebar bool `json:"sidebar,omitempty"`
	// Order sorts views in one slot; lower comes first.
	Order int `json:"order,omitempty"`
	// Problem says, in one line, why the view's data could not be read;
	// the last good tree stays.
	Problem   string    `json:"problem,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PluginTool is a page tool a plugin adds (ADR 013): Orb may use it when
// the user has one of Pages open ("*" for every page). It runs Action.
type PluginTool struct {
	Plugin PluginID `json:"plugin"`
	Tool   PageTool `json:"tool"`
	// Pages are the paths it is offered on: "/", "/feed", "/x/{plugin}/{view}", or "*".
	Pages  []string   `json:"pages"`
	Action ViewAction `json:"action"`
}

// Theme is a named look for the Orb a plugin offers (spec §4.14): a full
// design profile, or just the Orb's color. The window shows the picked
// look over the user's own profile; Sunbeam's controls keep the one yellow.
type Theme struct {
	ID     string   `json:"id"`
	Plugin PluginID `json:"plugin"`
	Name   string   `json:"name"`
	// Accent is the Orb's color, "#RRGGBB", used when Orb is nil.
	Accent string `json:"accent,omitempty"`
	// Orb is the whole design profile of the look.
	Orb *orbstyle.Style `json:"orb,omitempty"`
}

// SelfImprove is how freely Orb changes itself (Settings.SelfImprove).
type SelfImprove string

const (
	// SelfImproveOff: Orb changes itself only when the user asks, and
	// still asks before anything takes effect.
	SelfImproveOff SelfImprove = "off"
	// SelfImproveAsk: Orb may propose changes it thinks of; each one is
	// asked in the Feed. The default.
	SelfImproveAsk SelfImprove = "ask"
	// SelfImproveAuto: changes that pass their evals and ask for no new
	// permission go live at once and land in the history with Undo; new
	// plugins and new permissions are still asked.
	SelfImproveAuto SelfImprove = "auto"
)
