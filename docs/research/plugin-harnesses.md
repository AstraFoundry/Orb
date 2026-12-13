# Plugin harnesses

Date: 2026-12-13. Read against npm, official docs, GitHub sources, and the local checkouts named below. This note is the ground for a plugin-first Orb: one spec for tools, skills, connectors, triggers, prompt fragments, harness policy, UI, themes, and evaluators, with the agent able to author, check, and hot-swap a plugin without restarting `orbd` or the desktop.

Orb already has pieces of this. [ADR 009](../decisions/009-microfrontend-surfaces-and-goals.md) renders Goal and Feed in a MyGo `WKWebView` and sandboxes interactive HTML. [ADR 012](../decisions/012-proactive-offers-feed-approvals-plugins.md) puts every approval in the Feed and groups skills and connectors on one Plugins page. [ADR 013](../decisions/013-open-page-as-orb-tools.md) makes the open page a set of declared tools. [ADR 020](../decisions/020-self-evolving-harness-skill.md) lets the agent revise `SKILL.md` only through an explicit manage call. [ADR 028](../decisions/028-expressive-orb-and-design-profile.md) stores appearance as checked data. The harnesses below are the prior art for making the rest of that a plugin.

## Sources

| Source | What was checked | Revision or version |
| --- | --- | --- |
| npm `@deepseek-ai/dsh`, `@deepseek-ai/cordis`, and the `dsh-client-ui-*` packages | `npm view` descriptions and dependency pins | `dsh` **0.2.2-rc.5** (engines `node >= 24.9.0`, depends on `@deepseek-ai/cordis` `~4.1.0`); published `@deepseek-ai/cordis` **4.2.0**. Client UI descriptions below are the **0.2.2-rc.5** tarball texts |
| [deepseek-ai/deepseek-harness](https://github.com/deepseek-ai/deepseek-harness) | Plugin-manager README on `master`; loader README; `vendor/cordis/src/context.ts` and `vendor/loader/src/config/isolate.ts` at `47f94385`; tutorials on [deepseek-harness.github.io](https://deepseek-harness.github.io/deepseek-harness/en/develop/basic/publish) | Docs and `master` as fetched 2026-12-13. Ahead of the prototype pin |
| `.workspace/refs/dsh-superagent-prototype` | `package.json` `dsh` field, `cordis.patch.yml` | Local checkout of [deepseek-ai/dsh-superagent-prototype](https://github.com/deepseek-ai/dsh-superagent-prototype) `8c32a9dc`. Pins `@deepseek-ai/cordis` **4.0.5-alpha.1** and `@deepseek-ai/dsh-*` **0.2.1-alpha.2** |
| [cordiverse/cordis](https://github.com/cordiverse/cordis/) | README: Shigma's meta-framework; paper titled *A Programming Paradigm for Spatiotemporal Composability* (arXiv link on that README; id not re-fetched here) | Fetched 2026-12-13 |
| Claude Code docs | [Plugins overview](https://code.claude.com/docs/en/plugins/overview), [manifest](https://code.claude.com/docs/en/plugins/manifest-reference), [components](https://code.claude.com/docs/en/plugins/components), [CLI](https://code.claude.com/docs/en/plugins/cli-reference), [security](https://code.claude.com/docs/en/plugins/security) | Fetched 2026-12-13 |
| [badlogic/pi-mono](https://github.com/badlogic/pi-mono) `packages/coding-agent/docs/extensions.md` and `docs/tui.md` | Extension API, `/reload`, TUI components | `main` as fetched 2026-12-13 |
| `.workspace/refs/pi-dynamic-workflows` | `package.json` `pi.extensions`, README | Local checkout; package **1.0.1** |
| Codex, Cursor / Grok Build, Gemini CLI, OpenCode, Kimi, Qwen, Hermes | Official pages linked in each section | Fetched 2026-12-13 |
| `.workspace/refs/hermes-agent` | `website/docs/user-guide/features/plugins.md` | Local checkout, matches the published plugins page |
| `.workspace/refs/Qwen-Live-Harness` | README has no plugin manifest | Local checkout. Upstream README describes a voice desktop that delegates over ACP, not a plugin host. [Qwen-Live-Harness](https://github.com/QwenLM/Qwen-Live-Harness) v1.0.0 noted on the fetched README as 2026-09-21 |
| UI prior art | VS Code, Figma, Raycast, Obsidian, Module Federation, single-spa, MDN, MCP Apps, OpenAI plugins UI, AG-UI, A2UI | Linked in [§5](#5-ui-extension-prior-art) |

The prototype and current npm are not the same tree. Where they disagree, the prototype is cited as the file on disk, and npm **0.2.2-rc.5** or the harness docs site as the later public contract.

---

## 1. DeepSeek Harness and Cordis

Cordis is the plugin kernel. DeepSeek Harness (`dsh`) is a composition of Cordis plugins: model adapter, tools, session log, and the agent loop are plugins, so a profile is a configuration of plugins rather than a patched binary. The npm description of `@deepseek-ai/cordis` **4.2.0** is "Meta-Framework for Modern JavaScript Applications." The package lives in [deepseek-harness `vendor/cordis`](https://github.com/deepseek-ai/deepseek-harness/tree/master/vendor/cordis). Upstream is [cordiverse/cordis](https://github.com/cordiverse/cordis/), maintained by Shigma. The loader file on that tree is still titled `@cordisjs/plugin-loader` ([vendor/loader/README.md](https://github.com/deepseek-ai/deepseek-harness/blob/master/vendor/loader/README.md)), which is the Koishi-era package name: Cordis was the plugin runtime Koishi grew, then published on its own, then vendored into the harness. DSH publishes the loader as `@deepseek-ai/cordis-plugin-loader` (npm description at **1.1.0**: "Plugin loader for cordis"). `@deepseek-ai/dsh` **0.2.2-rc.5** depends on `@deepseek-ai/cordis-plugin-loader` `~1.1.0` and `@deepseek-ai/dsh-hmr` **0.2.2-rc.5** ("Coordinated module and profile configuration hot reload").

### Manifest

Two manifests, both under `package.json`'s `dsh` key ([Package and install a plugin](https://deepseek-harness.github.io/deepseek-harness/en/develop/basic/publish)):

- A **bundle** is an npm package. `dsh.bundle.patch` is a `cordis.patch.yml` path, or an ordered list of patch files. The patch is the contribution. A package without `dsh.bundle` installs as a library and activates no layer.
- A **profile** is a directory under `$DSH_HOME/profiles/<name>`. `dsh.profile.bundles` is the ordered list of bundles. `dsh --profile <name>` boots that composition.

The prototype's own manifest (`package.json`, pin **0.2.1-alpha.2**):

```json
"dsh": {
  "bundle": { "patch": "./cordis.patch.yml" },
  "client": {
    "platform": "web",
    "inject": [
      "@deepseek-ai/dsh-client-locale",
      "@deepseek-ai/dsh-client-ui-settings",
      "@deepseek-ai/dsh-client-ui-renderer",
      "@deepseek-ai/dsh-client-ui-layout",
      "@deepseek-ai/dsh-client-ui-sidebar",
      "@deepseek-ai/dsh-client-ui-workspace"
    ]
  },
  "manifestVersion": 1
}
```

`dsh.client.inject` names **packages**, not service short names. `platform` is `web`. Compatibility is `engines.dsh` as a SemVer range (example on the publish page: `>=0.2.0 <0.3.0`). If that field is absent, install and startup check `@deepseek-ai/dsh*` peer ranges instead. A miss refuses the bundle before it runs.

### What a plugin can add

A plugin module exports `name`, optional `inject`, optional `Config`, and `apply(ctx, config)`. Inside `apply` it registers services, tools, event listeners, and effects. The tutorials treat `ctx.tools`, `ctx.llm`, and `ctx.agents` as services other plugins consume by name ([Services](https://deepseek-harness.github.io/deepseek-harness/en/develop/cordis-tutorial/03-services)).

The prototype's patch shows the contribution kinds the product actually composes (`cordis.patch.yml`):

- App plugins (`dsh-superagent`, GitHub watch, Feishu watch).
- An **agent preset** (`@deepseek-ai/dsh-agent-preset`, npm **0.2.2-rc.5** description: "Declare an Agent capability composition in Cordis YAML"). Config fields in the prototype: `id`, `name`, `description`, `order`, and a nested `plugins` list. That list is the preset: persona, instructions, time context, shell, file tools, skills, compaction, subagents, todos, web. The worker preset and the router preset are two such rows. The file's own comment says a preset row has no setting that hides it from the preset picker, so the name and description say who it is for. The plugin-manager README says agent-preset rows stay read-only in the Web Plugins page.
- Prompt fragments: `@deepseek-ai/dsh-persona` (`prefix` with a `{{model}}` token), `@deepseek-ai/dsh-agent-instructions` (`maxBytes: 65536`).
- Tools and policy knobs as plugin config: shell timeout, job wait, filesystem `write: false` / `edit: false`, web `fetch: false`, compaction thresholds.

`cordis:group` is the module name of a group entry. The prototype writes:

```yaml
- id: shell
  name: cordis:group
  group: true
  isolate:
    shell: true
  config:
    - id: bash-sandbox
      name: '@deepseek-ai/dsh-bash-sandbox'
      disabled: !!js process.platform === 'win32'
      config:
        timeoutMs: 5000
```

The loader README defines `group: true` as an entry whose `config` is a child list that loads and unloads as one unit. `disabled` is a boolean or a `!!js` expression. `insert` adds rows. A later layer that names the same `id` replaces that row's **entire** `config`, it does not deep-merge keys (publish tutorial). The plugin manager's enable/disable writes only `disabled` into the last matching override in the profile's `cordis.patch.yml`, and omits the override when the bundles already produce the requested state.

### Lifecycle

| Step | Behavior | Source |
| --- | --- | --- |
| Install | `dsh plugin --profile <name> add <spec>` forwards to pnpm in the profile directory and appends the bundle to `dsh.profile.bundles` when the package declares `dsh.bundle` | [Publish](https://deepseek-harness.github.io/deepseek-harness/en/develop/basic/publish) |
| Enable / disable | Bundle toggle edits the ordered bundles list. A plugin toggle edits `disabled`. Disabling a bundle keeps the dependency | [plugin-manager README](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/boot/plugin-manager/README.md) |
| Load | Loader imports `name`, validates config, waits on `inject`, runs `apply` | Loader README; [services tutorial](https://deepseek-harness.github.io/deepseek-harness/en/develop/cordis-tutorial/03-services) |
| Pending | Missing `inject` services leave the fiber PENDING. No crash, no partial `apply` | Same |
| Reload | `@deepseek-ai/dsh-hmr` watches files. Save unloads the old fiber (effects unwind) and runs `apply` again. Editing the YAML diffs entries by stable `id`. An entry without an `id` is treated as removed-plus-added on every read | [Composition and HMR](https://deepseek-harness.github.io/deepseek-harness/en/develop/cordis-tutorial/06-composition-and-hmr) |
| Config-only change | A `.volatile()` schema field updates in place and does not remount. Other config changes remount | [Configuration](https://deepseek-harness.github.io/deepseek-harness/en/develop/cordis-tutorial/05-config) |
| Dispose | Unload removes services, listeners, and effects registered by that fiber. Dependents of a removed service unload and reload when it returns | Services tutorial |
| Update | `updateBundle` removes then installs, with restore on failure. Without HMR the result is `restart-required` (`no-hmr`, `package-moved`, or a module that cannot reload live) | Plugin-manager README |
| Remove | `dsh plugin remove` drops the dependency and the layer | Publish tutorial |

Layer order, later wins per row: bundle list (`@deepseek-ai/dsh-base` first), profile `cordis.patch.yml`, `$DSH_HOME/cordis.patch.yml`, then each `--patch` argument.

With HMR, a plugin-manager change applies in the running process. Without it, the composition stays until restart. The README is explicit that installed **host** code executes in-process, outside the workspace sandbox.

### Services, inject, and isolate

`Context` is a proxy. `ctx.plugin()` returns a fiber. `inject: ['greeter']` holds the consumer until that service exists, and unloads it if the provider disappears. Optional capabilities use `ctx.get('name')` instead of `inject`.

`isolate` is a **service-resolution** realm, not a process sandbox. From `vendor/cordis` `context.ts` (`47f94385`): `isolate(name, label?)` makes a child context where that service name resolves under a new label; the same label joins scopes. The loader maps the YAML form (`vendor/loader/src/config/isolate.ts`):

| YAML | Realm |
| --- | --- |
| key absent | inherit the parent mapping |
| `isolate: { shell: true }` | this entry's private realm |
| `isolate: { shell: 'blue' }` | a named realm shared by every entry that picks `blue` |

The prototype uses `isolate: { shell: true }` so a preset's shell does not leak into another preset, and the same for `compaction` and `toolResultPruner`. A third-party reading of that loader (and the loader source itself) states the limit in one sentence: isolation does not confine the filesystem, the network, the process, or JavaScript globals. Those need the sandbox subsystem.

`intercept` is a separate map: per-plugin config merged into a service. It is not a substitute for `inject` or `isolate`.

### Permissions and approval

Sandbox mode and approval policy are two knobs, bundled by permission presets ([Permission presets](https://deepseek-harness.github.io/deepseek-harness/en/reference/subsystems/permission-presets), [Sandbox](https://deepseek-harness.github.io/deepseek-harness/en/reference/subsystems/sandbox), [Approval](https://deepseek-harness.github.io/deepseek-harness/en/reference/subsystems/approval)):

- Sandbox modes: `read-only`, `workspace-write`, `danger-full-access`. The first two confine **file** effects. `danger-full-access` skips `ctx.sandbox`. Network and process visibility are outside this vocabulary. Enforcement is reported as `full` or `partial`.
- Approval policies: `ask` (answerer chain; no answerer means `unavailable`) and `never` (every ask is `rejected`, no prompt).

Shipped presets: `workspace-write` (`workspace-write` + `ask`) and `danger-full-access` (`danger-full-access` + `never`). The names `custom` and `auto` are reserved. The Web "Full access / Standard mode" control is this preset selector, not a separate sandbox.

The `plugin_manager` tool is on in the Standard, PTC, and Creator presets. Every tool action needs `danger-full-access` or a per-call approval. Under a lower sandbox, `ask` prompts; `never`, a rejection, or a missing approval channel blocks the call. An approval does not change the session's permission mode. Dependency **build scripts** are a second gate: pnpm refuses them until `allowBuilds` records the package, and the Web page offers "Allow these scripts and retry." The publish tutorial says that allowance executes package code at install time, outside the agent sandbox, and tells the user to pin a git commit.

Git installs from an untrusted host are called out the same way: a `prepare` script runs only after that allowlist, and a tarball or a registry publish avoids the script.

### Configuration schema

Plugins export a Schemastery `Config` (npm `@deepseek-ai/schemastery`; the prototype pins **3.18.5-alpha.1**, current `dsh` depends on `~3.19.0`). Cordis accepts any Standard Schema; a plain object named `Config` does not validate. Invalid config fails the load with a path-qualified error and the fiber goes FAILED. Defaults fill omitted fields. `.volatile()` fields update without remount. The generated [config catalog](https://deepseek-harness.github.io/deepseek-harness/en/reference/config-catalog) is checked against the runtime schema in CI.

Because a higher patch layer replaces the whole `config` object, a one-key override drops sibling keys back to schema defaults. Authors put defaults on the schema, not on a lower layer.

### Versioning and distribution

- `engines.dsh` or DSH peer ranges. Exact exemptions live in the profile's `compatibility.json` and require `acceptRisk: true` for one `package@version` against one runtime version. They do not carry to the next DSH upgrade ([plugin-manager README](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/boot/plugin-manager/README.md)).
- Distribution: npm spec, `file:` / `link:`, git (`github:owner/repo#commit`), or a `pnpm pack` tarball. Official bundles resolve from the `dsh` installation, not from the profile's pnpm tree.
- Market: the in-repo package `@deepseek-ai/dsh-experimental-plugin-market-bundle` is a dependency of `dsh` **0.2.2-rc.5**. Third-party markets (for example [mengxingGG/dsh-plugin-marketplace](https://github.com/mengxingGG/dsh-plugin-marketplace)) search the GitHub topic `dsh-plugin`, require `dsh.bundle.patch` on the repo, and install through `dsh plugin`. Their README says third-party lifecycle scripts run as the local user, and the installer strips environment variables whose names contain `KEY`, `SECRET`, `TOKEN`, or `PASSWORD` before those scripts. The client half contributes a `settings.plugins.tab` (wording from that README) and talks only to same-origin host routes.

### Client UI

npm descriptions at **0.2.2-rc.5**:

| Package | Description |
| --- | --- |
| `@deepseek-ai/dsh-client-ui-slots` | Slot registry: typed slots, component factories, derived props, store seats, renderer installation |
| `@deepseek-ai/dsh-client-ui-renderer` | React slot bindings, `ctx.uiRenderer`, assembled application root |
| `@deepseek-ai/dsh-client-ui-layout` | Three-column `AppFrame`, `ctx.layout` for navigation and panels |
| `@deepseek-ai/dsh-client-ui-sidebar` | Session tree, search, grouping, state dots |
| `@deepseek-ai/dsh-client-ui-workspace` | One `WorkspacePicker` registered into the sidebar and the empty-state workspace slots |
| `@deepseek-ai/dsh-client-ui-settings` | Shared configuration forms and the canonical settings slot contract |
| `@deepseek-ai/dsh-client-ui-plugin-manager` | Sidebar Plugins panel: install, enable, disable, retry, compose |
| `@deepseek-ai/dsh-client-ui-cordis` | Dynamic-plugin definition card: the `cordis_define` tool row with a run/stop switch |
| `@deepseek-ai/dsh-tool-cordis` | Read-only runtime API inspection for plugin development |

A dual-face package exports a host entry (`.`) and a browser entry (`./client`). The host scans loader entries, serves `/plugins/<id>/client.js?rev=`, and the browser evaluates that module on first load. The browser half does not hold agent capabilities. It registers UI.

Slots, from the settings shell source at `47f94385` ([ui-settings-general `client/index.ts`](https://github.com/deepseek-ai/deepseek-harness/blob/47f94385/packages/client/ui-settings-general/src/client/index.ts)) and the [ui-settings README](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/client/ui-settings/README.md):

- `settings.section` is a list slot. A plugin calls `ctx.slots.inject('settings.section', () => ctx.slots.register({ name, id, order, label }, Component))`. The shell sorts by `order` and renders one page per `id`.
- `settings.section.icon` overrides the nav glyph for the same `id`. Dispose restores the default glyph.
- `settings.onboarding` is the step list.
- `sidebar.settings` is a single slot the sidebar owns; the settings package occupies it. The sidebar passes column state and holds no settings state ([ui-sidebar slots](https://xiaomengsuifeng.github.io/deepseek-harness-learning/pages/04409.html), quoting that package).

`ctx.slots.inject` runs when the slot is declared, or not at all if the shell never declares it. The plugin still loads. Locale strings are `ctx.locale.register(namespace, { zh, en })`, and labels are thunks so a language change does not re-register the slot.

Theme tokens are not a plugin-authored color file in the sources read here. Settings forms come from the schema catalog. A third-party architecture note ([deepseekdocs.com web UI](https://deepseekdocs.com/en/docs/learn/core/web-ui), audit baseline **0.1.5-alpha.1**) describes the same split and should not be treated as the 0.2.2 contract except where it matches the GitHub files above.

### Self-authoring

The agent can change the running profile. The `plugin_manager` tool lists bundles and rows, installs, removes, enables, and disables. Results include a `nextStep` sentence when the change is not simply applied. Gates, from the plugin-manager README:

- Preset composition cannot be edited by the tool. Management components cannot disable themselves. The tool cannot edit another profile.
- Each call needs full access or an approval. Build-script approval is separate, and the service checks the name list, not the conversation transcript.
- Host code from the new package runs in-process, outside the workspace sandbox.
- HMR applies the change live. Otherwise the tool returns `restart-required`.
- `@deepseek-ai/dsh-client-ui-cordis` exposes a run/stop switch on a `cordis_define` row, so a dynamic plugin can be toggled from the conversation card. `@deepseek-ai/dsh-tool-cordis` at this version is inspection, not the writer.

The prototype **removes** the plugin manager and the market from both the worker preset and the router preset (`cordis.patch.yml` header comments). Self-install is a capability of the standard presets, and a product preset can decline it.

---

## 2. Claude Code plugins

Docs: [overview](https://code.claude.com/docs/en/plugins/overview), [manifest](https://code.claude.com/docs/en/plugins/manifest-reference), [components](https://code.claude.com/docs/en/plugins/components), [commands](https://code.claude.com/docs/en/plugins/cli-reference), [security](https://code.claude.com/docs/en/plugins/security). A plugin is a directory, usually with `.claude-plugin/plugin.json`. The manifest is optional: without it, Claude Code loads the standard layout and takes the name from the marketplace entry or the directory.

### Manifest fields

`name` is the only required key. The fields table on the manifest page includes `version`, `description`, `author`, `homepage`, `repository`, `license`, `keywords`, `engines` (`claude-code` SemVer range; the key itself requires Claude Code v2.1.323 or later, and older builds reject the manifest as an unrecognized key), `dependencies` (`name`, `name@marketplace`, or `{ name, marketplace, version }`), `userConfig`, `channels`, `skills`, `commands`, `agents`, `hooks`, `mcpServers`, `lspServers`, `outputStyles`, and `experimental` (`themes`, `monitors`, `evals`). Unknown top-level keys are stripped. Unknown keys inside `userConfig`, `channels`, `lspServers`, or `monitors` fail the load. `claude plugin validate --strict` turns warnings (non-kebab `name`, missing version) into failures.

Component paths are relative to the plugin root and must not escape it. Default directories, when the manifest omits the key: `skills/`, `commands/`, `agents/`, `hooks/hooks.json`, `.mcp.json`, `.lsp.json`, `output-styles/`, `themes/`. `skills` **adds** to the default scan. `commands`, `agents`, `outputStyles`, and themes **replace** it.

`userConfig` is the values Claude Code prompts for when the plugin is enabled. `channels` bind a message channel to one of the plugin's MCP servers.

### Contribution points

| Piece | What it adds | Notes |
| --- | --- | --- |
| Skill | `skills/<name>/SKILL.md`. Name and description sit in context every turn; the body loads on use. Also invocable as `/<plugin>:<skill>` | [Components](https://code.claude.com/docs/en/plugins/components) |
| Command | `commands/*.md`, older than skills. Same frontmatter | Same |
| Agent | `agents/*.md` subagent (`name`, `description`, `model`, body). Invoked as `@agent-<plugin>:<name>` | Same |
| Hook | `hooks/hooks.json`, same shape as settings hooks: shell, HTTP, MCP tool, prompt, or subagent at lifecycle points | Same |
| Mod | A hooks module of JavaScript functions that can also draw panes and add commands. Runs inside Claude Code with the user's permissions | [Security](https://code.claude.com/docs/en/plugins/security) |
| MCP | `.mcp.json` or manifest `mcpServers`. Stdio servers are processes Claude Code starts. Name becomes `plugin:<plugin>:<server>` | Components |
| LSP | `.lsp.json` or `lspServers`. Claude Code starts the language server | Security |
| Output style | `output-styles/` or `outputStyles` | Manifest |
| Theme | `themes/` or `experimental.themes`. A top-level `themes` key still loads, with a validate warning | Manifest |
| `bin/` | Prepended to the Bash tool's `PATH` | Security |
| Monitor | Background shell command started at session start, on plugin reload, or the first time a named skill runs | Security |

### Lifecycle, distribution, trust

Marketplaces are catalogs: a repo or directory with `.claude-plugin/marketplace.json`, not a hosted store. `claude plugin marketplace add`, then install by `name@marketplace`. Scopes: user, project (committed `.claude/settings.json`; each machine still installs), local. Anthropic's official marketplace is added on first interactive start unless policy blocks it. Official and community names are reserved for `github.com/anthropics/` sources. Everything else is third-party. Org managed settings can allowlist marketplaces, force-install plugins, and block session-only loads.

`/plugin` is the in-session panel (Discover, Installed). `claude plugin disable` and `enable` take `--scope user|project|local`. `/reload-plugins` applies installs, updates, enablement, and on-disk edits to the **current session** without restarting the process. Closing the panel with pending changes runs that reload. `--force` reloads even when it would invalidate the prompt cache. The summary line counts plugins, skills, agents, hooks, and plugin MCP servers.

Cache: `~/.claude/plugins/`. Enabled plugins load at startup or at reload. Name and description of every auto-invocable skill, agent, and command occupy context on every turn.

Security page, in the docs' own terms: a plugin can run arbitrary code as the user. Hooks, monitors, MCP and LSP servers, and processes a mod starts run **outside** the tool sandbox. Permission rules apply to Claude's tool calls (including the plugin's MCP tools and `bin/` executables), not to the plugin's own processes. Auto-update can change reviewed files. The details pane lists components before install; it shows that a hook exists, not the command it runs. There is no capability manifest the user grants line by line.

### Self-authoring

Skills in `~/.claude/skills/` are the unit the agent already writes as files. A plugin is the distribution bundle around skills, hooks, and servers. The pages read here do not describe a tool that installs and reloads a plugin the model just wrote. The documented path is: write the directory, `claude plugin validate`, load with `--plugin-dir` while developing, or install from a marketplace, then `/reload-plugins`. Hooks and mods are unsandboxed, so an agent-written plugin that contains them is a privilege change, not a prompt edit.

---

## 3. Pi coding agent

Source: [extensions.md](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/extensions.md) and [tui.md](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/tui.md) on `badlogic/pi-mono` `main`. Package names in the local workflow checkout's peer dependencies: `@earendil-works/pi-coding-agent`, `pi-ai`, `pi-tui` at **0.78.0**.

### Manifest and where code lives

An extension is a TypeScript or JavaScript module. Discovery, one level deep:

| Location | Scope |
| --- | --- |
| `~/.pi/agent/extensions/*.ts` or `*.js` | Global |
| `~/.pi/agent/extensions/*/index.ts` | Global package |
| `~/.pi/agent/extensions/*/package.json` with `pi.extensions` | Global, manifest lists entry points |
| `.pi/extensions/…` | Project, same layouts, **after the project is trusted** |

`pi -e ./path.ts` loads a file for one run and is not on the `/reload` path. The local [pi-dynamic-workflows](https://github.com/Michaelliv/pi-dynamic-workflows) package declares:

```json
"pi": { "extensions": ["extensions/workflow.ts"] }
```

Install is `pi install npm:pi-dynamic-workflows` or `pi install /path`, then `/reload` in the session. npm dependencies resolve from a `package.json` next to the extension after the user has run `npm install`. This research did not run that install.

### Contribution points

`ExtensionAPI`: lifecycle events, `registerTool` (JSON-schema parameters via TypeBox, optional renderers, can **replace** a built-in `read` / `bash` / `edit` / `write` / `grep` / `find` / `ls` with no warning), `registerCommand`, message and entry renderers, skills / prompts / themes through `resources_discover` (`skillPaths`, `promptPaths`, `themePaths`), MCP servers, providers, and system-prompt sections. Tools may declare MCP-style annotations (`readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`). The docs say the hints are not verified; a permission extension may read them. A `prepareLoadout` hook can hide tool declarations while the tools stay callable.

`registerTool` after startup takes effect in the same session, without `/reload`.

### Lifecycle and hot reload

`/reload` emits `session_shutdown` (`reason: "reload"`), reloads extensions, skills, prompts, themes, and context files, then `session_start` (`reason: "reload"`) and `resources_discover`. `ctx.reload()` from a **command** handler does the same. Code after `await ctx.reload()` still runs on the old instance and must not touch the old `ctx`. Tools cannot call `ctx.reload()`, and Pi will not reload while the agent is running. The documented pattern ([reload-runtime.ts](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/examples/extensions/reload-runtime.ts)): the tool sets a flag and returns `terminate: true`; `agent_settled` then sends `/reload-runtime` with `expandPromptTemplates: true`, which dispatches a command rather than a model message.

Project trust: `project_trust` fires before `.pi` or `.agents/skills` load. Only global extensions and `-e` files see it. A handler returns `{ trusted: "yes" | "no" | "undecided", remember? }`. Otherwise `trust.json`, then `defaultProjectTrust`.

### Isolation, permissions, UI

The docs state twice that an extension runs **inside the Pi process with the user's operating-system permissions** and can read prompts, tool calls, files, credentials, and history. There is no capability declaration. Trust is "only install from sources you trust," plus the project-trust prompt for project-local files.

TUI components receive the active theme and keybindings. Integration points: `ctx.ui.select` / `confirm` / `input` / `editor`, `notify`, `setStatus`, `setWidget`, `setHeader`, `setFooter`, `setEditorComponent`, and `ctx.ui.custom()` which replaces the editor until `done()`. A component's `render(width)` returns lines. Colors come from `theme.fg`, `theme.bg`, `theme.bold`, not from hard-coded colors. Tool rows use `renderCall` / `renderResult` with the same theme. `blockedKind` is `"permission" | "question" | "auth"`.

The workflow extension is a narrower sandbox **inside** an unsandboxed extension. Its README (local checkout) says workflow scripts run in a Node `vm`. `Date`, `Math.random`, `require`, `import`, `fs`, and network APIs are absent. `meta` must be a literal. Subagents are normal Pi sessions with the standard coding tools. That sandbox wraps one tool's script, not the extension that registered the tool.

### Self-authoring

This is the clearest "the agent writes its own plugin" loop among the coding harnesses, and it is assembled from three documented facts rather than a special installer:

1. The agent has write tools and the extension directory is an ordinary folder.
2. A new file is picked up by `/reload`, which the model can request only after the turn settles.
3. A tool registered by code that is **already** loaded appears immediately.

Nothing in the extension doc reviews the new file. Project-local load still waits for trust. Global `~/.pi/agent/extensions/` does not. An agent that can write there and then reload is running new code as the user.

---

## 4. Other harnesses

### OpenAI Codex and Agent Plugins

[Customization](https://learn.chatgpt.com/docs/customization/overview) splits the layers: `AGENTS.md` (global `~/.codex/AGENTS.md`, repo files, closer directory wins; the page tells the user to have the agent update `AGENTS.md` when corrected), skills (`SKILL.md` plus `scripts/`, `references/`, `assets/`; discovery `~/.agents/skills` and repo `.agents/skills`; name and description first), MCP, and subagents. Skills are the authoring format. Plugins are the installable bundle.

[Package your plugin](https://developers.openai.com/plugins/build/plugins) defines the portable package: root `plugin.json` with `$schema` `https://agent-plugins.org/schemas/1.0.0/plugin.schema.json` (`name`, `version`, `description`, `author`, `homepage`, `repository`, `license`, `keywords`). Skills are discovered from `skills/`; the portable manifest does not need a `skills` field. MCP is root `mcp.json` (`mcpServers.<name>.type`, `url`). OpenAI-specific fields live in `extensions.com.openai`: `apps`, `hooks`, `onboardingSkill`, `interface` (display name, descriptions, category, capabilities, URLs, `brandColor`, icons, `defaultPrompt`), and `auth` (`none` | `oauth` | `mixed` | `api_key`, plus OAuth client and scope fields). If that object is present it **replaces** `.codex-plugin/plugin.json`. The `@plugin-creator` / `$plugin-creator` skill still scaffolds the compatibility layout (`.codex-plugin/plugin.json`, optional `.mcp.json`, `.app.json`, `skills/`, `hooks/`, `scripts/`, `assets/`).

Hooks default to `hooks/hooks.json`. `extensions.com.openai.hooks` replaces discovery. The example event is `SessionStart` with `type: command`. Commands receive `PLUGIN_ROOT` and `PLUGIN_DATA` (and the `CLAUDE_PLUGIN_*` aliases). The full event list is on a Learn page that was not opened for this note. Public directory plugins cannot include lifecycle hooks; hooks are for manually installed Codex desktop plugins. Installing a plugin does not trust its hooks.

Marketplaces: `.agents/plugins/marketplace.json` in a repo or under `~/.agents`. CLI: `codex plugin marketplace add|list|upgrade|remove` (GitHub shorthand, git URL, or local root; `--ref`, repeatable `--sparse`). Per-repo enablement is `[plugins."<name>@<marketplace>"] enabled` in `.codex/config.toml`, for trusted projects. `/plugins` opens the browser in the CLI.

UI widgets are MCP Apps (see [§5](#5-ui-extension-prior-art)), not a second component tree. Self-authoring is the creator skill plus `$skill-creator`. The skill writes files and a personal marketplace entry. It does not bypass hook trust.

### Cursor and Grok Build

[cursor.com/docs/plugins](https://cursor.com/docs/plugins.md) and [cursor.com/docs/hooks](https://cursor.com/docs/hooks) were fetched on 2026-12-13. The fetched pages are branded Grok Build, and the hooks social image is hosted on `docs.grok.com`. The same plugin reference is published at [docs.grok.com agents-window plugins](https://docs.grok.com/build/agents-window/reference/plugins). Field names in those pages are still Cursor's (`.cursor-plugin/plugin.json`, `${CURSOR_PLUGIN_ROOT}`). Treat the two product names as one plugin document mirrored across the two sites. No separate Grok Bot plugin-authoring spec was found. The xAI API lists skill routes (`GET/POST /v1/skills` and content); the `Skill` schema fields were not expanded, so they are not specified here.

Two formats:

- **Agent Plugins** (open standard): root `plugin.json`, schema `https://agent-plugins.org/schemas/1.0.0/plugin.schema.json`. Skills and MCP. Cursor does not expand `${PLUGIN_ROOT}` or `${PLUGIN_DATA}` in `mcp.json`; the documented token is `${CURSOR_PLUGIN_ROOT}`.
- **Cursor / Grok Build plugins**: `.cursor-plugin/plugin.json`. Required `name` (lowercase kebab-case, periods allowed). Optional `description`, `version`, `author`, `homepage`, `repository`, `license`, `keywords`, `logo`, `rules`, `agents`, `skills`, `commands`, `hooks`, `mcpServers`, `variables`.

Default discovery: `skills/*/SKILL.md`, `rules/` (`.md`, `.mdc`, `.markdown`), `agents/`, `commands/`, `hooks/hooks.json`, `mcp.json`. A manifest path replaces discovery for that component. A root `SKILL.md` loads only when there is no `skills/` directory and no manifest `skills` field. Rule frontmatter: `description`, `alwaysApply`, `globs`. Rule modes named on the plugins page: Always, Agent Decides, Manual. Skills are Agent Decides and invocable as `/skill-name`.

`variables` is a JSON Schema object (`type`, `title`, `description`, `default`, `enum`, `const`, `properties`, `required`, `items`, length and numeric constraints). Secrets are dashboard values substituted as `${VAR}`.

Marketplace: git repos, manual review before listing, open source, each update reviewed. Team install modes: Default Off, Default On, Required. Multi-plugin repo uses `.cursor-plugin/marketplace.json`. Local test directory: `~/.cursor/plugins/local`, with an Enterprise switch for local imports. `workspaceOpen` may return extra plugin paths.

Hooks file (`.cursor/hooks.json` or `~/.cursor/hooks.json`): `version` must be `1`. Script fields: `command`, `type` (`command` | `prompt`), `timeout`, `loop_limit`, `failClosed`, `matcher`. Exit code 2 blocks; other non-zero codes fail open unless `failClosed`. Agent events include `sessionStart`, `sessionEnd`, `preToolUse`, `postToolUse`, `postToolUseFailure`, `subagentStart`, `subagentStop`, `beforeShellExecution`, `afterShellExecution`, `beforeMCPExecution`, `afterMCPExecution`, `beforeReadFile`, `afterFileEdit`, `beforeSubmitPrompt`, `preCompact`, `stop`, `afterAgentResponse`, `afterAgentThought`. Tab: `beforeTabFileRead`, `afterTabFileEdit`. App: `workspaceOpen`. The terminal UI uses PascalCase files under `<cwd>/.grok/hooks/` and `~/.grok/hooks/`, plus `/hooks-trust`.

Rules (`.mdc`) are the prompt-fragment plugin. They are not a capability system. Hooks are unsandboxed child processes.

### Gemini CLI

[Extension reference](https://geminicli.com/docs/extensions/reference/), page dated 2026-11-25. One directory `~/.gemini/extensions/<name>/gemini-extension.json`. `name` must match the directory (lowercase, numbers, dashes). Fields on that page: `version`, `description`, `migratedTo`, `mcpServers`, `contextFileName` (default `GEMINI.md` if present), `excludeTools` (including command-shaped entries such as `run_shell_command(rm -rf)`), `plan.directory`, `settings[]` (`name`, `description`, `envVar`, `sensitive`), `themes[]` (`name`, `type`, and color keys `background.primary`, `text.primary`, `text.secondary`, `text.link`, `status.success`, `status.warning`, `status.error`, `border.default`, `ui.comment`). A theme is selected as `<theme> (<extension>)` via `/theme` or `ui.theme`.

Not manifest keys: `hooks/hooks.json` (same event shape as settings hooks; `${extensionPath}`, `${workspacePath}`, `${/}`), `commands/*.toml`, `skills/<name>/SKILL.md`, `agents/*.md`, `policies/*.toml`. Extension policy is tier 2. The CLI ignores an extension's `allow` decisions and `yolo`. MCP `trust` is not a supported server field. Extensions do not inherit the shell environment: safe variables plus declared `envVar`s. Sensitive settings go to the system keychain.

Install: `gemini extensions install <source> [--ref] [--auto-update] [--consent]`. Update re-prompts consent when any file other than `version` changes (hooks, skills, MCP, settings, context). `link`, `disable` / `enable --scope user|workspace`. `--consent` skips the install confirmation. There is no per-capability grant.

### OpenCode

[Building plugins](https://opencode.ai/docs/build/plugins/) and [Server](https://opencode.ai/docs/build/plugins/server/). Current API: `Plugin.define({ id, async setup(ctx) })` from `@opencode/plugin`. Package exports: server (`.` or `./server`), `./tui`, `./gui-experimental`, `./rpc`. `setup` may return a cleanup function (dispose). `ctx.location` is the load directory plus project identity. `ctx.options` is the plugin's config.

Tools: `ctx.tool.transform` with `namespace`, `add`, `update`, `remove`, then `reload()` to replay transforms. `execute` receives a cancel signal. Hooks on the server page include session (`fork`, `prompt`, `context`, `compaction`, `generate`, `title`, model resolve), HTTP and WebSocket, shell `create.before`, and tool `execute.before` / `execute.after`. Throwing in `execute.before` blocks the tool.

Load paths: `.opencode/plugins/` auto-load, plus `plugins` entries in `opencode.json` (package, `name@version`, path, `file://`, or `{ package, options }`). TUI-only packages go in `cli.json`. The overview names TUI and GUI contributions as commands, routes, slots, Markdown renderers, panels, and settings pages. Those slot APIs were not opened, so their fields are not specified here.

The V1 shape (`export const Plugin = async () => ({ "tool.execute.before": ... })` from `@opencode-ai/plugin`) does not run in V2. Config key `plugin` was renamed `plugins`. Local paths must be directories.

### Kimi Code CLI

[Plugins](https://www.kimi.com/code/docs/en/kimi-code-cli/customization/plugins) and [skills](https://www.kimi.com/code/docs/en/kimi-code-cli/customization/skills.html). Manifest: `kimi.plugin.json`, with `.kimi-plugin/plugin.json` as fallback. `name` matches `[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*(@[A-Za-z0-9_-]+)?`. Fields: `version`, `description`, `keywords`, `author`, `homepage`, `license`, `interface` (display strings, locales, `mcpOverrides`, `skillOverrides`), `skills`, `agents`, `sessionStart.skill`, `skillInstructions`, `systemPrompt`, `systemPromptPath`, `mcpServers`, `hooks`, `commands`. `tools`, `apps`, `inject`, and `configFile` are ignored with a diagnostic. `systemPrompt` and `systemPromptPath` are each capped at 32 KB, and all enabled plugins together at 64 KB per prompt build. Templates use `${plugin_sections}` and `${base_prompt}`.

Skills: `type` `prompt` | `inline` | `flow`, plus `whenToUse` and `disableModelInvocation`. Directories, highest first: project `.kimi-code/skills` and `.agents/skills`, user `$KIMI_CODE_HOME/skills` (default `~/.kimi-code/skills`) and `~/.agents/skills`, extra dirs, built-in. Plugin skills are `/skill:<plugin-id>:<skill>`.

Install is per-user under `$KIMI_CODE_HOME/plugins/managed/<id>/`. The docs say project scope is not supported yet. Commands: `/plugins` with `list`, `install`, `marketplace`, `info`, `enable`, `disable`, `remove`, `reload`, and `/plugins mcp enable|disable`. Marketplace JSON `version` example `"2"`, entries with `id`, `displayName`, `source`, optional `clients` and `platforms`. Override URL: `KIMI_CODE_PLUGIN_MARKETPLACE_URL`. Hook event names are on a page that was not opened.

Prompt injection from a plugin is an explicit, size-capped field. That is the closest thing in this survey to a declared prompt-fragment budget.

### Qwen Code

[Extensions](https://qwenlm.github.io/qwen-code-docs/en/users/extension/introduction/) and [Agent Plugins v1](https://qwenlm.github.io/qwen-code-docs/en/users/extension/agent-plugins/), pages dated 2026-11-13 in the fetched copies. Native manifest `qwen-extension.json`: `name`, `version`, `mcpServers` (`trust` not supported), `channels.<type>.entry` and `displayName`, `contextFileName`, `commands`, `skills`, `agents`, `workflows`, `settings[]` (`name`, `description`, `envVar`, `sensitive`). Settings commands: `qwen extensions settings set|list`, scopes `user` | `workspace`.

Agent Plugins v1 is the portable `plugin.json` (same agent-plugins schema). Install does **not** write `qwen-extension.json`. Supported: direct-child `skills/*/SKILL.md`, stdio MCP, Streamable HTTP MCP. Skipped: legacy HTTP+SSE, commands, agents, hooks, workflows, Qwen context, settings, channels, apps, and `extensions.*`. `${PLUGIN_ROOT}` and `${PLUGIN_DATA}` expand once in `args`, env values, and `cwd`. The docs call it a package format, not a marketplace.

Skills also accept `priority`, `paths`, `user-invocable`, `disable-model-invocation`, `source` (`learned` | `auto-skill`), and a `hooks` frontmatter key. Name precedence: project, personal, extension, bundled. Extension skills register as `<extension>:<skill>`.

Qwen Live Harness is a different product: a desktop voice host and a daemon, delegating to Qwen Code, Qoder, Codex, Claude Code, and Gemini over ACP. It is not a plugin host. Orb's relationship to it is the ACP mount, already covered in [acp-and-local-agents.md](acp-and-local-agents.md).

### Hermes Agent

Local `website/docs/user-guide/features/plugins.md`, consistent with [the published page](https://hermes-agent.nousresearch.com/docs/user-guide/features/plugins). A plugin is a directory with `plugin.yaml` and Python `register(ctx)`. Example fields: `name`, `version`, `description`, `provides_tools`, `provides_hooks`, `requires_env`. Discovery: bundled `<repo>/plugins/`, user `~/.hermes/plugins/`, pip entry point `hermes_agent.plugins`. Later sources override earlier ones on name. The gateway does **not** load `./.hermes/plugins/`. `HERMES_ENABLE_PROJECT_PLUGINS` only prints a warning.

General plugins and user-installed backends stay off until listed in `plugins.enabled` in `~/.hermes/config.yaml`. `plugins.disabled` wins if a name is in both. `hermes plugins enable|disable`, and an install asks `Enable now?` defaulting to no. Load timeout default 10 seconds; a stuck plugin is skipped. Hook callback timeout default 30 seconds; a timed-out `pre_tool_call` fails closed. Git installs should be pinned to a full 40-character commit; `update` refuses to move a pin. Untracked files survive a reinstall and are copied aside.

`ctx` can register tools (into a toolset name), hooks (`post_tool_call` is the example; the page does not list the full hook enum), slash commands, CLI commands, skills (`plugin:skill`, loaded with `skill_view`), platforms, image and video providers, a delegation strategy, a context engine, a terminal backend, a computer-use driver, an approval transport, and an MCP call. Memory providers and model providers use separate loaders and are not gated by `plugins.enabled` the same way. Bundled platforms and bundled backends auto-load; selection is a config key (`memory.provider`, `image_gen.provider`).

An approval transport only changes **where** a human answers. It cannot widen the choices the host offered, and it cannot decide policy. Gateway hooks under `~/.hermes/hooks/<name>/` (`HOOK.yaml` + `handler.py`) are not plugins and are not on the allow-list: placing the files is the opt-in.

Skills remain the self-authored path (`skill_manage`), as [ADR 020](../decisions/020-self-evolving-harness-skill.md) already records. A Python plugin the agent writes does not run until `plugins.enabled` names it. There is no in-process hot reload in the page read here: install, enable, start Hermes.

Toolsets (`hermes chat --toolsets`, `tools/toolsets.py`) group built-in tools. They are not plugins. A plugin tool joins a toolset so that enabling the plugin can put that toolset back into a saved `platform_toolsets` list.

---

## 5. UI extension prior art

Orb's host is native MyGo plus one `WKWebView` for Goal and Feed, with Sunbeam tokens and a sandboxed iframe for `<dynamic>` HTML ([ADR 009](../decisions/009-microfrontend-surfaces-and-goals.md)). The systems below are the patterns for letting a plugin add a block without giving it the host.

### VS Code

[Extension host](https://code.visualstudio.com/api/advanced-topics/extension-host): extensions run in a separate host (`local` Node, `web` worker, or `remote` Node), not on the UI thread. `extensionKind` is `workspace` and/or `ui`. The host exists so an extension cannot stall startup or the UI, and cannot modify the workbench except through contribution points.

[Webviews](https://code.visualstudio.com/api/extension-guides/webview) are iframes. Scripts are off unless `enableScripts: true`. Local files are reachable only through `asWebviewUri` and `localResourceRoots` (`[]` disallows all). Messages are `postMessage` both ways (`acquireVsCodeApi()`). The docs tell authors to set a CSP. Theme: CSS variables `--vscode-<token>` with dots turned into hyphens (`--vscode-editor-foreground`), plus the editor font variables. `contributes.colors` is a contribution point. Other points seen in the index include `contributes.commands`, `contributes.customEditors`, and `contributes.chatSkills`.

### Figma

[How plugins run](https://developers.figma.com/docs/plugins/how-plugins-run/): the main thread is a JS sandbox with the scene API and without DOM, `fetch`, or `XMLHttpRequest`. `figma.showUI` loads an iframe for UI and browser APIs. The two sides message-pass. Network from the sandbox is a manifest domain list plus CSP. [CSS variables](https://developers.figma.com/docs/plugins/css-variables/): `themeColors: true` sets `figma-light` or `figma-dark` and injects variables of the form `--figma-color-{type}-{role}`. Types include `bg`, `text`, `icon`, `border`. The plugin does not ship a palette; it reads the host's.

### Raycast

[API security text](https://developers.raycast.com/llms-full.txt): each extension is its own V8 isolate (worker thread) with its own event loop, Node instance, and a heap limit. File I/O and network are not further sandboxed; macOS TCC applies to the Raycast parent. The RPC surface is a fixed API. Colors are an enum (`Color.Blue`, `Color.PrimaryText`, `Color.SecondaryText`, …), `Color.Dynamic` `{ dark, light, adjustContrast }`, or `Color.Raw`. `environment.appearance` is `"dark"` | `"light"`. `environment.theme` is deprecated. `npx ray develop` reloads on save.

### Obsidian

[Development workflow](https://docs.obsidian.md/Plugins/Getting+started/Development+workflow): reload is Preferences → Community plugins → toggle off, then on. File-watch reload is the third-party Hot-Reload plugin linked from that page, not a core API. [CSS variables](https://docs.obsidian.md/Reference/CSS+variables/CSS+variables): plugins use semantic variables (`--background-primary`, `--text-normal`, `--text-accent`, `--interactive-accent`, …). Base colors (`--color-base-00` through `--color-base-100`) are for themes. As of Obsidian 1.13, mixing uses `color-mix()`. Plugin process isolation is not described on the workflow page.

### Module Federation, single-spa, web components

- [Module Federation](https://module-federation.io/): independently built modules share code at runtime across Webpack or Rspack builds. The overview does not define a sandbox or a token system. The host trusts the remote's JavaScript.
- [single-spa](https://single-spa.js.org/docs/getting-started-overview): applications register a name, a load function, and an active function, and implement `bootstrap`, `mount`, `unmount`. Lifecycle is the contribution. Isolation is by convention.
- [Web Components](https://developer.mozilla.org/en-US/docs/Web/API/Web_components): custom elements, shadow DOM, and `<template>` / `<slot>`. Shadow DOM isolates styles and ids. It is not a process or capability sandbox. `::part` is the styling escape hatch. A host can pass tokens as inherited custom properties; shadow trees do not see outer classes unless the host exposes them.

These three compose UI. They do not answer "what may this code do on the user's machine." Orb should not use them as the trust boundary.

### iframe and a typed bridge

VS Code, Figma, and MCP Apps all reduce to: untrusted UI in a frame, host-owned messages, no shared heap. [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview) specifies the bridge. OpenAI's widget bridge is the same family (`postMessage`, `ui/*`). Comlink and Penpal are libraries for that pattern; they were not needed once the MCP Apps spec was in hand, and they are not a security boundary by themselves.

### MCP Apps (SEP-1865)

[Overview](https://modelcontextprotocol.io/extensions/apps/overview) and the spec at [ext-apps `specification/2026-01-26/apps.mdx`](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx) (stable 2026-01-26, extension id `io.modelcontextprotocol/ui`). MIME `text/html;profile=mcp-app`. Resource scheme `ui://`. A tool points at the resource with `_meta.ui.resourceUri`. Visibility is `_meta.ui.visibility`: `"model"`, `"app"`, or both. Resource `_meta.ui` carries `permissions` and `csp` (`connectDomains`, `resourceDomains`, `frameDomains`, `baseUriDomains`). The host iframe must be a different origin from the host, sandboxed with `allow-scripts` (the spec also requires the document be served by a host-controlled server), and the host sets a CSP that includes `object-src 'none'`. Methods use a `ui/` prefix (`ui/initialize`, `ui/notifications/initialized`) plus shared methods such as `tools/call`. The overview lists hosts including Claude, VS Code GitHub Copilot, Goose, and Postman.

This is the interop path when a **mounted coding agent's MCP server** wants to draw inside Orb's web shell. It is a poor fit for Orb's own plugin UI: Orb would be re-entering HTML for surfaces it already owns.

### OpenAI Apps SDK / ChatGPT widgets

[developers.openai.com/apps-sdk](https://developers.openai.com/apps-sdk) now renders the plugins index. Widget behavior is [Add UI](https://developers.openai.com/plugins/build/chatgpt-ui) and the [window.openai reference](https://developers.openai.com/plugins/reference). New UI is MCP Apps (`_meta.ui.resourceUri`, `ui/*` over `postMessage`). Compatibility aliases remain: `_meta["openai/outputTemplate"]`, `window.openai.toolInput`, `toolOutput`, `callTool`, `sendFollowUpMessage`. `window.openai.theme` is `"light"` | `"dark"`. Also `displayMode`, `maxHeight`, `safeArea`, `locale`. The sandbox origin looks like `https://mcp-endpoint-<hash>.web-sandbox.oaiusercontent.com`. CSP frame domains are `_meta.ui.csp.frameDomains` (legacy `_meta["openai/widgetCSP"].frame_domains`). The host, not the widget, owns the theme bit.

### AG-UI

[Introduction](https://docs.ag-ui.com/introduction): an event protocol between an agent and a user-facing app. It sits beside MCP (tools and data) and A2A (agent to agent). The introduction names streaming chat, generative UI (static and declarative), shared state, frontend tool calls, backend tool rendering, interrupts, and sub-agents. It does not define a sandbox or theme tokens. [ADR 013](../decisions/013-open-page-as-orb-tools.md) already adopted the frontend-tool half: the window declares tools, the daemon asks, the window runs them. A plugin page should extend that contract, not invent a second event bus.

### A2UI

[Protocol v1.0](https://a2ui.org/specification/v1.0-a2ui/) (status Current, created 2025-11-20, last updated 2026-06-08). Agent-to-renderer messages: `createSurface`, `updateComponents`, `updateDataModel`, `deleteSurface`. The agent may only request components from a catalog the client loaded (`catalogs/basic/catalog.json` or a host catalog). A v1.0 `createSurface` that carries `theme` is invalid. Styling is the host widget set (the marketing page names React, Lit, Angular, Flutter, SwiftUI, Jetpack Compose). Safety is the catalog: the agent streams JSON, the client draws native controls. The same marketing page says generated HTML can still run as an MCP App inside an A2UI surface, which puts the HTML back in an iframe.

Orb's LiteXML plus `orb-check` is this pattern already: an allowlist of blocks, host-drawn, evidence checked. A plugin should add a catalog entry the host implements, or a sandboxed iframe the host already knows how to mount. It should not send arbitrary component trees into MyGo.

---

## Comparison

Cells are the documented default, not the best configuration a careful author can reach.

| Harness | Manifest | What a plugin adds | Hot reload | Isolation | User grant | UI | Agent can load its own |
| --- | --- | --- | --- | --- | --- | --- | --- |
| DSH / Cordis | `dsh.bundle.patch`, `dsh.client`, `engines.dsh` | Services, tools, presets, prompt fragments, client slots | HMR unloads the fiber and re-applies. No HMR means restart | Service realms only. Host JS is in-process. File sandbox is a separate mode | Per-call approval or `danger-full-access`. Build scripts are a second allowlist | React slots (`settings.section`, sidebar, workspace) | `plugin_manager` tool, gated. Presets can omit it |
| Claude Code | `.claude-plugin/plugin.json` optional | Skills, commands, agents, hooks, mods, MCP, LSP, output styles, themes, monitors | `/reload-plugins` in the session | Hooks, mods, and servers run as the user, outside the tool sandbox | Install is the grant. No capability list | Mods may draw panes. No theme-token API in the pages read | Write files, user validates and reloads. Not a built-in installer tool |
| Pi | `pi.extensions` or a loose `.ts` | Tools, commands, events, skills, themes, TUI, MCP. Can replace built-ins | `/reload` after the turn settles. New tools from a loaded extension are immediate | In-process, full OS rights. Workflow scripts can use a `vm` | Project trust prompt. No capabilities | TUI components take the host theme | Write the file, request reload. No review |
| Codex | `plugin.json` + `extensions.com.openai` | Skills, MCP, hooks, apps | Marketplace upgrade. Hook trust is separate from install | Hooks not trusted by install | Marketplace policy plus hook trust | MCP Apps widgets. `theme` is light/dark | Creator skill scaffolds. Does not auto-trust hooks |
| Cursor / Grok Build | `.cursor-plugin/plugin.json` or Agent Plugins | Rules, skills, agents, commands, hooks, MCP, variables | Marketplace update, each update reviewed for official plugins | Hook processes. Fail-open unless `failClosed` | Team mode Default Off / On / Required. Dashboard secrets | Rules and skills, not a view tree | Not a documented self-install tool |
| Gemini CLI | `gemini-extension.json` | MCP, context file, skills, commands, agents, hooks, themes, settings, policies | Re-consent on file change. Not a live fiber reload | Declared env only. Policies cannot `allow` or `yolo` | Install consent, repeated when files change | Theme color keys in the manifest | Not documented |
| OpenCode | `Plugin.define` package | Tools, hooks, commands, TUI/GUI slots | `setup` cleanup on unload. Tool `reload()` replays transforms | Server process. Not a sandbox spec | Config `plugins` list is the grant | TUI and GUI slots (fields not opened) | Write a package, add it to config |
| Kimi | `kimi.plugin.json` | Skills, agents, MCP, hooks, commands, capped system prompt | `/plugins reload` | Prompt budget is explicit (64 KB) | Per-user install, enable | Display overrides only | `/plugins install` is a user command |
| Qwen Code | `qwen-extension.json` or Agent Plugins v1 | MCP, skills, commands, agents, workflows, settings, channels | Settings scopes. Agent Plugins v1 has no marketplace | MCP `trust` unsupported | Extension settings, sensitive values in the keychain | Channels, not a widget host | Skills can be marked `learned` / `auto-skill` |
| Hermes | `plugin.yaml` + `register(ctx)` | Tools, hooks, commands, skills, providers, approval transport | Restart after enable. No hot reload on the page read | In-process Python. Approval transport cannot widen policy | `plugins.enabled`, default off. Git pin | Cards via `post_card` | Skills yes (`skill_manage`). Plugins no, until enabled |

---

## Recommendation for Orb

Ship one plugin spec in Go, and take the lifecycle from Cordis without taking the Node runtime. Orb is a Go daemon and a native host. Embedding Cordis, or loading agent-written Go into `orbd`, would put untrusted code in the process that holds the permission ceiling. The parts worth copying are the ones that are data and disposal, not the ones that are `eval`.

### One manifest, seven contribution kinds

A plugin directory with `plugin.json`:

| Field | Role |
| --- | --- |
| `id`, `version`, `engines.orb` | Identity and a SemVer range the running Orb must satisfy. A miss does not load. No "accept risk" flag in v1 |
| `capabilities` | The only grant list. Suggested tokens: `prompt`, `skill`, `connector`, `trigger`, `policy`, `surface`, `appearance`, `eval`. Absent means none |
| `prompts` | Persona and fragments. Each fragment has a byte cap. Kimi's 64 KB combined cap is the right order of magnitude for voice; Orb's session pin should stay a name, as ADR 020 already does |
| `skills` | Existing `SKILL.md` layout. This kind is the ADR 020 library, not a second one |
| `connectors` | MCP server specs. Spawned as subprocesses. Icons follow the checks ADR 012 already requires |
| `triggers` | Structured schedules and watches. No free-form shell as the trigger body |
| `policy` | Named knobs inside ranges Orb publishes: turn-arbitration timings, dispatch gate mode, context budgets. Values outside the range fail the load. A plugin cannot add a knob |
| `surface` | Slot contributions. See below |
| `appearance` | Rows in the ADR 028 vocabulary (swatch, material id, eye style, mood). `Patch` already rejects unknown values. A plugin adds rows; it does not ship a shader |
| `eval` | A scorer declaration (name, inputs, output schema). It does not run the promotion decision |

Config is a JSON Schema on the manifest, validated before enable, defaults on the schema, unknown fields rejected. Take Schemastery's failure mode (the plugin does not start half-configured) and its warning about full-object overrides: user settings replace a whole config object, so defaults live on the schema.

### Lifecycle without a process restart

States: `installed` → `enabled` → `loaded`, plus `disabled` and `failed`. Enable and disable are registry writes in `orbd`. Load registers tools, triggers, slots, and prompt names. Unload drops those registrations. The desktop receives the new snapshot on the channel it already has. The web shell drops the old slot modules. Neither process exits.

Do not hot-swap native code. Go plugins and a Cordis-style `apply()` in-process are the wrong reload. Data, MCP subprocesses, and web-slot modules can reload. A change that needs a new Go type is a product change, not a plugin.

Layer order, later wins, Cordis-style: built-in bundles, then the user's enabled list, then a per-profile patch that may only set `disabled` and config. Record departures, not a full copy of the defaults.

`isolate` becomes a Go rule: a preset (a named group of contributions) sees its own policy and tool set. The voice session and a delegated ACP session do not share a mutable tool registry. That is service isolation. File and process confinement stay with the worktree and the MCP subprocess, which Orb already has.

### UI slots, and how the host stays safe

Named slots, host-owned, A2UI-style where the host draws and iframe-style where the plugin draws HTML:

| Slot | Renderer | Why |
| --- | --- | --- |
| `home.card`, `sidebar.entry`, `settings.section` | Declarative JSON the shell maps onto existing MyGo or shell components. The plugin supplies title, icon key, and a `Page` declaration | New navigation without new Go. ADR 013 `PageTool` list is part of the contribution, with the same `read` / `write` / `destructive` risks |
| `surface.block` | Existing LiteXML plus `<dynamic>` iframe (`sandbox="allow-scripts"`, no daemon token, CSP). `orb-check` stays mandatory | ADR 009 already built this |
| `feed.ask` | Not a plugin slot | Approvals stay host-drawn |
| Appearance | Data rows for ADR 028 | The GPU Orb is not a webview |

Theme: the shell pushes Sunbeam tokens as CSS variables into the webview (`--orb-color-…`), the way VS Code pushes `--vscode-*` and Figma pushes `--figma-color-*`. A surface plugin uses those variables. It does not set colors on native views. Gemini-style raw color keys in a manifest are a worse fit for a native shell that already has a token pipeline.

Do not adopt Module Federation or single-spa as the trust story. Do adopt their mount/unmount pairing: every slot registration returns a dispose that runs on disable. MCP Apps `ui://` is the bridge when a **mounted agent's** MCP server wants a panel inside the Feed shell. It is not Orb's plugin format. AG-UI does not need a second implementation; page tools are already that pattern.

### Self-authoring gate

The agent may write a plugin. It may not enable it.

1. Writes go to a candidate directory, outside the live registry. Pi's "write a file and reload" is the mechanism to refuse: reload of a candidate is a dry load (schema, capability check, `orb-check` on surface HTML), not an enable.
2. Enable is a Feed `ask` (ADR 012), listing the capability tokens and the slot ids. Not now leaves the candidate on disk.
3. Build-script equivalents (anything the plugin would execute: MCP command, hook, generated binary) are a separate ask, default deny. DSH's `allowBuilds` and Claude's "install is not a review of the hook command" are the failures this avoids.
4. Prompt, skill, policy, appearance, and declarative surface contributions are the kinds the agent should be allowed to propose in v1. Connectors wait for the existing MCP approval. In-process code is not a kind.
5. Disable and rollback are the same operation: mark the generation disabled and load the previous enabled generation. No restart.

Presets, copied from `@deepseek-ai/dsh-agent-preset`, are named groups: "voice", "delegate", "quiet hours". The voice preset does not include plugin install, matching the prototype's choice to omit `plugin_manager` from the router. The tool that proposes a plugin is available; the tool that enables it is not on the proactive path. ADR 020's rejection of unattended skill rewrites still holds: a candidate can be drafted after a task, and it stays a draft until the Feed says yes.

### What this is not

Orb should not vendor Cordis, should not run plugin JavaScript inside `orbd`, and should not let a plugin replace the approval gate, the permission ceiling, or the evaluator. Those limits are the other half of this work, in [rsi-and-harness-optimization.md](rsi-and-harness-optimization.md).
