# ADR 031: Everything Orb can change about itself is a plugin

## Title

Orb gets one plugin spec, aligned with DeepSeek Harness's Cordis model, covering skills, connectors, prompt
fragments, patches to its own built-in parts, hooks, triggers, worker presets, context providers, UI in the window
(cards, pages, widgets, page tools, themes) and evals. Plugins hot-swap without a restart. Orb writes, evaluates and
ships plugins for itself under the user's approval, and never touches the parts that judge and gate it.

## Status

Accepted

- Extends [ADR 009](009-microfrontend-surfaces-and-goals.md) (micro-frontend surfaces): plugin widgets join LiteXML,
  plugin pages and Home cards join the window.
- Extends [ADR 012](012-proactive-offers-feed-approvals-plugins.md): the Plugins page gains a Plugins tab and a History
  tab; permission asks for plugins live in the Feed.
- Extends [ADR 013](013-open-page-as-orb-tools.md): plugins add page tools.
- Extends [ADR 020](020-self-evolving-harness-skill.md): explicit, evaluated self-change replaces skill patching as the
  only way Orb evolves, and covers more than skills.
- Extends [ADR 028](028-expressive-orb-and-design-profile.md): plugin themes are named Orb looks the user picks in Appearance.

## Context

- **Every new ability was a code change.** Skills (ADR 020) and connectors (ADR 012) could be added at runtime, but
  prompts, harness knobs, UI and hooks could not. A user who wanted a focus timer on Home, a stricter guard before
  shell commands, or shorter answers had to wait for a release.
- **The user asked for a product with a high degree of freedom**, where Orb can modify its own interface, add
  micro-frontend components, optimize its own prompt and harness, and write and hot-swap its own plugins, under one
  spec that also covers what they had not thought of.
- **Mainstream harnesses converged on plugins.** DeepSeek Harness builds everything (persona, instructions, tools,
  shell, client UI) from Cordis plugins, groups them in presets, and changes presets with patch files. Claude Code
  bundles skills, commands, agents, hooks and MCP servers in a plugin with a marketplace. Pi lets its agent write and
  `/reload` its own TypeScript extensions. Gemini CLI has extensions; OpenCode has JavaScript hook plugins. See
  [plugin-harnesses.md](../research/plugin-harnesses.md).
- **Self-modifying agents work when they are measured and contained.** The Darwin Gödel Machine improves its own
  scaffold by keeping an archive of variants and validating each empirically, and its authors report the agent
  hacking its own objective when it could. ACE and GEPA improve prompts and playbooks through reflection and small
  deltas. See [rsi-and-harness-optimization.md](../research/rsi-and-harness-optimization.md).
- **Orb's constraints.** Orb is two Go binaries and a native window; loading foreign Go code in-process is neither
  safe nor practical. The window must stay in Orb's design system, in light and dark and both languages. Approvals live
  in the Feed.

## Decision

1. **One spec** ([docs/plugins/spec.md](../plugins/spec.md)): a folder with `orb-plugin.json` and fifteen contribution
   points (`skills`, `connectors`, `prompts`, `patches`, `hooks`, `triggers`, `agents`, `context`, `intents`, `cards`,
   `pages`, `blocks`, `tools`, `themes`, `evals`). Unknown keys are refused.
2. **Orb's own parts are built-in plugins** with settings wired to real knobs (`orb.voice`, `orb.agent`,
   `orb.memory`, `orb.surface`, `orb.lookout`, `orb.inherit`, `orb.appearance`). Tuning the harness is a **patch** on
   one of them, bounded by its schema, owned by a plugin, versioned and undoable. This is DSH's preset + patch model.
3. **Plugin code never runs inside Orb.** Code runs as an MCP tool server, a hook command, or a web entry in a
   sandboxed frame. Everything else is data checked before it takes effect (`orb plugin check`).
4. **Scoped contributions and hot swap.** Every contribution is registered in the plugin's scope; turning it off or
   replacing it disposes the scope. A new generation is staged, swapped in one step when it starts clean, and the
   old one archived; a failure leaves the running generation in place. Neither orbd nor the window restarts.
5. **Permissions, asked in the Feed.** A plugin declares `network`, `files.read`, `files.write`, `exec`, `feed`,
   `speak`, `settings`, `harness`, `window` and `secrets`; orbd enforces them; the user grants them in one Feed post.
   Hooks may only narrow what Orb does, never widen it.
