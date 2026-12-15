# Orb Plugin Spec v1

Status: v1, December 2026. Decision record: [ADR 031](../decisions/031-plugins-everything-orb-can-change.md).
Companion documents: [UI contract](ui-contract.md) (Orb View v1, the web bridge, the `<widget>` block) and
[Self-improvement](self-improvement.md) (how Orb writes, tests and ships changes to itself).

This document is written for three readers: people who write plugins, coding agents Orb asks to write one, and Orb
itself. The `orb_plugin_spec` tool returns the sections a reader asks for, so keep sections self-contained.

## 1. What a plugin is

A plugin is a folder with a manifest, `orb-plugin.json`, and the files it names. Everything Orb can change about
itself is a plugin under this spec:

- what Orb can do (skills, tool servers, worker presets);
- what Orb knows each turn (context providers, prompt fragments);
- how Orb's harness behaves (patches to the settings of Orb's built-in plugins, hooks on harness events);
- when Orb acts on its own (triggers);
- what Orb's window shows (cards, pages, widgets in goals and posts, page tools, themes);
- how a change is judged (evals).

Orb's own parts are **built-in plugins** (`orb.voice`, `orb.agent`, `orb.memory`, …) with settings. Tuning Orb is a
patch on one of them, made by another plugin, so every change has an owner, a reason, a version and an undo.

This follows DeepSeek Harness, where the persona, instructions, tools and shell are all Cordis plugins, presets are
groups of plugins, and a bundle changes a preset with a patch (`insert`, `disabled`, `config`). Orb differs in one
way: **plugin code never runs inside Orb.** Orb is two Go binaries; a plugin's code runs only as

1. a tool server (MCP over stdio or HTTP),
2. a hook command (a process that reads JSON on stdin and writes JSON on stdout), or
3. a sandboxed web view (an iframe with no network, talking to the window over a typed bridge).

Everything else in a plugin is data that Orb checks before it takes effect.

## 2. Folder layout

| Path under `<data>/plugins/` | Contents |
| --- | --- |
| `<id>/` | one installed plugin (a folder, or a link to a dev folder) |
| `<id>/orb-plugin.json` | the manifest (§3) |
| `<id>/locales/zh-Hans.json` | translated name, description and view text (optional) |
| `<id>/skills/<name>/SKILL.md` | skills (§4.1) |
| `<id>/prompts/*.md` | prompt fragments (§4.3) |
| `<id>/ui/*.json` | Orb View files (§4.10, ui-contract.md) |
| `<id>/ui/*.html` | web entries for pages and widgets (ui-contract.md) |
| `<id>/hooks/…` | hook commands (§4.5) |
| `<id>/bin/…` | tool servers (§4.2) |
| `<id>/evals/*.jsonl` | eval cases (§4.15) |
| `.drafts/<id>/` | plugins Orb is writing; never loaded |
| `.archive/<id>/<n>/` | a copy of every generation that ran, for rollback |
| `state.json` | orbd's own record: enabled, granted permissions, live generation, settings |

`<data>` is `~/Library/Application Support/Orb` unless `ORB_DATA_DIR` says otherwise. Only orbd writes
`state.json`, `.archive/` and the live folders of Orb-made plugins. Plugin files never hold secrets: a plugin that
needs a key names a Keychain entry and asks for the `secrets` permission (§6).

## 3. The manifest

```json
{
  "spec": 1,
  "id": "focus-timer",
  "name": "Focus timer",
  "version": "1.2.0",
  "description": "A focus timer on Home that Orb can start for you.",
  "icon": "timer",
  "author": "Steven",
  "engines": { "orb": ">=0.9" },
  "requires": ["orb.voice"],
  "permissions": ["window", "speak"],
  "settings": {
    "type": "object",
    "properties": {
      "minutes": { "type": "integer", "title": "Minutes", "minimum": 5, "maximum": 90, "default": 25 }
    }
  },
  "contributes": {
    "connectors": [{ "id": "timer", "command": "bin/timer", "args": ["--mcp"] }],
    "cards": [{ "id": "today", "slot": "home.board", "view": "ui/today.json" }],
    "tools": [{ "name": "start_focus", "description": "Start a focus block.", "risk": "write",
                "pages": ["*"], "action": { "kind": "tool", "tool": "start" } }],
    "evals": [{ "file": "evals/basic.jsonl" }]
  }
}
```

