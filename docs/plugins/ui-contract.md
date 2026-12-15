# Orb UI contract: micro-frontends for plugins

Status: v1, December 2026. Part of the [plugin spec](spec.md); decision in [ADR 031](../decisions/031-plugins-everything-orb-can-change.md).

A plugin can put UI in Orb's window in two ways:

1. **Orb View**, a declarative tree of semantic components (`domain.ViewNode`). The window draws it with its own
   design system: natively on Home, on pages and in the plugin's detail, and in the web shell inside goals and posts.
   This is the default. It costs no web view, always matches Orb in light and dark and in both languages, and needs no
   code.
2. **Web entry**, one self-contained HTML file in a sandboxed frame, for what a tree cannot express (a canvas, a
   drag-and-drop board, an editor). It gets Orb's theme as CSS custom properties and talks to the window only through
   the bridge in §3.

Both follow one rule from Orb's design system: **a plugin picks what a thing is, never how it looks.** It says "a stat,
rising, in the success tone", not "green, 28 px, bold". That is why plugin UI cannot drift from Orb's look, and why a
self-written plugin from Orb looks as finished as Orb's own pages.

## 1. Slots

| Slot | Where | Orb View | Web entry |
| --- | --- | --- | --- |
| `home.board` | Home's right rail, under what Orb's reply talks about. A card per view. | yes | no |
| `page` | Its own page at `/x/<plugin>/<view>`, optionally with a sidebar row | yes | yes |
| `plugin.detail` | A section on the plugin's own page under Plugins | yes | no |
| `<widget>` | A block inside a goal or a post | no | yes |

Home cards and detail sections are native only: a web view per card would cost memory on the screen Orb is on most.

## 2. Orb View v1

### 2.1 Components

Every node has a `type`, an optional `id` (for actions and keyed motion) and an optional `tone`:
`muted`, `faint`, `accent`, `success`, `danger`, `warning`, `info` (empty is the default ink).

| Type | Fields | Drawn as |
| --- | --- | --- |
| `stack` | `children`, `style`: `tight` · `related` · `group` (gap) | A column |
| `row` | `children`, `style` (gap), `align`: `start` · `center` · `end` · `between` | A row that wraps |
| `section` | `title`, `children` | A titled group |
| `divider` | — | A hairline |
| `spacer` | — | Flexible space in a row |
| `text` | `text`, `style`: `title` · `heading` · `body` · `caption` · `mono`, `lines` | Text on Orb's type scale |
| `markdown` | `text` | The same Markdown subset as comments |
| `icon` | `icon` | An icon from Orb's set |
| `badge` | `text` (a word or two) | Sunbeam badge |
| `stat` | `label`, `value`, `detail`, `trend`: `up` · `down` · `flat` | A figure with its label and trend |
| `progress` | `progress` (0–1), `label` | A bar |
| `list` | `children` of `item` | Rows of a card |
| `item` | `icon`, `title`, `detail`, `trailing`, `action` | A row; with an action, a clickable one |
| `chart` | `chart` (a ChartSpec, as goals and posts use) | Orb's chart |
| `image` | `src` (a `data:` URI) | An image, fitted |
| `time` | `until`, `style`: `countdown` · `clock` · `relative` | Live time, redrawn once a second only while shown |
| `button` | `text`, `icon`, `style`: `primary` · `secondary` · `ghost` · `danger`, `action` | Sunbeam button; one primary per view |
| `toggle` | `label`, `on`, `action` | A switch; the action gets `{"value": true/false}` |
| `select` | `label`, `options`, `value`, `action` | A dropdown; the action gets `{"value": "<option id>"}` |
| `field` | `label` or `placeholder`, `value`, `action` | A text field; the action gets `{"value": "…"}` on Return |

Limits: 200 nodes, 8 levels, 2,000 characters per text, 120 per label. `domain.ValidateView` checks all of this and
returns every problem with its JSON path.

### 2.2 Actions

| `kind` | Does | Fields |
| --- | --- | --- |
| `tool` | Calls a tool of the plugin's own connector | `tool`, `args` |
| `say` | Sends text to Orb as the user's turn, as if typed | `text` |
| `open` | Shows a page of the window | `path`: `/`, `/feed`, `/goals/<id>`, `/plugins/<id>`, `/x/<plugin>/<view>` |
| `set` | Sets one of the plugin's settings | `key`, `value` |
| `refresh` | Reads the view's source again | — |