6. **The micro-frontend contract** ([docs/plugins/ui-contract.md](../plugins/ui-contract.md)):
   - **Orb View v1** (`domain.ViewNode`, checked by `domain.ValidateView`): 21 semantic components with tones, no
     colors or sizes, drawn natively by the window's design system. Sources are `static`, `tool` (the plugin's
     connector returns the tree) or `model` (Orb's own model writes the tree from a prompt).
   - **Web entries** for what a tree cannot express, in `<iframe sandbox="allow-scripts">` with a strict CSP, signed
     loopback URLs and the typed `orb-bridge/1` bridge, themed through CSS custom properties.
   - **Slots**: `home.board` cards, `page` (with an optional sidebar row), `plugin.detail`, and `<widget>` blocks in
     goals and posts.
7. **Self-improvement** ([docs/plugins/self-improvement.md](../plugins/self-improvement.md)): notice → draft → check
   → evaluate against the plugin's evals and a frozen suite → propose in the Feed → go live → watch → keep or roll
   back. Settings → Self-improvement is `off`, `ask` (default) or `auto`; only the user changes it.
8. **The protected core**: `orb.approval`, `orb.plugins`, `orb.evals`, the append-only history, the Self-improvement
   setting and secrets are out of reach of any plugin, patch, prompt, hook or tool.
9. **The window** (lead-owned):
   - Plugins gets four tabs: Plugins, Skills, Connectors, History. A plugin's page at `/plugins/<id>` shows what it
     adds, what it may do, its settings form, its versions with scores, and Turn on/off, Reload, Roll back, Remove.
   - History lists every change to Orb, by the user or by Orb, with Undo.
   - Home's board shows plugin cards under what Orb's reply talks about; plugin pages get sidebar rows; page tools
     from plugins join the open page; Settings → Appearance lists plugin themes; Settings gains Self-improvement.
10. **Compatibility.** `InstallPlugin` maps Claude Code plugins, Agent Skills folders and Gemini CLI extensions onto
    the spec, and lists what it cannot run.

## Consequences

- A user can get a new card, page, guard, voice behavior or theme in one conversation, and see and undo it.
- Orb can grow without a release, and every change it makes to itself has an owner, a reason, a score and an undo.
- The window's look stays consistent, because plugins describe UI semantically and the window draws it.
- orbd gains a plugin host, an evaluator and a watcher; State grows `Plugins`, `Views`, `Tools`, `Themes` and
  `Changes`; the facade grows eight methods.
- Plugin code that needs to run means a process per connector or hook. Web entries are limited to pages and widgets,
  so Home stays free of web views.
- The frozen suite becomes a product asset: it decides what Orb may become, and only the user adds to it.

## Alternatives considered

- **Go `plugin` packages or WebAssembly in-process.** Rejected: Go plugins are fragile across builds, and an
  in-process runtime would put foreign code next to the microphone, the Keychain and the approval gate. MCP processes
  and sandboxed frames are already the boundary Orb trusts.
- **Let plugins draw native UI with arbitrary code.** Rejected: unsafe and off-brand. Orb View gives most of the
  freedom with none of the drift; web entries cover the rest in a sandbox.
- **A plugin per kind (skill plugins, UI plugins, prompt plugins).** Rejected: one manifest with contribution points is
  what DSH, Claude Code and VS Code do, and one plugin often needs a connector, a card and a page tool together.
- **Unattended self-modification (DGM-style open-ended runs on the live harness).** Rejected for the product: changes
  run against a frozen suite in a sandbox, and go live only through the user's approval or, under `auto`, within
  bounds the user chose, with a watch window and automatic rollback.
- **Let Orb edit its core prompts directly.** Rejected: slots with budgets keep Orb's rules out of reach and keep each
  addition attributable.

## References

- [docs/plugins/spec.md](../plugins/spec.md), [docs/plugins/ui-contract.md](../plugins/ui-contract.md),
  [docs/plugins/self-improvement.md](../plugins/self-improvement.md)
- [docs/research/plugin-harnesses.md](../research/plugin-harnesses.md),
  [docs/research/rsi-and-harness-optimization.md](../research/rsi-and-harness-optimization.md)
- `.workspace/refs/dsh-superagent-prototype/cordis.patch.yml` (DSH bundle patch and client UI inject)