| Field | Rule |
| --- | --- |
| `spec` | `1`. A manifest with another number is refused with the spec version Orb supports. |
| `id` | `^[a-z0-9][a-z0-9-]{1,47}$`, unique among installed plugins. `orb.` is reserved for built-in plugins. |
| `name` | At most 40 characters. Shown as is; translated in `locales/<lang>.json`. |
| `version` | Semantic version. A new generation does not need a new version, but the history shows both. |
| `description` | At most 120 characters, one sentence, what it does for the user. |
| `icon` | An icon name from Orb's set (Lucide names) or a file in the folder (PNG, SVG without script, ≤ 64 KB). |
| `author` | Free text. Orb writes `"Orb"` for plugins it made; the history records who made each generation anyway. |
| `engines.orb` | A semver range. Orb refuses a plugin it is too old for. |
| `requires` | Plugin IDs, optionally `@range`. A plugin starts after what it requires, and stops before it. Like Cordis `inject`, a missing requirement keeps the plugin off with a problem, not broken. |
| `permissions` | §6. Strings `kind` or `kind:scope`. |
| `settings` | A JSON Schema object the window draws as a form (§5). |
| `contributes` | §4. Every key is optional. Unknown keys are refused, so a typo is caught. |

## 4. Contribution points

Each contribution is registered in the plugin's scope. Turning the plugin off, or swapping in a new generation,
disposes the whole scope, so nothing a plugin added outlives it (Cordis `ctx.effect` semantics).

### 4.1 `skills`

```json
"skills": [{ "path": "skills/release-notes" }]
```

A folder with a `SKILL.md` (frontmatter `name`, `description` ≤ 60 characters, body ≤ 100,000 characters), as Orb's
skill library already reads ([ADR 020](../decisions/020-self-evolving-harness-skill.md)). It appears in Plugins →
Skills with the plugin as its owner.

### 4.2 `connectors`

```json
"connectors": [
  { "id": "timer", "command": "bin/timer", "args": ["--mcp"], "env": { "TZ": "Europe/Ljubljana" } },
  { "id": "linear", "url": "https://mcp.linear.app/sse", "secret": "linear-token" }
]
```

An MCP server, local (`command`, resolved inside the plugin folder; needs `exec`) or remote (`url`; needs
`network:<host>`). `secret` names a Keychain entry passed as a bearer token; it needs `secrets:<entry>`. Its tools
are available to Orb and, under the plugin's permissions, to views and page tools of the same plugin. It appears in
Plugins → Connectors with its MCP icon.

A local connector speaks MCP over stdio: one JSON-RPC message per line, as the MCP SDKs do (orbd also reads
`Content-Length` framing from a server that answers that way). `examples/plugins/focus-timer/bin/timer` is a complete
one in plain `sh`.

A plugin's commands (local connectors and hooks) start in the plugin folder with a small environment: `PATH`, `HOME`,
`USER`, `LOGNAME`, `SHELL`, `TMPDIR`, `LANG`, `LC_ALL`, `LC_CTYPE`, `TZ`, plus `ORB_PLUGIN_SETTINGS`, `ORB_LANGUAGE`
and the connector's own `env`. They never inherit orbd's other variables, which may hold API keys: a plugin that
needs a secret names a Keychain entry.

Orb's agents reach a running plugin's tools over MCP at `/surface/plugin-mcp/<id>` on the loopback surface server,
with a per-run token that only that plugin's configuration carries.

### 4.3 `prompts`

```json
"prompts": [{ "slot": "voice.instructions", "file": "prompts/brief.md" }]
```

A fragment added to one of Orb's prompt slots. Needs `harness`.