`confirm` on an action asks first, in Sunbeam's confirm dialog, with the control's label as the button. orbd checks
every action against the plugin's permissions before it runs it (`RunViewAction`). A failing action shows its error
as a toast; it never breaks the view.

### 2.3 View files

A card or page names a view file:

```json
{
  "title": "Today",
  "icon": "timer",
  "source": { "kind": "tool", "tool": "today_view", "every": "60s", "on": ["task.done"] }
}
```

| `source.kind` | The tree comes from | Rules |
| --- | --- | --- |
| `static` | `tree` in the file itself | Checked once per generation |
| `tool` | A tool of the plugin's own connector that returns an Orb View JSON object | Read at start, every `every` (≥ 10 s) while the slot is in use, on the listed harness events (§4.5 of the spec), and on `refresh` |
| `model` | Orb's own language model, from `prompt`, with Orb's goals, posts and settings as context | `every` ≥ 10 min. The model must answer with a tree that passes `ValidateView`; one repair attempt with the problems, then the last good tree stays |

The `model` source is how Orb can grow its own UI without writing code: "keep a card on Home with what each running
goal waits on" becomes a prompt and a refresh period. Every tree is checked before it reaches State. When a source
fails, the last good tree stays and `PluginView.Problem` says why in one line, shown as a caption under the card.

Text in a view is plain text in the user's language: a `tool` source reads `ORB_LANGUAGE` from its environment, a
`model` source is told the language, and a `static` tree is translated through `locales/<lang>.json` (keys are the
English strings).

### 2.4 How the window draws a tree

- **Native** (`apps/desktop/ui/entities/plugin`, `View`): each type maps to a Sunbeam component and Orb's tokens. A card in
  `home.board` gets the board's card chrome and the view's title and icon in its header, so the tree draws only its
  body. Motion is Orb's: new nodes enter with the kit's enter transition, keyed by `id`.
- **Web**: v1 draws no trees in the web shell; a goal or post places a plugin's look with `<widget>` (§4), which is a
  web entry.

A renderer that meets a type it does not know draws nothing for that node and logs once. That keeps an older window
safe with a newer plugin.

## 3. Web entries and the bridge

### 3.1 The file

A web entry is one HTML file: inline CSS and JavaScript, no external URLs, no `fetch` to the network, no storage, no
nested frames. `orb-check`'s dynamic-asset rules apply (`packages/core/surface/dynamic.go`), so the same checker guards
plugin entries and agent-written dynamic blocks.

### 3.2 How it is served

orbd serves a live generation's entries at `/surface/plugin/<id>/<n>/<path>?sig=<hmac>` on its loopback surface server. The
signature binds the path and generation; the frame never receives the daemon's bearer token. Every response carries:

```text
Content-Security-Policy: default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline';
                         img-src data: blob:; font-src data:; connect-src 'none'; frame-ancestors mygo://localhost
```

The window draws it in `<iframe sandbox="allow-scripts">` (no same-origin, no forms, no popups, no top navigation).
`PluginView.Web` holds the signed path relative to the surface server; the desktop prefixes orbd's loopback origin.

- **Pages** (`page` slot): each view with a web entry gets its own web view in the main window, loading the shell's
  host page `plugin.html`, which frames the entry and relays the bridge to the `PluginBridge` Go service. The service
  knows the view from the calling page, so an entry can only act as itself.
- **Widgets** (§4): the work shell frames them (`render.js`) and relays the bridge to `GoalsBridge.Widget` and
  `GoalsBridge.WidgetAction`.

In both, the host answers only messages from the frame it made and tagged `orb-bridge/1`, passes only the theme
variables listed below, strips `confirm` from actions (an entry asks its own questions), and lets `open` go only to a
page of Orb (a path starting with one `/`).

### 3.3 The bridge, `orb-bridge/1`

