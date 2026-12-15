# Reference teardown

Date: 2026-12-06. Read against the checkouts and installed apps below. This is a product and architecture teardown for Orb Phase 1 (one full-duplex voice agent on a single Mac, mounting the user's existing ACP coding agents). It is not a line-by-line porting guide.

## Sources read

| Reference | What was read | Revision |
| --- | --- | --- |
| [deepseek-ai/dsh-superagent-prototype](https://github.com/deepseek-ai/dsh-superagent-prototype) | `docs/000`–`008`, `src/core`, `src/app`, `src/executor`, `prompts/` | `8c32a9dc` — 2026-10-31, "feat: add the dsh-superagent research prototype" |
| [NousResearch/hermes-agent](https://github.com/NousResearch/hermes-agent) | skill manager, learn prompt, background review, memory store, cron jobs, gateway, subagents, setup import | `081854ff` — 2026-12-06, "fix(gateway,state): avoid self-wakeup spin…" |
| [jackwener/OpenCLI](https://github.com/jackwener/OpenCLI) | `src/` discovery, registry, daemon, extension CDP bridge, adapter skills, changelog | `0c4f3daa` — 2026-12-04, package `2.0.3` |
| Muse (Meta) | Official posts and help, plus later product guides | See [§4](#4-muse-meta) |
| [b-nnett/grok-bot-0.18-reconstructed](https://github.com/b-nnett/grok-bot-0.18-reconstructed) | `source/`, `frontend/`, `docs/ARCHITECTURE.md`. Git LFS installers failed to download (repo LFS budget). | `a9f633e0` — 2026-08-23, documents Grok Bot **0.18.0** |
| `/Applications/Grok Bot.app` | REA `analyze-javascript-application` on `Contents/Resources/app.asar`, then string and schema reads of the same archive | **1.7.0**, `com.anysphere.sand`, asar dated 2026-12-03 |
| [LodyAI/Lody](https://github.com/LodyAI/Lody) | `packages/components` session list, status tiers, side panel; [docs](https://lody.ai/docs/parallel-agents/) | `9fe96b9b` — 2026-12-05 |
| `/Applications/Lody.app` | Bundle identity plus string presence of the session-list vocabulary | **0.109.0**, `ai.lody.desktop`, 2026-10-31 |

Checkouts live under `.workspace/refs/` and are gitignored.

REA on Grok Bot 1.7.0 completed with `integrity_policy: record-and-continue`. The summary reports 877 source files, 9 browser windows, 14 context-bridge APIs, 16 IPC operations, 3 utility processes, and 6 resolved native-addon bindings. The application graph is 3,713 nodes: 877 asar entries, 381 JavaScript modules, 13 electron-main, 5 electron-renderer (including the voice-host page), and 9 native addons. Native addons (`sand-meeting-recorder`, `sand-window-capture`, `sand-webauthn-signer`, and others) failed the archive integrity check, so those bytes are untrusted and are not used as evidence below. Feature claims for 1.7.0 come from schemas and string literals in the JavaScript portions of the same asar (`dist/electron-main/main-app.cjs`, `dist/node-agent-coordinator/main.cjs`, `dist/electron-preload/preload.cjs`). The 0.18 reconstruction is used only where the 1.7 bundle still uses the same names, and those two layers are labeled.

---

## 1. dsh-superagent-prototype

### What "super agent" means here

In this repository a super agent is **one always-on teammate for one GitHub repository**. It listens to GitHub and, optionally, Feishu. An allowed person, or a rule the team wrote, becomes a Ticket. The Ticket runs in its own DeepSeek Harness session and directory, and the answer goes back to the conversation that asked. A local web panel shows only what needs a person.

The README is explicit that this published tree is a research prototype, not the internal system and not the full design in *Exploring Super-agent Design*. Some article designs are called future work.

The product rule, from `docs/000-philosophy.md`:

> Take as little human attention as possible, and give as much value as possible.

It acts only when addressed by an allowed person, or when a written rule allows it. Unsolicited work starts in a mode that only records what it would have done. It speaks only when a person must act or can use a result: one confirmation, silence while it works, then a result, a decision, or a failure. One concrete question at a time. A draft stays unfinished. The goal line at the end of that doc: "The right help at the right time, and nothing at any other time."

Default accept mode is `observe` (`src/policy.ts`): inferred work is assessed and stored as "would accept"; nothing is accepted until the team switches to `auto`. Explicit requests work in `off`, `observe`, and `auto`.

### Architecture

One DeepSeek Harness process (`dsh --profile superagent`), installed as a plugin bundle (`cordis.patch.yml`). `Runtime` (`src/app/runtime.ts`) is the composition root. `Engine` (`src/core/engine.ts`) is the only writer of Triggers, Threads, Decisions, Tickets, and Assignments. Side effects are enqueued inside the transaction and run after commit. A pass runs every 2 seconds.

There is no planner model. Two LLM roles:

| Role | What it is |
| --- | --- |
| Orchestrator | One resident session, preset `dsh-superagent-router`. Assesses and routes. Relays worker reports to people. Prompt forbids implementation plans and forbids solving worker blockers. A routing note is at most 30 words. |
| Worker | One session `worker-<ticket id>` and one directory per Ticket, preset `dsh-superagent-worker`. Owns investigation, technical choices, and verification. Does not send IM itself. |
| `DshExecutor` | Host code that launches those sessions. Not a model. |
| `MasterAssessor` | The same main session, with eval tools. Not a separate process. |

Workers get file, search, shell, jobs, web search, skills, todos, and subagents. Subagents inherit the worker allow-list and lose tools when the Ticket ends. Both presets run as the operator's OS user (`danger-full-access`). The docs say that is not a security boundary.

Full duplex, in their sense: a foreground shell becomes a background job after 5 seconds, and the job's end wakes the worker. A person's message can take a slot ahead of a new launch (`maxWorkers` default 3). The voice of the system is the orchestrator; the slow work is the worker.

### How tools, skills, and sessions are mounted

Tools are registered in `decorate()` from the host. The main session gets 14 app tools (`orchestrator_read`, `orchestrator_route`, reply, eval, settings, policy) plus a small Harness shell that refuses `sleep` and long waits. The worker gets six app tools, including `orchestrator_report`. A question for a person is a structured `human_action` that the main session sends. After a Ticket ends, worker tool calls are refused, unless a person is continuing a blocked or failed session.

Skills are prompt packages, not domain objects. `src/app/skill-files.ts` loads `skills/dsh-superagent-github/SKILL.md` and `skills/dsh-superagent-feishu/SKILL.md`. Workers are told to load the matching skill.

Each worker directory is under `<stateDir>/work`. An optional prepare command (documented as `git worktree add`) runs once. `PATH` is prefixed with shims so `gh` is the agent CLI. Git config for those shells is the agent's, not the operator's global config.

### Domain and memory

Work moves Source → Trigger → Thread → Eval → Ticket → Assignment → Executor, and results go back through a Channel.

- A **Trigger** is one immutable event. Accepting it twice creates one Ticket.
- A **Thread** holds Triggers in order, subscriptions, and at most one Eval at a time.
- A **Mandate** is what accept grants (policy version, scope, explicit vs inferred). Wider scope means a new Ticket. Only a person's stop withdraws it.
- A later human message on a Ticket's own Thread resumes that Ticket and skips Eval. The orchestrator may stop the work. It does not re-decide it.
- Subscriptions fan a Trigger out to every live subscriber. Context-only follows deliver text and grant no authority.

`src/core/memory.ts` is an in-memory repository for tests. Runtime persistence is SQLite `orchestrator.sqlite` (triggers, threads, tickets, decisions, effects, outbox, kv) plus the Harness session transcripts. Nothing deletes old rows. Recall is `orchestrator_read` walking ids. There is no cross-session memory object.

### Triggers and UI

GitHub polls notifications (default 60s) and, if switched on, issues, PRs, comments, and CI. Feishu is an optional live consumer plus history backfill. Nothing starts from a person typing into the main session. Sources produce Triggers; the pass evaluates the queue.

A deterministic **gate** handles "who, and did they address the agent?" The model **assessment** runs for inferred candidates. In `observe`, a positive assessment is recorded and not accepted.

The panel is a Harness sidebar labeled Superagent. Tabs: Overview, Source, Trigger, Eval, Execution, Settings. Overview leads with Tickets that need a person, then actionable system problems. A healthy state takes no extra space (`docs/005-panel.md`).

### Absent relative to the article

The README does not list the gaps. Checked against the article's published sections and this tree:

- No watchdog session that judges drift and rewrites prompts.
- No split between a cloud agent loop and an on-device daemon. If the machine sleeps, the agent stops.
- No speculative execution mode.
- The router still has bash and read. The article described a router that might not.
- Sources are GitHub and Feishu only. One repository.

### What Orb should borrow

- The attention rule as a product constraint: confirm once, stay quiet while the mounted agent works, speak again for a result, a decision, or a failure. One structured question.
- `observe` before `auto` for anything the user did not ask for. Show "would have done this" before doing it.
- A deterministic gate before any model call: who, which surface, did they address Orb, does a session already own this thread.
- Ownership routing. Once a thread belongs to an ACP session, later events go there. The voice agent may stop the work. It does not re-plan it. Out-of-scope speech becomes a new piece of work (their hand-back).
- The voice agent routes and speaks. The mounted agent implements. A routing note that cannot smuggle an implementation plan.
- Do not block the voice turn on the coding agent. Slow work reports back as a message. A new utterance preempts launching more work.
- Put an id and one line in the voice context. Leave the transcript with the ACP session.
- The panel's first list is "needs a person." A healthy system takes no space.

### What Orb should avoid

- Becoming the team bot: its own GitHub user, Feishu identity, allow-lists, and posts in other people's names.
- A worker farm that replaces ACP. `DshExecutor`, per-ticket worktrees, and `danger-full-access` exist because this system *is* the coder.
- Ticket, Eval, and Mandate as the user-facing model. Keep "this thread already has a session." Drop the audit bureaucracy for a single user.
- Treating an ever-growing SQLite event log, or the router transcript, as memory.
- A second model that edits prompts and rules.
- Opening repo work because a conversation looked like a bug. Their own philosophy only allows that under a written rule, and the prototype records it first.

---

## 2. Hermes Agent

Docs: [skills](https://hermes-agent.nousresearch.com/docs/user-guide/features/skills), [memory](https://hermes-agent.nousresearch.com/docs/user-guide/features/memory), [cron](https://hermes-agent.nousresearch.com/docs/user-guide/features/cron), [messaging](https://hermes-agent.nousresearch.com/docs/user-guide/messaging). The notes below are from this checkout, which is ahead of any cached summary of those pages.

### Self-authored skills

`tools/skill_manager_tool.py` states the split in the module docstring: skills are procedural memory ("how to do X"); `MEMORY.md` and `USER.md` are broad and declarative.

The tool is `skill_manage`. Actions: `create`, `patch`, `write_file`, `remove_file`, `delete`. New skills land in `HERMES_HOME/skills` (default `~/.hermes/skills`) or `skills.create_dir`. Layout:

```text
<skills>/<category>/<skill>/SKILL.md
  references/  templates/  scripts/  assets/
```

Existing skills, including bundled ones, are patched in place. Search order is trusted project skills, then the profile, then `create_dir`, then `external_dirs`. Project dirs are `<git-root>/.hermes/skills` and `<git-root>/.agents/skills`, and only if that root is trusted.

Frontmatter gate: file starts with `---`, YAML mapping, required `name` and `description`, non-empty body. Name matches `^[a-z0-9][a-z0-9._-]*$`, max 64 characters. Description hard cap 1024; the **index** cap defaults to 60 characters (`SKILL_PROMPT_DESC_LIMIT`), and a new description wider than the index is rejected. Body cap 100,000 characters. Optional fields include `platforms`, `environments`, `requires_apps`, `deps`, `compatibility`, and `metadata` (Hermes prefers `metadata.hermes.tags` and `metadata.hermes.related_skills`). agentskills.io compatibility is by convention (`SKILL.md`, `.agents/skills`, `.claude/skills`), plus Hermes-only fields. A skill can carry `metadata.hermes.blueprint`, which `cron/skill_blueprints.py` turns into a cron job.

An advisory linter attaches warnings and does not block the write. A security scan runs for the background writer. `skills.write_approval` defaults off; when on, the write is staged for replay.

### How a new procedure is learned and saved

Three writers, one tool.

1. **The user asks.** `/learn` (`agent/learn_prompt.py`) is a normal turn. An empty request means "the workflow we just did." The prompt tells the model to inventory with existing tools, **patch an existing skill first**, and create only if none matches. Long material becomes a short `SKILL.md` plus `references/` chapters. Source text is treated as data, not instructions.
2. **A periodic nudge, not "after every complex task."** `agent/review_signals.py` counts tool-calling iterations since the last skill review. Default `skills.creation_nudge_interval` is 10. Memory uses user turns, default 10. After a finished turn, a background fork runs only if a review is due, there is a final response, and the turn was not interrupted.
3. **The fork.** `agent/background_review.py` starts a daemon agent on a snapshot. Its tools are the skills toolset, memory only if that nudge fired, plus `read_file` and `search_files`. `write_file`, `patch`, and `terminal` stay denied, so writes go through `skill_manage`. The prompt says to be active ("most sessions produce at least one skill update"), to patch before creating, and to write class-level skills. It must `skill_view` before patching. It must not save "this tool is broken," one-off narratives, or unresolved failures. Cron sets `skip_background_review` (the scheduler comment cites about 30k tokens per event). Delegated children skip it too.

A later curator can consolidate duplicates. It is a separate pass and off by default in the docs. Pinned skills refuse autonomous edits.

### Triggers and cron

Store: `HERMES_HOME/cron/jobs.json`, outputs in `cron/output/`. `create_job()` (`cron/jobs.py`) records `id`, `name`, `prompt`, `skills`, `schedule`, `repeat`, `deliver`, `origin`, `enabled`, `state`, `next_run_at`, optional `workdir`, `script`, `model`, `monitor_script`, `monitor_url`.

`schedule.kind` is `cron`, `interval`, or `once`. Accepted input includes `30m`, `every 2h`, `in 30m`, `every monday 9am`, raw 5-field cron, and an ISO timestamp. That is a parser, not free-form English.

The agent tool `cronjob_manage` can create, update, pause, resume, remove, and run jobs. A job runs in a fresh session with no current-chat context. Delivery defaults to `origin` (the surface that created it), or `local`, `all`, `inbox`, a room, or `platform:chat_id:thread_id`. The delivered text is the final assistant message. Cron cannot ask questions.

The gateway process starts an in-process ticker, default 60 seconds. The ticker can also run without a gateway. There is no inotify trigger that wakes the agent. A monitor job runs a script or GETs a URL (30s, 256 KiB cap), SHA-256s the output, and skips the agent when the hash is unchanged.

### Memory

`MemoryStore` (`tools/memory_tool_store.py`) keeps two files in `HERMES_HOME/memories/`: `MEMORY.md` (environment) and `USER.md` (who the user is). Entries are joined by `\n§\n`. Defaults are about 2200 and 1375 characters. Both blocks are a frozen snapshot at session start; mid-session writes hit disk and do not change the live system prompt (prefix-cache stability). The `memory` tool's schema tells the model that procedures belong in a skill.

Session recall is FTS5 over the profile SQLite `state.db` (`messages_fts`). Cron hits are demoted. Subagent transcripts are stored and hidden from search. There is no LLM inside the search tool.

### Gateway and subagents

One `GatewayRunner` (`gateway/run.py`) owns messaging adapters, an agent cache (max 128 sessions, 1 hour idle), the cron ticker, and housekeeping. Platforms include local, Telegram, Discord, Slack, WhatsApp, Signal, Matrix, email, SMS, webhooks, and others. Ingress is auth, then slash commands, then interrupt-if-running, then session, then `AIAgent.run_conversation`.

Session keys are per platform and chat (`gateway/session.py`), not one global transcript. Cross-chat recall is search. Unknown DMs get an 8-character pairing code (1 hour TTL, rate limits, operator approval) instead of a turn. Voice in this tree is TTS of a finished reply (`off | voice_only | all`), not a full-duplex loop.

`delegate_task` spawns a child `AIAgent` with a fresh conversation. The parent sees a summary, not the child's tool calls. Children cannot `delegate_task` (unless configured as orchestrators), `memory`, `send_message`, or `cronjob_manage`. Default depth is 1.

Import from other agents is a setup hook (`hermes_cli/setup_agent_import.py`). It detects `~/.claude`, `~/.codex`, `~/.cursor`, and a few others, offers a preview, and shells out to a catalog plugin `agent-importers` that is **not in this checkout**. Separately, skill discovery can already see `.agents/skills` and `.claude/skills` without copying them.

### What Orb should borrow

- Procedures in on-demand `SKILL.md` packages; standing facts in two small bounded files. The index stores a one-line description, not the body.
- User-asked learning: patch an existing skill, create only if nothing matches, large notes become chapters, source text is data. That is the right shape for "skill-ify this website."
- The "do not capture" list: no broken-tool notes, no one-off stories, no failed attempts dressed up as a workflow. Advisory lint, hard frontmatter gate, pin to freeze a skill the user wrote.
- Schedules as structured jobs (`cron | interval | once`), natural forms parsed into those kinds, delivery back to the surface that asked, prompt self-contained. A hash monitor so "nothing changed" stays quiet.
- A skill blueprint that declares its own schedule, so the procedure and the trigger travel together.
- Recall over the real transcript, with cron and child sessions demoted, rather than a second memory essay.
- Child workers that cannot write shared memory or schedule more work, depth 1, summary returned.

### What Orb should avoid

- A private `~/.hermes`-style home that owns the conversation. Orb's continuity is the ACP session the user already has.
- The background review as shipped. It is biased to write, it is unattended, and the project itself turns it off for cron because of the token cost. Full-duplex voice would fire it constantly. Learn on an explicit "save that."
- Copying Hermes tool names into skills. An Orb skill has to name the mounted agent's tools, or the ACP session cannot run it.
- Cron as a second agent in a fresh session. Deliver a nudge into the existing session or the feed.
- Import-by-copy from `~/.claude`, `~/.codex`, `~/.cursor`. Mount those skill directories.
- The messaging gateway and reply-TTS as the voice architecture.

---

## 3. OpenCLI

### How a website becomes a command

Startup (`src/main.ts`, `src/discovery.ts`) loads built-in adapters from the package `clis/`, then `~/.opencli/clis/`, then plugins. The same `site/name` is overwritten, so a user file replaces a built-in. The manifest registers metadata and lazy-loads the module on first run.

The runtime format is **JavaScript** that calls `cli()`. `.yaml` files are skipped with a warning (`docs/developer/yaml-adapter.md` says YAML is unsupported; that page still mentions TypeScript, and `docs/developer/ts-adapter.md` shows `.ts`, but discovery does not load `.ts` — "`.ts` adapters are no longer loaded"). Shipped adapters under `clis/` are `.js`.

Naming: `cli({ site, name })` becomes `opencli <site> <name>`. Args are positionals or flags. The CLI envelope is `{ ok: true, data }` or `{ ok: false, error: { code, message, hint } }` on stdout, logs on stderr.

Strategies in `src/registry.ts`: `public`, `local`, `cookie`, `intercept`, `ui`. `public` and `local` default to no browser. The others default to a browser session. `access` is required: `read` or `write`.

A browser command's `func` is `func(page, args, debug)`. A Node command's is `func(args, debug)`. Pipelines (`fetch`, `map`, `limit`, …) run instead of `func` when present. Example shape from `clis/zlibrary/search.js`: `strategy: Strategy.COOKIE`, `browser: true`, typed `args`, `columns`, and a `func` that uses the page. `clis/v2ex/hot.js` is a public pipeline with `browser: false`.

Sessions: ephemeral by default (`site:<site>:<uuid>`), or persistent `site:<site>` when the adapter sets `siteSession: 'persistent'`. Ephemeral tabs are released when the command returns.

### Browser bridge, CDP, and auth

Default path (`docs/guide/browser-bridge.md`, `src/daemon.ts`, `extension/src/background.ts`, `extension/src/cdp.ts`):

The Node CLI sends an HTTP POST to `127.0.0.1:19825/command`. The daemon forwards the command over WebSocket to the MV3 extension in the user's Chrome profile. The extension uses `chrome.debugger.sendCommand` to address an owned tab via CDP.

The daemon is loopback-only, port 19825, auto-started, and stays up until `opencli daemon stop`. The extension holds `debugger`, `tabs`, `cookies`, and `<all_urls>`. Page JS runs via CDP `Runtime.evaluate`. A separate `cdp` action is an allowlist (Accessibility, DOM, Input, screenshot, layout). Arbitrary CDP methods are rejected.

Login is the Chrome profile where the extension is installed. OpenCLI does not launch Chrome and does not copy a user-data directory. It opens an **owned window** in that profile, so cookies are shared and the user's tabs stay put. `opencli browser bind` attaches a tab the user already opened, and a bound session cannot create or close tabs. Profiles are context ids plus aliases in `~/.opencli/browser-profiles.json`. That file does not store cookies.

`opencli <site> login` / `whoami` probe the live session. Cookie reads require a domain or URL; a full jar dump is rejected. Traces redact cookie, authorization, and token-like fields. One exception: media download can write a temporary Netscape `cookies.txt` for yt-dlp and then delete it.

Direct CDP (`OPENCLI_CDP_ENDPOINT`, `src/browser/cdp.ts`) is a different path: Node opens a WebSocket to a debugging endpoint. The docs start a **new** Chrome with `--remote-debugging-port` and a separate user-data dir. That is not the daily profile, and it is a raw DevTools socket rather than the extension allowlist.

### Electron

**Electron app automation is not in OpenCLI 2.0.** Changelog 2.0.0 (2026-10-17): "Electron desktop automation, its app registry and public launcher export, site sitemap knowledge, and external CLI Hub passthrough are removed. Direct CDP connections to Chrome remain supported." Older desktop adapters (`trae-cn`, `trae-solo`) are gone. `tests/e2e/management.test.ts` asserts they are not discovered, including a leftover `~/.opencli/apps.yaml`.

### How new adapters are generated

There is no in-repo model that writes adapters. Authoring is the `opencli-adapter-author` skill plus CLI tools (`docs/developer/ai-workflow.md`):

1. `opencli list search --site …` and reuse an existing command when it covers the job.
2. Recon in the user's browser: `browser open`, `state --diagnostics`, `network`, `network --static` (captured requests plus an AST scan of loaded scripts; caps on script size and time; external scripts fetched without browser credentials).
3. `opencli adapter init <site>/<command>` scaffolds `~/.opencli/clis/<site>/<command>.js`.
4. The agent edits that file.
5. `adapter check` validates and does not run. `adapter test` runs the real command, including writes, with a 30s timeout in this checkout.

`opencli-browser` is the ad-hoc driver (navigate, click, fill, extract) and tells the agent to hand reusable commands to the author skill. `opencli-autofix` patches only the failing adapter file, stops on auth, bridge, CAPTCHA, and rate limits, and caps repair at 3 rounds. `opencli-usage` is the catalog lookup: `list`, then `--help -f json`.

### What Orb should borrow

- A durable command identity: `site/command`, explicit args, `access: read|write`, JSON envelope, typed errors, user override directory so a generated skill survives and can replace a built-in.
- Login by running inside the browser profile that is already signed in. Owned window by default. Touch the user's tab only through an explicit bind. Do not persist cookies.
- Ephemeral by default, persistent only when a later call must continue the same page. Record that choice on the skill.
- Recon once, then freeze a deterministic function. Steady-state calls do not invoke a model. `check` without execution, `test` as a real run.
- Auth and bridge failures are environment, not a broken skill. Cap repair loops. An empty successful payload is often the site, not a bug.

### What Orb should avoid

- The general `browser click|eval` loop as the product. That is OpenCLI's second product. Orb can keep a private recon mode while authoring, then call the frozen skill.
- Treating this repo as an Electron implementation. Desktop automation was removed in 2.0.0. An Electron skill needs Orb's own attach story (the app's debug port, or an equivalent). A raw `OPENCLI_CDP_ENDPOINT` against a second Chrome profile is the wrong substitute.
- YAML adapters and loading `.ts` at runtime. The working contract is a `.js` `cli()` file.
- The extension's `debugger` plus `<all_urls>` if Orb only needs one site. Scope the bridge to the skill's domain.
- Sharing one persistent tab across concurrent calls.

---

## 4. Muse (Meta)

"Muse" in the personal-agent space, as of late 2026, is **Meta's Muse**: a personal agent that runs on a cloud VM, talks in a long chat (and in WhatsApp), and keeps working after the app is closed. It is not the older video product at the same `muse.ai` domain's historical meaning, and it is not a coding-agent host.

### Primary sources

- [Introducing Muse](https://about.fb.com/news/2026/09/introducing-muse-personal-ai-agent/) (8 Sep 2026, page also marked 10 Nov 2026). Personal agent, Muse Secure VM, Muse Spark, proactive help with goals, suggestions unprompted, continues after the app closes, comes back when something changes or when it needs approval (email, purchase). Sentinel agent gates internet egress. Credentials go to secure storage. Audit trail. US rollout on iOS, Android, and muse.ai. WhatsApp carries the conversation.
- [How We Designed Muse](https://muse.ai/blog/how-we-designed-muse) (Mona Sarantakos and Christine Awad, 8 Sep 2026). One main chat you can interrupt, plus side chats. Proactive messages have a high bar and can be turned down in conversation. Background work is evaluated and surfaced only when it is new or needs input. Goals tab for long-running plans. Deterministic approval cards for irreversible actions. Artifacts (documents, dashboards) beside chat text. Ideas during onboarding, in an Ideas tab, and as adjustments to a plan. Activity log under the avatar. Memory files the person can read and edit.
- [Muse Charm help](https://www.meta.com/help/muse-charm/1166962762530025/) (Meta Help Center, updated about 4 Dec 2026). Task updates when work is done, needs input, or fails. An alert can also report a change in an event the person asked Muse to monitor. Suggestions can be acted on, dismissed, or steered by voice ("less of this", "turn off suggestions"). Spaces are small dashboards created by asking.
- [CNBC, 8 Sep 2026](https://www.cnbc.com/2026/09/meta-personal-ai-agents-public-reckoning-privacy-safety.html), quoting Meta's Wang: the app feed shows updates from connected Facebook and Instagram accounts, or articles and stories from the web, depending on what the person wants summarized. The WhatsApp edition omits the feed and the ideas tool. The core conversation is the same.

The launch post does not specify card types, a generation clock, or a feed prompt. Those details come from product guides written against the running app.

### Feed model, from guides (secondary)

| Guide | Date | What it reports |
| --- | --- | --- |
| [metamuseai.site](https://metamuseai.site/muse/goals-feed-ideas/) | Tested 5 Oct 2026 on muse.ai | Tabs: Chat, Search, Feed, Ideas, Goals, Library. Feed items have title, short summary, time, heart, Discuss. Editable "Your feed prompt" (their account's default: interests, clear tone, quick to skim, avoid clickbait) with Edit and Generate. Mixed news and connected-account items such as email follow-ups. |
| [SakurabaSystem feed guide](https://sakurabasystem.com/muse/en/articles/feed.html) | Undated; fetched 6 Dec 2026 | Each post is written fresh from live web search, connected services, the brief, goals, and memory. A new feed starts with fixed introductory posts. New posts appear in the tab with no push notification. Timing is system-side; the person cannot set or hurry it. Order is not purely chronological: unseen posts and posts with a deadline sit higher. Reading is not treated as a preference. Heart, delete, Discuss, and sometimes "why I created this." No off switch; narrow the brief or delete posts. |
| [AUL Review](https://beam.jpn.org/review/meta-muse-feed-ideas/) | Updated 5 Dec 2026, says it follows Muse's official docs | Same brief, heart, Discuss, why-created, delete. Materials: web search, social posts, connectors (mail, calendar, finance, health), profile and memory, active goals, and past posts (to avoid repeats). Side-chat content is not used for taste. Cadence is not user-settable. Prompt edits change the next post, not posts already published. |
| [YouTube walkthrough](https://www.youtube.com/watch?v=wHn0hTjvFoo) | Launch-era | Feed prompt can be time-specific ("finance news in the morning, book recommendations in the evening"). Each post is written for that person. Status display shows what Muse is doing, has done, and will do, including permission. |

Treat the cadence and "no push for feed posts" claims as guide reports, not as a sentence in Meta's newsroom post. They agree with each other across October–December 2026, and they agree with the design post's separate rule that **chat** interruptions must clear a high bar.

### Card types and how it decides

Three proactive surfaces, plus chat:

| Surface | Role | How it is steered | Interaction |
| --- | --- | --- | --- |
| Feed post | A short briefing written for one person | Plain-text brief, chat ("more of this"), heart / Discuss. Goals and connectors are inputs. | Discuss opens a conversation on that post. Delete. Sometimes an explanation of why it was written. Idea-based posts carry a build action. |
| Idea | "I could do this for you," grouped by theme | Goals, conversation patterns, feed reactions. "More like this" / "Not interested." | "Let's do it" starts the work. Long-press dismisses. Cards expire, or leave after they are built, or when the task no longer applies ([ideas guide](https://sakurabasystem.com/muse/en/articles/ideas.html)). |
| Goal | Ongoing work Muse keeps checking | Created in chat or from categories. The October test showed a status line such as a scheduled check, and a scheduled-task card. | Status and timeline. Delete from the goal menu or by asking. |
| Task alert | Operational, not a magazine card | The person asked, or asked Muse to monitor an event | Push when done, blocked, failed, or the watched event changed (Charm help). |
| Space | A small dashboard (quote, prices, …) | Asked for in chat | Glanceable; Charm help calls this out separately from the feed. |
| Approval card | Irreversible action | Policy default: ordinary browsing proceeds, email and purchase stop | Accept / reject. Design post. |

Decision rule, compressed from the design post plus the guides: goals and standing tasks run on a schedule and on events; a result is interrupted into chat only when it is new or needs a decision; the feed is a separate, quieter magazine whose topics follow the brief and whose taste follows explicit reactions, not mere reads.

### What Orb should borrow

- Separate **operational items** (session finished, permission needed, a watch fired) from **briefing items** (a short card written because it might matter). Operational items may speak. Briefing items wait in a feed.
- A one-paragraph brief the user can edit, plus "more of this / less of this" in the voice conversation. Topics and exclusions in the same text.
- Every briefing card can become a conversation (Discuss) and can say why it was created. Discuss routes into the owning ACP session when the card is about that work.
- Ideas are proposals with an explicit start action. Looking at a card does not start work. Dismiss, expiry, and "more like this" are the learning signals. Reading is not a signal.
- Goals are ongoing watches with a visible status line, distinct from one-shot chats.
- Approval cards with accept/reject for irreversible actions. A full activity log the user can open.
- High bar for speaking unprompted, and the user can say "turn that down" in conversation.

### What Orb should avoid

- A cloud VM, a second Sentinel agent, and purchasing on the user's behalf. Phase 1 is local and single-user. Design the feed so a later steward could mount this runtime; do not build Muse Secure VM.
- A newspaper as the primary UI. Orb's feed is what the mounted agents and the user's watches produced. A written daily brief is a card type, not the product.
- System-chosen cadence with no off switch, if the guides are right about Muse. Orb triggers are user-owned and can be paused.
- Taste learned from connected social accounts. Orb's inputs are local: ACP sessions, files the user asked to watch, skills, and memory the user can read.
- Avatar, personality, and a main-chat-only identity. Orb is the place you talk to the agents you already run.

---

## 5. Grok Bot

### Two artifacts

The reconstruction is **Grok Bot 0.18.0** (internal name Sand, Electron 42). It rebuilds the Electron main, host, coordinator, and local-exec processes in readable TypeScript and keeps the minified shipped renderer. Inference router, local usage totals, and the local Docker box are experiments in that repo, not 0.18 product behavior (`README.md`, `source/shared/inference-router.ts`, `source/shared/box-runtime.ts`).

The app installed on this machine is **Grok Bot 1.7.0** (3 Dec 2026). It is four months newer. Where they differ, 1.7.0 wins. The reconstruction is still the only readable map of the process split, and 1.7's bundles still contain the same subsystem names (`SendToAgent`, `computerUse`, `MeetingRecorder`, routines, local-tool permission).

### What the product is

0.18's system prompt opens as a warm desktop assistant (`source/host/runner/system-prompt.ts`). Each agent is a named persona (`profile.json`: name, description, title, avatar) with its own chat, memory, and a desktop. Plain assistant text is private. The user sees a real `SendMessage`. Agents message each other with `SendToAgent`. `CreateAgent` / `UpdateAgent` exist; agents do not delete each other. 1.7's coordinator bundle still contains the `SendToAgent` tool name and `SetProactiveMessaging`.

Two machines in 0.18:

- The agent's computer ("box"): a remote Linux desktop, one screen per agent, filesystem `/home/box` and `/workspace`. The user watches it over VNC. Computer use and browser use are subagents. The main agent is told not to click; shell GUI automation (`xdotool`, `osascript`, Playwright, CDP) is blocked.
- The user's Mac: `ExternalShell` / `ExternalRead`, every action approval-gated. Repo edits are steered to a Cursor cloud agent.

1.7 still has `computerUse` in `main-app.cjs` and the coordinator, a local-exec daemon (`dist/local-exec-daemon/main.cjs`), and `localToolPermission` defaulting to `"ask"` with an admin ceiling mapped from `ASK` / `ALWAYS` (`getLocalToolPermissionChoice`, `LocalToolPermissionCeiling`). The exact strings `ExternalShell` and `ExternalRead` do not appear in the 1.7 asar, so the 0.18 tool names should not be assumed unchanged.

Plugins are "connectors" on the Cursor account (`SearchPlugins`, `InstallPlugin`, `AddMcpServer`, …). Skills in 0.18 are `SKILL.md` workflows (`source/shared/workflow-model.ts`), separate from cron routines.

### Triggers and proactive behavior

0.18 routines are a saved prompt plus a trigger, `automation.json`, max 50 per agent, 20 runs kept (`source/shared/automations.ts`). The model is told to create them aggressively. Trigger union:

- `cron` in the user's zone, including `@hourly`, `@daily`, `@every 30s`
- `slack`, `github`, `microsoftTeams`, `linear`, `sentry`, `pagerduty`
- `group` of up to 8 listeners

Wake cue is `[routine]`. Event payloads are wrapped and labeled as data. Quiet runs may end with no `SendMessage`. Finite watches are supposed to delete themselves. Saving can raise a confirm card. Fires arrive on a notify bus from the Cursor backend, with a safety poll. File watching in 0.18 (`WatchedDirectory`) is for the agent's own state dirs, not a user-facing "watch this folder."

1.7 still has those listener names in `main-app.cjs` and the coordinator (`cron`, `slack`, `github`, `linear`, `microsoftTeams`, `pagerduty`, `sentry`, `webhook`, plus schedule kinds `event`, `group`, `once`). Locale strings include "Suggested routine:", "Routines paused while you were away," and routine sync failures. Renderer chunks exist for an automation detail panel, webhook fields, a purchase dialog, and manage-automations. `SetProactiveMessaging` is a tool name in the coordinator.

Notifications in 0.18: OS banners when the window is unfocused, kinds `agent-needs-input` and `agent-done`, per-agent toggle, 5 second throttle, body capped at 140 characters.

### Voice

**0.18 voice is dictation into the composer, not a call.** `frontend/src/recovered/features/conversation/workspace/voice.tsx`: `MediaRecorder`, states `idle | requesting_permission | recording | processing | error`, 0.5s minimum, 300s maximum, transcript inserted into the draft. Transcription is a Cursor `transcribeAudio` RPC. No TTS, no barge-in.

**1.7 has a voice call with barge-in, and dictation settings beside it.** Evidence from `main-app.cjs` and `preload.cjs`:

- A voice-host window (`dist/renderer/src/electron-renderer/voice-host/voice-host.html`, title "Sand") and `preload-voice-host.cjs`.
- RPC `mintVoiceCallCredential`, `voiceCallHarnessSession` (dial, agent id, spoken language, speed setting), and `voiceCallHarnessTool`.
- Turn-taking in the call runtime: `staySilentPlan({ theyJustTalked, newsOwed, receiptOwed, alreadySpokeThisTurn })` returns spoken or silent. Outcomes include `dropped_caller_barged_in`, `dropped_caller_holds`, `dropped_answered_live`, `carried_by_live_response`. Metrics include `barge_in_overlap_ms_median` and `interruptions`.
- Dictation settings, separate from the call: `activation` is `holdOrDoubleTap` or `tapToToggle`; `whisper` and `refine` booleans; `retention` is `keep` or `none`; hotkeys for hold, toggle, and command; modes labeled dictate vs command, and hold vs hands-free.
- A local meeting recorder (`local-meeting-recorder.cjs`, native `sand-meeting-recorder`) opened behind a `sand_pitman_local` gate, with an unrequested-meeting-approval renderer chunk. The native addon failed REA integrity and is not further described.

So 1.7's voice is a realtime call that can stay silent, owe a line, and be barged in on. It is still the persona's own call, with its own tool harness (`voiceCallHarnessTool`), not a client of an ACP session.

### UI and onboarding

0.18 readable UI (`frontend/src/recovered/features/`): sidebar roster with Needs attention / Unread / Working; a "Working" header; pending tool rows that expand; an async-task list (`subagent | shell | cloud-agent`); cards for permissions, secrets, connectors, and cloud-agent status. Onboarding route `sign-in | onboarding | shell`, steps `meet → computer-demo → jobs → tools → create → hand-off`, with job templates (Night Shift, Inbox Triage, Chief of Staff, Lookout) in `suggestions.ts`.

1.7 still has the locale string "Welcome to Grok Bot" and an `chunk-onboarding-flow` asset. The 0.18 step list was not recovered as identifiers from the 1.7 bundles, so those steps are 0.18-only evidence.

Memory in 0.18: `memory/profile.md` and dated `memory/log/*.md`, plus a 24h synthesis pass under `.dreaming/`. `update_state` targets include `memory`, `routine`, `workflow`, `profile`, `settings`.

### What Orb should borrow

- Long-running work chrome: one "Working" presence, sidebar markers for blocked vs unread vs running, and a separate list of background tasks so a slow ACP turn is not a silent spinner.
- Permission cards naming the action and the target. 1.7's stored choice defaults to ask, with a ceiling that can only tighten. Allow-once with a short TTL (0.18 uses 10 minutes) and a masked secret request so credentials never enter the transcript.
- Handoff states (0.18 computer UI: Action needed / Done / Answered / Skipped) as the pattern for "the mounted agent needs you."
- Notifications only when the window is unfocused, two kinds (needs input, finished), short body, click focuses the session.
- The automation *record*: cron in the user's zone, event listener distinct from schedule, wake cue distinct from a user utterance, quiet when nothing happened, confirm before save, last N runs visible.
- From 1.7 voice, the turn-taking ideas only: a plan that can choose silence, a barge-in outcome, and "they just talked" as a reason to yield. Orb already needs this for full duplex. The implementation stays on-device (the brief's Whisper / Arion path), not Grok's call credential.

### What Orb should avoid

- A persona with its own shell, browser, MCP catalog, memory, and cloud-agent launcher. That is the product the brief says Orb is not.
- `SendMessage` as the only thing the user hears, multi-bubble texting, and "reply before any tool."
- The box: a remote Linux desktop, VNC, and computer-use subagents.
- Many agents that message each other, an org chart, and onboarding that creates a team of job personas.
- The 0.18 instruction to create standing orders aggressively and to message proactively. Schedules are user-owned.
- Voice-as-dictation from 0.18, and the 1.7 voice-call harness as a second agent loop. Copy the barge-in state machine's *outcomes*, not `voiceCallHarnessTool`.
- The inference router and local Docker VM. They are reconstruction experiments.
- Meeting recording. Out of Phase 1, and the native addon did not pass integrity.

---

## 6. Lody — multi-session UI

Lody is a shared workspace that launches the coding agents the user already has, over ACP, on a connected machine. That is the closest product shape to Orb's "one place, many agents," with a team and a cloud sync layer Orb does not need in Phase 1.

Installed app 0.109.0 (31 Oct 2026) contains the strings `My Tasks`, `All Tasks`, `Side Chat`, `snooze`, `worktree`, and `openedBy`. The source checkout is newer (5 Dec 2026) and is the description below. Docs: [parallel agents](https://lody.ai/docs/parallel-agents/), [session control](https://lody.ai/docs/session-orchestration/).

### Session model

`SessionStatus` (`packages/shared/src/schema.ts`) is a small state machine:

- `idle` — waiting for the user
- `running` — turn in progress, optional activity and a `finalizing` phase
- `requestPermission` — permission or an ask-user question
- `initializing` — `git-clone`, `managed-runtime`, `acp`, or `resuming`, with a detail string

Each session has its own agent config, model, and permission, chosen in the composer. A session can own a git worktree (branch `session/…`, own working directory, streamed file changes). Forks that stay on the current workspace, and side chats, share the source directory. A "new worktree" fork starts from committed `HEAD`.

Child sessions record `openedBySessionId`. The sidebar nests them under the opener. The relationship is presentation plus navigation: opening a child focuses the root and restores that tab. Agents can create, reuse, message, and cancel other conversations through Lody's own MCP tools. The docs bound that to Lody conversation data and say it is not a background scheduler. Results return to the requesting conversation. `@` mentions link sessions.

### Sidebar: three ways to look at the same sessions

`LoroSidebar` organize modes (`packages/components/src/stories/SidebarShortcutPills.stories.tsx` labels them Project, Updated, Status):

| Mode | Grouping | What the user sees |
| --- | --- | --- |
| Project (`workspace`) | Local project folders, GitHub repos, then chats | Preview of 5 top-level rows per group, then show more / show less (`MAX_VISIBLE_SESSIONS`). Child sessions collapse under the opener. |
| Updated | One recency list | Flat, preview 20 (`UPDATED_BUCKET_PREVIEW_MAX`). |
| Status | Focus, Later, Settled | `packages/shared/src/status-view/tiers.ts` |

Status rules, all derived from timestamps so replicas do not need a background writer:

- **Focus** is expanded. Permission waits always land here. Manual order. A woken snooze floats to the top until the user places it.
- **Later** is collapsed. Snooze presets: 1 hour, later today (+3h), tomorrow 9:00 local, next Monday 9:00. Countdown label (`3d`, `2h`, `45m`).
- **Settled** is collapsed. Explicit settle, or quiet for 7 days. Rows past 20 fold behind "show all."

Unread is "latest message or expired snooze is newer than the read receipt." A failed turn and a stalled PR delivery are marked as needing the person (`hasFailedTurn`, `deliveryStalled` on the updated-row type).

Owner filter: **My Tasks** vs **All Tasks**, or a set of people. Ownership is `session.userId` and can be transferred. For a single user this collapses to one list; the mechanism is still the right "whose session is this" bit if Orb later shows sessions a mounted agent opened.

Row contents: title, project subtitle, working / unread / permission / offline, PR status and CI, diff stats, worktree flag, owner, machine name on the hover card. Context menu: pin (into named pin sections), snooze, settle, move to focus, archive, rename, mark unread, share, copy branch, go to opener. Pins are manual-order sections and stay out of the status tiers.

### Inside one session

The top tab bar mixes the parent session, child sessions, draft tabs, and viewer tabs (`file` or `diff`) — `session-tab-bar.tsx`. The right side panel is one surface with a single selection (`session-side-panel-tab-bar.tsx`):

`files | changes | pr | browser | ios-simulator | android-emulator | side-session | file | diff`

Activating one clears the other two kinds (fixed panel, side chat, viewer). Desktop layout is conversation plus that side surface. Docs also describe line-level comments, CI, and sending element annotations from an in-session browser back to the agent.

Archive reclaims the worktree. The recommended workflow is one home-page conversation per change, review diffs live, open a PR from the session, then archive.

### What Orb should borrow

- One session list with an explicit status: initializing (and which stage), running, needs permission, idle, failed. Permission and failure outrank recency.
- Nest sessions an agent opened under the session that opened them. Follow-ups and the voice report use that edge.
- Three lenses, even for one user: by project, by recency, by "needs me / later / done." Derived snooze and 7-day settle, so the list does not depend on a sweeper.
- A preview cap with show more, so a busy project does not bury the rest.
- Inside a session: the conversation stays primary; files, the diff, and the PR are a side surface, one of them active at a time. Child and side chats are tabs, not new windows.
- Worktree-per-session when two mounted agents would otherwise write the same checkout. Side chat shares the directory on purpose; a parallel task gets a worktree.
- Archive means the work is done and the checkout can be reclaimed.

### What Orb should avoid

- Team machinery in Phase 1: My Tasks / All Tasks, machine sharing, E2EE workspace sync, share links. The session record can keep an owner id so this can be added later.
- Lody's product as a coordinator of coordinators. Orb is already the voice coordinator. Mounted agents open child sessions; Orb does not need a second "primary agent" product inside Lody's MCP.
- iOS simulator and Android emulator panels.
- A session list that is also a team activity feed. Orb's feed is a different object (see the data model). The list is "what is running."

---

## Consolidated Phase 1

Priorities assume the brief: local, single Mac, single user, full-duplex voice, ACP mounts, skills that wrap sites and apps, a proactive feed, self-configured triggers, borrow skill/MCP config from the user's other agents by mounting it.

### P0 — the loop is real

| Feature | Why this priority | Drawn from |
| --- | --- | --- |
| ACP mount: launch, resume, cancel, permission forwarding, capability negotiation per agent | Without this Orb is another chatbot | Lody ACP client; brief |
| Session ownership: a thread sticks to one ACP session; follow-ups route there; the voice agent does not re-plan | The whole product | dsh subscription pass-through; Lody `openedBy` |
| Voice turn that does not block on the ACP session. Barge-in yields the current utterance. Slow work reports back as a later turn. | Full duplex | dsh 5s background jobs; Grok 1.7 `staySilentPlan` / `dropped_caller_barged_in` |
| Session list: status (initializing / running / needs permission / idle / failed), unread, project, nest children under the opener | The user has to see which hand is busy | Lody status machine and sidebar |
| Speak only for a result, a decision, or a failure. One confirm when work starts. Permission is a card with allow once / always / deny, default ask. | Attention budget | dsh philosophy; Grok permission ceiling |
| Feed of operational items only: needs permission, session finished, session failed, watch fired | Proactive without becoming a magazine | Muse task alerts vs feed; dsh "needs a person" |

### P1 — it remembers and it repeats

| Feature | Why | Drawn from |
| --- | --- | --- |
| Triggers the agent can create and the user can pause: `cron`, `interval`, `once`, `session_finished`, `file_watch`, `webhook`. New inferred triggers start in `observe` (show on the feed, do not run) until the user arms them. | Self-configured, safe by default | Hermes cron record; dsh observe; Grok routine record |
| Unchanged-output suppression (hash the watch or the script) so a quiet watch stays quiet | Feed noise | Hermes `monitor_script` / `monitor_url` |
| Skills: agentskills `SKILL.md` packages, index description capped, patch-before-create, explicit "save that" only. Mount `~/.claude`, `~/.codex`, `~/.cursor`, `~/.agents` skill dirs. Do not copy them. | Skill-ifies procedures the user already has | Hermes skill manager and external dirs |
| Web skill: recon once in the user's signed-in browser, freeze a `site/command` with `read\|write` and an ephemeral-or-persistent session, call it later with no model in the loop | Skill-ifies a website | OpenCLI adapter contract and bridge |
| Bounded memory files (facts vs user profile), editable, injected as a short block. Procedures stay in skills. ACP transcripts stay in the ACP session; optional FTS across them. | Memory without a second brain | Hermes `MEMORY.md` / `USER.md` |
| Side surface on a session: diff and changed files. Worktree when a second session would share a dirty checkout. | Parallel hands | Lody side panel and worktrees |
| Status lens: Focus / Later / Settled, snooze, 7-day settle, permission always in Focus | The list stays about now | Lody status tiers |

### P2 — after the loop is trustworthy

| Feature | Why it waits | Drawn from |
| --- | --- | --- |
| Electron-app skills (attach to a running app's debug port, same frozen-command shape as web skills) | OpenCLI 2.0 removed this; Orb has to design the attach | OpenCLI changelog; brief |
| Briefing cards: a user-editable brief, heart / discuss / dismiss, "why this", reading is not a signal | Easy to drown the operational feed | Muse feed |
| Idea cards with an explicit start action and expiry | Same | Muse ideas |
| Skill blueprints that declare a cron, and agent-authored skills only on an idle pass with a pin escape hatch | Hermes' live reviewer is too eager for a voice session | Hermes background review, `metadata.hermes.blueprint` |
| Child depth: a mounted agent may open one layer of child sessions and get summaries back; children do not schedule or write memory | Useful, easy to recurse | Hermes `delegate_task`; Lody session control |
| Borrow MCP server lists from other agents by mount, the same way as skills | Config reuse | Hermes import offer; brief |
| Daily brief as a cron whose delivery target is the feed, quiet when the hash matches | A card type, not a product | Hermes cron + Muse feed |

### Explicitly out of Phase 1

Cloud steward, multi-device, team sharing, Muse-style purchasing and inbox sending, Grok's remote computer and multi-persona roster, dsh's GitHub/Feishu bot identity, Hermes' messaging gateway, meeting recording, a watchdog model that edits prompts.

---

## Proposed data model

Phase 1, local, one user. Identifiers are strings. Timestamps are epoch milliseconds. These are domain records, not a storage engine. The ACP transport is a port on `MountedSession`, so a later steward can mount the same runtime without owning these rows.

### Feed items

Operational items and briefing items share one list. They do not share one urgency.

```ts
type FeedKind =
  | "needs_you"      // permission, failed turn, stalled delivery
  | "result"         // a session or trigger finished with something usable
  | "watch"          // a file, page, or command changed
  | "brief"          // a written card from the feed brief (P2)
  | "idea";          // a proposal that has not started (P2)

type FeedItem = {
  id: string;
  kind: FeedKind;
  title: string;
  body: string;                 // short enough to speak
  why: string | null;           // "why this", optional
  createdAt: number;
  // Ordering hint. Unseen needs_you outranks a brief. Not a score model.
  rank: "blocking" | "speak" | "quiet";
  state: "unread" | "seen" | "dismissed" | "acted";
  // What acting does. Discuss opens or resumes the linked session.
  actions: Array<"open_session" | "allow" | "deny" | "start" | "dismiss">;
  source:
    | { type: "session"; sessionId: string }
    | { type: "trigger"; triggerId: string; runId: string }
    | { type: "brief"; briefRevision: number };
  dedupeKey: string;            // same key updates the row instead of stacking
  speak: boolean;               // voice may surface it; briefs default false
};
```

`needs_you` and failed `result` have `rank: "blocking"` and `speak: true`. A watch whose output hash matches the previous run produces no row (Hermes monitor). Dismiss and "less of this" are stored as taste notes for briefs and ideas only. Marking a row seen is not a taste signal (Muse).

### Triggers

```ts
type TriggerKind =
  | "cron"              // 5-field, user zone, or a parsed form: "every weekday at 9am"
  | "interval"          // "30m"
  | "once"              // "in 30m" or an instant
  | "session_finished"  // a mounted session reached idle, failed, or needs_you
  | "file_watch"        // paths the user named
  | "webhook";          // loopback or a signed inbound URL

type Trigger = {
  id: string;
  name: string;
  enabled: boolean;
  mode: "observe" | "auto";     // observe emits a feed row and does not run the action
  kind: TriggerKind;
  schedule: string | null;      // cron | interval | once
  filter: {
    sessionId?: string;
    paths?: string[];
    webhookId?: string;
  };
  // The action is self-contained. It does not close over the live voice transcript.
  action:
    | { type: "feed_only"; prompt: string }
    | { type: "resume_session"; sessionId: string; prompt: string }
    | { type: "run_skill"; skillId: string; args: Record<string, unknown> };
  deliver: "feed" | "voice" | "feed_and_voice";
  suppressUnchanged: boolean;   // hash the output; skip when equal
  lastHash: string | null;
  nextRunAt: number | null;
  retainRuns: number;           // last N, Grok keeps 20, that is enough
  origin: "user" | "agent" | "skill_blueprint";
};
```

Agent-created triggers are born `observe`. Session-finished is the P0 trigger even if the others land in P1, because "tell me when it's done" is the voice product. File watch is a user-facing trigger, not an internal `fs.watch` on Orb's own state (that one stays an implementation detail, as in Grok).

### Skills

App and web skills are procedures with a frozen callable. The callable is not a browser-use transcript.

```ts
type SkillKind = "procedure" | "web" | "app";

type Skill = {
  id: string;                   // directory name, [a-z0-9][a-z0-9._-]*
  kind: SkillKind;
  name: string;
  description: string;          // index line, cap ~60–120 chars
  bodyPath: string;             // SKILL.md
  // Optional package files, Hermes layout.
  references: string[];
  scripts: string[];
  pinned: boolean;              // agent may not patch
  origin: "user" | "agent" | "mounted";
  mountedFrom: string | null;   // ~/.claude/skills/... when origin is mounted
  // Present for web and app.
  command: null | {
    site: string;               // "github" or the app's bundle id
    name: string;               // "search"
    access: "read" | "write";
    args: Array<{
      name: string;
      type: "string" | "int" | "bool";
      required: boolean;
      positional: boolean;
    }>;
    session: "ephemeral" | "persistent";
    bridge:
      | { type: "browser_profile"; profileId: string; domain: string }
      | { type: "electron_cdp"; bundleId: string; port: number | null };
    entry: string;              // path to the frozen function module
  };
};
```

Mounted skills are read-only views. A patch copies the skill into Orb's own skill dir and flips `origin` to `user` or `agent`. Steady-state `run_skill` executes `entry` or follows `SKILL.md` inside the target ACP session. It does not call a model to rediscover the page. Web bridge reuses the signed-in browser profile and does not store cookies (OpenCLI). `electron_cdp` is the P2 shape; Phase 1 can omit it from the union until an attach exists.

### Mounted agents and sessions

```ts
type AgentMount = {
  id: string;
  displayName: string;          // "Codex", "Claude Code", from the user or the binary
  command: string[];            // ACP launch, e.g. ["codex-acp"]
  cwdDefault: string | null;
  // Negotiated at initialize. Missing key means unsupported.
  capabilities: Record<string, boolean>;
  // Where this mount's own skills and MCP configs were discovered.
  configRoots: string[];        // ~/.codex, ~/.claude, ...
};

type SessionStatus =
  | { type: "initializing"; stage: "runtime" | "acp" | "resuming"; detail: string | null }
  | { type: "running"; phase: "working" | "finalizing" }
  | { type: "needs_you"; reason: "permission" | "question" }
  | { type: "idle" }
  | { type: "failed"; message: string };

type MountedSession = {
  id: string;
  agentId: string;
  acpSessionId: string;         // the id the agent process uses
  title: string;
  status: SessionStatus;
  cwd: string;
  worktree: { branch: string; path: string } | null;
  parentSessionId: string | null;   // Lody openedBy; one level is enough for P1
  projectKey: string | null;        // repo or folder, for the Project lens
  lastActivityAt: number;
  lastReadAt: number | null;
  snoozedUntil: number | null;
  settledAt: number | null;
  pinned: boolean;
  // Routing. Follow-ups on this thread go here until the user stops it.
  ownsThread: boolean;
};
```

Status lens is derived, as in Lody: permission is Focus; `snoozedUntil` in the future is Later; explicit settle or 7 days quiet is Settled; everything else live is Focus. No sweeper writes those tiers.

The voice runtime holds a pointer to the focused session and a map of running session ids. It does not keep a second transcript. Recall, if added, searches the ACP transcripts and demotes trigger runs.

### Memory

```ts
type MemoryEntry = {
  id: string;
  target: "environment" | "user";   // MEMORY.md vs USER.md
  text: string;                     // one fact, no procedure
  updatedAt: number;
};

type Memory = {
  environment: MemoryEntry[];       // hard cap, on the order of 2_000 chars total
  user: MemoryEntry[];              // hard cap, on the order of 1_400 chars total
  // How the voice prompt sees it. Prefer "reload on next utterance"
  // over Hermes' frozen-for-prefix-cache snapshot. A voice user expects
  // the next sentence to know what they just said.
  revision: number;
};
```

Procedures, tool recipes, and "how we call GitHub" go to `Skill`, never to `Memory`. Session history stays on `MountedSession` via the ACP process. Trigger fire history stays on `Trigger.retainRuns`. Feed taste ("less of this topic") is a small list of notes attached to the feed brief, not mixed into `user` memory.

---

## Recommendation for Orb

Build the P0 loop first: one voice, many ACP sessions, ownership routing, a session list that shows who is blocked, and a feed that speaks only when a person must act or a result is ready. Take the attention rule from dsh, the session list from Lody, the silence-and-barge-in outcomes from Grok 1.7, and leave every one of those products' extra agents behind.

Add triggers and skills in P1 as records the user can see and pause, with `observe` as the default for anything Orb invented. Freeze web skills the way OpenCLI freezes adapters. Mount the skill directories the user already has. Keep memory short, factual, and separate from procedures.

Use Muse for the feed's manners (why this card, discuss, dismiss, do not learn from a mere read) and for the split between a quiet briefing and an operational alert. Do not use Muse's cloud computer, and do not let the briefing drown the alerts.