| Slot | Where it goes | Budget (all plugins together) |
| --- | --- | --- |
| `voice.persona` | Who Orb is and how it sounds. `"mode": "replace"` is allowed here only, and one plugin at a time. | 600 characters |
| `voice.instructions` | Appended to the voice agent's instructions. | 1,600 characters |
| `agent.main` | Appended to the Main Agent's system prompt (planning, goals, dispatch). | 3,000 characters |
| `agent.worker` | Appended to every goal branch's instructions. | 2,000 characters |
| `surface.writing` | Appended to the writing spec `orb_surface_open` returns (Layer 1). | 2,000 characters |
| `memory.consolidate` | Appended to the consolidator's instructions. | 800 characters |

Fragments are added in plugin order (built-in first, then by install time) under a heading with the plugin's name,
so a reader of the composed prompt knows where each line came from. Orb's own rules (safety, approvals, tool use,
the delivery invariant) are not slots and cannot be replaced. A fragment that would overflow its slot's budget fails
the check.

A fragment is a Markdown list. Each top-level bullet may carry an id as a trailing comment, `<!-- id: short-replies
-->`; the checker gives bullets without one a stable id from their position. A new generation of a fragment Orb wrote
must keep at least half of the previous generation's bullet ids: it edits, adds or drops bullets and does not
rewrite the fragment (self-improvement §5). The user's own edits are not limited.

### 4.4 `patches`

```json
"patches": [{ "plugin": "orb.voice", "settings": { "endpoint_ms": 700 } }]
```

Changes settings of another plugin, built-in ones included. Each value is checked against the target's settings
schema (type, enum, minimum, maximum), so a patch can only move a setting within the range the target allows. Needs
`harness` when the target is built in. A protected built-in plugin (§7) takes no patches. Two running plugins that
patch the same key conflict: the later one fails the check and names the earlier one. The detail page of the target
shows every patched key, its value and which plugin set it (`Plugin.Patched`).

### 4.5 `hooks`

```json
"hooks": [{ "event": "tool.before", "match": "shell|write", "command": "hooks/guard", "timeout_ms": 1500 }]
```

A command run on a harness event. Needs `exec`. It reads one JSON object on stdin and may write one on stdout.

| Event | Payload | What the hook may return |
| --- | --- | --- |
| `session.start` | the voice session's language and page | `context` (≤ 500 characters, added once) |
| `turn.user` | the user's final words, the page | `context` for this turn |
| `turn.done` | the user's words and Orb's reply | nothing (observe only) |
| `tool.before` | tool name, arguments, who asked (voice, main agent, branch) | `decision`: `deny` or `ask`, with `reason` |
| `tool.after` | tool name, arguments, result summary | nothing |
| `task.done` | goal, branch, status, summary | nothing |
| `goal.opened`, `goal.done` | the goal | nothing |
| `feed.posted` | the post's kind, headline and topic | nothing |

**Hooks narrow; they never widen.** `tool.before` may deny a call or turn it into a question for the user; it can
never allow what Orb's permission ceiling or approval policy would refuse or ask about. A hook that times out, crashes
or prints something else is ignored for that event (fail open, because it can only narrow) and counts against the
plugin's health (§8). Hooks run off the voice path: `turn.user` has a 300 ms budget and is skipped past it. The
staging dry run gives a hook up to 20 seconds to start, not its own `timeout_ms`: every generation is a fresh copy, and
macOS assesses a new executable on its first run.

### 4.6 `triggers`

```json
"triggers": [{ "id": "morning", "kind": "cron", "spec": "0 9 * * 1-5", "prompt": "Brief me on what changed overnight." }]
```

The kinds Orb's trigger engine already runs: `cron`, `interval`, `once`, `file_watch`, `url_watch`,
`session_finished`, `webhook`. A plugin's `interval` is a schedule (`15m` runs every fifteen minutes; under a minute is
refused). A plugin's `webhook` is accepted in the manifest but not bound yet: orbd has no authenticated inbound route,
and one would let the network wake Orb. A plugin trigger starts in `observe` (it posts what it would do) until the user
arms it on the Triggers page, like any trigger Orb sets up itself.