**How does a sandboxed page invoke an action?** · [Sequence · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
sequenceDiagram
    autonumber
    participant F as Sandbox frame
    participant H as Parent shell
    participant B as Go bridge
    participant P as Plugin host
    F->>H: ready
    H->>H: Check source frame and bridge version
    H-->>F: init with scoped props and theme
    F->>H: Request action
    H->>B: Forward allowed message
    B->>P: Invoke scoped contribution
    P-->>B: Result or error
    B-->>H: Reply
    H-->>F: Deliver to originating frame
```

The parent checks the sender. The Go bridge binds an action to the calling frame before invoking the plugin.

[`shell/plugin.js`](../../apps/desktop/ui/shared/shell/plugin.js) · [`Call`](../../apps/desktop/bootstrap/plugins.go#L179) · [`RunAction`](../../apps/orbd/infrastructure/plugins/actions.go#L15)

The host keeps the daemon credential. The frame receives only its scoped bridge messages.

All messages are `postMessage` objects with `bridge: "orb-bridge/1"`. The host ignores anything else and anything
from a frame other than the one it made.

Host → frame:

| `type` | Payload | When |
| --- | --- | --- |
| `init` | `{props, theme, lang, plugin, view, settings}` | Once the frame says `ready` |
| `theme` | `{dark, vars}` | When light/dark or the theme changes |
| `props` | `{props}` | When a widget's props change after a patch |
| `result` | `{id, ok, value?, error?}` | The answer to a `call` |

Frame → host:

| `type` | Payload | Does |
| --- | --- | --- |
| `ready` | — | Asks for `init` |
| `resize` | `{height}` | Sets the frame's height (100–2,000 px) |
| `call` | `{id, action}` | Runs a view action (§2.2) through `CallViewAction` and answers with `result`; a `tool` action's `value` is the tool's JSON result, other kinds answer `null` |
| `open` | `{path}` | Same as an `open` action |

`theme.vars` are the shell's custom properties (`--canvas`, `--card`, `--text`, `--muted`, `--faint`, `--border`,
`--accent`, `--accent-text`, `--success`, `--danger`, `--warning`, `--info`, `--font-text`, `--font-display`,
`--font-mono`, `--radius-card`, `--radius-control`). An entry styles itself with them and nothing else, so it follows
light and dark and the user's theme.

A minimal entry:

```html
<!doctype html><meta charset="utf-8">
<style>body{margin:0;font:13px var(--font-text);color:var(--text);background:transparent}</style>
<div id="out"></div>
<script>
const B = "orb-bridge/1", send = (m) => parent.postMessage({bridge: B, ...m}, "*");
addEventListener("message", (e) => {
  const m = e.data; if (!m || m.bridge !== B) return;
  if (m.type === "init" || m.type === "theme") for (const [k, v] of Object.entries((m.theme || m).vars || {})) document.documentElement.style.setProperty(k, v);
  if (m.type === "init") { out.textContent = JSON.stringify(m.props); send({type: "resize", height: document.body.scrollHeight}); }
});
send({type: "ready"});
</script>
```

## 4. Widgets in goals and posts

LiteXML gains one block:

```xml
<widget id="b7" plugin="focus-timer" name="burndown">{"days":[3,5,2]}</widget>
```

- `plugin` and `name` must name a `blocks` contribution of a plugin that is on; its body is JSON props checked against
  the block's `props` schema. `orb-check` reports a missing plugin, an unknown name or bad props with a repair hint,
  like any other surface error.
- orbd lists every `blocks` contribution of a running plugin in `State.Views` with slot `widget` (`domain.SlotWidget`):
  `ID` is the block's name, `Title` its title, `Web` its signed entry. The shell looks a widget up there by plugin and
  name. If the plugin is later turned off, the shell draws a quiet placeholder with the widget's title; the document
  keeps the block, so turning the plugin back on restores it.
- Writing spec Layer 1 lists the widgets that are on, one line each, so workers know they exist.

## 5. Page tools from plugins

Running plugins add page tools (`State.Tools`, `domain.PluginTool`). The window adds those whose `pages` match the
open path to the page it declares (ADR 013), named `<plugin>__<tool>` with the plugin's name leading the description,
and runs them with `RunViewAction`, the tool's arguments merged into the action's arguments. `open` actions never
reach orbd: the window shows the page itself. A plugin page declares its own context: its view's title and the text of its tree, so Orb can
answer "what does my focus timer say?".

## 6. Themes

A theme is a named look for the Orb (spec §4.14). The window shows the picked look over the user's own design
profile (`runtime.Store.OrbStyle`): a theme's `orb` profile replaces it whole, a bare `accent` replaces only the
Orb's color. Sunbeam's controls, neutrals and status colors never change, so the one-yellow rule of the design system
holds under every theme.