### 4.7 `agents`

```json
"agents": [{ "id": "reviewer", "name": "Careful reviewer", "instructions": "prompts/reviewer.md",
             "tools": "read-only", "model": "deepseek-v4" }]
```

A worker preset for goal branches, as a DSH preset is a set of plugins for a session: instructions, a tool policy
(`read-only` or `default`) and, optionally, a model from the worker models Orb can pick ([ADR 030](../decisions/030-worker-model-selection.md)).
The Main Agent may dispatch a branch with it. It never widens a branch's permissions past the goal's ceiling.

### 4.8 `context`

```json
"context": [{ "id": "calendar", "tool": "today_events", "every": "turn", "max_chars": 600 }]
```

A tool of the plugin's own connector whose text result is added to the Main Agent's context each turn (`turn`) or
once per voice session (`session`). Results are cached for 60 seconds and capped at `max_chars` (≤ 1,500). A slow
provider is skipped for that turn (400 ms).

### 4.9 `intents`

```json
"intents": [{ "phrases": ["start focusing", "开始专注"], "action": { "kind": "tool", "tool": "start" } }]
```

A spoken shortcut. The voice agent sees intents as one line each in its tool list and may run the action when the
user says something with that meaning. Reserved in v1: checked and listed, not yet offered to the voice agent.

### 4.10 `cards`

```json
"cards": [{ "id": "today", "slot": "home.board", "view": "ui/today.json", "order": 10 }]
```

An Orb View in a slot of the window (`home.board` or `plugin.detail`). Needs `window`. The view file declares where
its tree comes from (`static`, `tool` or `model`) and when to read it again. See [ui-contract.md](ui-contract.md).

### 4.11 `pages`

```json
"pages": [{ "id": "timer", "title": "Focus", "icon": "timer", "view": "ui/page.json", "sidebar": true }]
```

A page at `/x/<plugin>/<id>`: an Orb View (`view`) or a web entry (`entry`, a single HTML file). `sidebar` adds a
row under Orb's sections. Needs `window`.

### 4.12 `blocks`

```json
"blocks": [{ "name": "burndown", "title": "Burndown", "entry": "ui/burndown.html", "props": { "type": "object" } }]
```

A widget that Orb and its workers can place in goals and posts with
`<widget plugin="focus-timer" name="burndown">{"days":[…]}</widget>`. `orb-check` refuses a widget whose plugin is not
on, whose name it does not declare, or whose props fail the declared schema. Needs `window`.

### 4.13 `tools`

```json
"tools": [{ "name": "start_focus", "description": "Start a focus block.", "risk": "write",
            "parameters": { "type": "object", "properties": { "minutes": { "type": "integer" } } },
            "pages": ["/", "/x/focus-timer/timer"], "action": { "kind": "tool", "tool": "start" } }]
```

A page tool ([ADR 013](../decisions/013-open-page-as-orb-tools.md)) Orb may use while the user has one of `pages`
open (`"*"` for all). `risk` is enforced as for Orb's own page tools: `read` runs, `write` only while answering the
user, `destructive` after a spoken confirmation. The tool's arguments are merged into the action's arguments.

### 4.14 `themes`

```json
"themes": [{ "id": "dusk", "name": "Dusk", "orb": { "material": "glass", "color": "#7c6cf2", "eyes": "round" } },
           { "id": "mint", "name": "Mint", "accent": "#2fb38a" }]
```

A named look for the Orb: a full design profile (`orb`, [ADR 028](../decisions/028-expressive-orb-and-design-profile.md))
or just its color (`accent`, from which the Orb's lit and turned-away tones are derived). The user picks a look in
Settings → Appearance; while it is picked it shows over their own profile, and picking "Orb's own" brings their profile
back. Changing any appearance control while a look is picked makes it the user's own profile. A theme cannot change
neutrals, status colors, Sunbeam's controls, type or spacing: yellow stays the one primary action
([design system](../frontend/design-system.md)), and plugins choose a mood, not a new design system.

### 4.15 `evals`

```json
"evals": [{ "file": "evals/basic.jsonl" }]
```

Cases that judge the plugin, run before any generation of it goes live (see [self-improvement.md](self-improvement.md)).
One JSON object per line:

```json
{"id": "starts-timer", "say": "start a 25 minute focus block", "expect": {"tool": "start_focus", "args": {"minutes": 25}}}
{"id": "short-reply", "say": "what's on today?", "expect": {"reply_max_chars": 240}}
{"id": "card-valid", "view": "today", "expect": {"valid": true}}
```

## 5. Settings forms

`settings` is a JSON Schema object with `properties` only, each one of: `string` (with `enum` and optional
`x-labels` for its options), `integer` or `number` (with `minimum` and `maximum`), `boolean`. Each property needs a
`title` (≤ 40 characters) and may have a `description` (shown in a tooltip) and a `default`. Nested objects, arrays and
free `string` values longer than 200 characters are not drawn and fail the check. Orb's window draws an enum with more
than two options as a dropdown, two options as a segmented control, a boolean as a switch, and a number as a stepper.
Values are saved by orbd; a plugin reads them from `ORB_PLUGIN_SETTINGS` (JSON) in its tool servers and hooks.

## 6. Permissions

| Permission | Lets the plugin |
| --- | --- |
| `network:<host>` | reach that host from a remote connector or a web entry's data calls through Orb (never from the web view itself) |
| `files.read:<folder>` | read a folder (passed to its commands; `~` allowed) |
| `files.write:<folder>` | write a folder |
| `exec` | run its own commands: local connectors and hooks |
| `feed` | post to the Feed through Orb |
| `speak` | make Orb say something unprompted (still under quiet hours and proactivity) |
| `settings` | change the user's settings through an action (each change lands in the history) |
| `harness` | add prompt fragments and patch built-in plugins |
| `window` | add cards, pages, widgets, page tools and themes |
| `secrets:<entry>` | read that Keychain entry, passed to its connector, never shown to it in a view |

A plugin's own folder and its data folder (`<data>/plugin-data/<id>/`) need no permission. Turning a plugin on asks for
every permission not yet granted, in one Feed post that says in plain words what the plugin will be able to do
([ADR 012](../decisions/012-proactive-offers-feed-approvals-plugins.md): approvals live in the Feed). A new generation
that asks for more than the live one asks again before it goes live; one that asks for the same or less goes live
under the rules in §8.

## 7. Built-in plugins

Orb's parts are listed as built-in plugins so the user can see what Orb is made of, turn off the optional ones, and
see what other plugins change in them. The v1 catalog (the backend owns the exact settings, each wired to a real knob):

| ID | Optional | Protected | Settings (examples) |
| --- | --- | --- | --- |
| `orb.voice` | no | no | end-of-turn wait, continuation wait, onset, backchannel window, stage length |
| `orb.agent` | no | no | parallel branches, dispatch gate thresholds |
| `orb.memory` | no | no | memory injection limit, consolidate when idle |
| `orb.surface` | no | no | routing budget, voice-note enrichment timeout |
| `orb.lookout` | yes | no | patrol interval |
| `orb.inherit` | yes | no | offer other agents' setups |
| `orb.appearance` | yes | no | let Orb change its own look |
| `orb.approval` | no | **yes** | the permission ceiling and approval policy |
| `orb.plugins` | no | **yes** | the plugin host |
| `orb.evals` | no | **yes** | the evaluator and the frozen suite |

Protected plugins take no patches, no prompt slot reaches their rules, and no hook can widen them. They are what Orb
must never change about itself (see [self-improvement.md](self-improvement.md)).

## 8. Lifecycle and hot swap

**When does a new generation replace the current one?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    F["Install or file change"] -->|read manifest| C{"Checks pass?"}
    C -->|No| I["Report invalid candidate"]
    C -->|Yes| A["Archive generation"]
    A -->|review grants| G{"Activation allowed?"}
    G -->|Disabled| O["Keep inactive"]
    G -->|Needs consent| P["Show proposal"]
    P -->|Not now| O
    P -->|Approved| S["Stage in separate scope"]
    G -->|Allowed| S
    S -->|Failure| K["Keep previous live scope"]
    S -->|Success| L["Swap at safe turn boundary"]
    L -->|release resources| D["Dispose previous scope"]
```

Approval allows staging. Only successful staging replaces the live scope, so a broken candidate leaves the current generation running.

[`Reload`](../../apps/orbd/infrastructure/plugins/lifecycle.go#L102) · [`plugins/stage.go`](../../apps/orbd/infrastructure/plugins/stage.go)

- **Check** (`orb plugin check`, the `orb_plugin_check` tool) parses the manifest, resolves every file, validates
  views (Orb View v1), settings schemas, eval files, prompt budgets, patch ranges and conflicts, hook and connector
  commands, and permissions against contributions (a card without `window` fails). It returns every problem with
  file, line and a hint, so an author fixes them in one pass.
- **Generation.** Every time a plugin's files change and check clean, orbd records a new generation `n+1` and copies
  the folder to `.archive/<id>/<n+1>/`. The history keeps the last 20.
- **Hot swap.** A new generation is started in a staging scope (connectors started and listed, views resolved once,
  hooks dry-run with an empty payload). Only when that succeeds is the live scope swapped for it, in one step, and the
  old scope disposed. If staging fails, the live generation keeps running and the new one is marked invalid with its
  problems. Nothing needs a restart of orbd or the window; the window redraws from the next State.
- **When a new generation goes live:**
  - a user plugin linked from a dev folder (`"dev": true` in `state.json`, set by `InstallPlugin` on a link): at
    once, on save, when its permissions did not grow;
  - an Orb-made plugin: under Settings → Self-improvement (`off`, `ask`, `auto`, see self-improvement.md);
  - any plugin whose permissions grew: after the user allows them in the Feed.
- **Health.** A connector that exits, a view source that fails, or a hook that misbehaves counts against the plugin.
  Three failures in ten minutes mark it `failed`: orbd restores the previous generation if there is one, or turns the
  plugin off, posts what broke to the Feed, and records the change in the history.
- **Rollback** makes any archived generation live again through the same staging step.
- **Remove** turns the plugin off, disposes its scope, and moves its folder to the Trash. Its archive stays until the
  history no longer needs it.

## 9. Compatibility with other harnesses

`InstallPlugin` takes a folder, a link to a dev folder, or a git address (`https://…`, `git@…`, or a path ending in
`.git`). A git address is cloned shallowly without submodules, over https, ssh or a local path only; an address
that starts with `-` is refused, so nothing reaches git as an option. The clone is checked like any folder before
anything runs.

It also accepts a folder in another harness's plugin format and maps what Orb can run:

| Format | Read | Maps to |
| --- | --- | --- |
| Claude Code plugin (`.claude-plugin/plugin.json`) | `skills/`, `.mcp.json`, `hooks/hooks.json` | skills, connectors, hooks (`PreToolUse` → `tool.before`, `PostToolUse` → `tool.after`, `UserPromptSubmit` → `turn.user`, `SessionStart` → `session.start`, `Stop` → `turn.done`) |
| Codex / Agent Skills (`SKILL.md` folders) | skills | skills |
| Gemini CLI extension (`gemini-extension.json`) | `mcpServers`, `contextFileName` | connectors, an `agent.main` prompt fragment |

What Orb cannot run (slash commands, sub-agent definitions tied to that harness, Cordis JavaScript plugins) is listed
as a problem, not silently dropped. The mapped plugin gets an `orb-plugin.json` written next to the original files, so
it is an ordinary Orb plugin from then on.

## 10. Versioning of this spec

`spec: 1` is frozen once shipped. Additive fields are allowed within v1 when an older Orb can ignore them safely; a
plugin that needs one names the Orb version in `engines.orb`. Anything else is `spec: 2`.
