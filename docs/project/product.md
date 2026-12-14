# Product

Orb is one voice interface for the coding agents already installed on your Mac.

## Who it is for

Developers on Apple silicon Macs who already use local coding agents (Cursor, Claude Code, Codex, Antigravity, OpenCode, Kimi, Qwen) and want to start, steer, and review parallel agent work by voice without juggling terminal tabs, losing cross-agent context, or repeating configuration.

## Core loop

1. **Talk or type to Orb.** Open the microphone (click the Orb, press `Alt+Space`, or use the menu bar item) or type in the composer. The resident daemon (`apps/orbd`) stays alive even when desktop windows close. A packaged update does not cut that process off while a voice session or a task is still running; the new app keeps using it and switches over once the work is finished. A development build never replaces a running daemon. The home stage shows one or two short sentences. A longer answer is that short reply on the stage, and the full text is a Feed post ([ADR 019](../decisions/019-voice-rest-and-stage-length.md)).
2. **Orb attributes intent and delegates.** Orb's Main Agent (`packages/core/agent`) chooses an enabled mounted agent over `BackendPort` (`ACP`, `A2A`, or native adapter), opens or resumes a session, and acknowledges once in one sentence. Under the **Goal-first** model, only Orb's superagent opens goals ([ADR 010](../decisions/010-superagent-owned-goals.md)): it attaches each request to an existing active `Goal` that serves the same outcome, opens a new one, or merges duplicates, then splits the work into branch tasks and dispatches each to a mounted agent. Short one-off Q&A turns do not create a Goal. The user never picks, prompts or mentions a sub-agent.
   The user can tell Orb which model to use for a branch. Orb selects it from the mounted agent's available models and keeps that selection on the branch's session. [ADR 030](../decisions/030-worker-model-selection.md)
3. **Keep talking while Orb works.** Each goal appears as a moon beside the Orb and in the **Goals** section (`/goals`, ⌘3), with its branch tasks on its page (`apps/desktop/ui/pages/home/home.go`, `ui/pages/feed`). The **Feed** (`/feed`, ⌘2), a section of its own, gathers the posts Orb wrote for reading, answering and replying to Orb. You can barge in on Orb at any time: barge-in stops speech, never background tasks or coding sessions.
4. **Act on what needs you — in the Feed.** Every decision (a permission, a failure to handle, Orb's offers) is a Feed post you answer in one tap; Home only pushes the message. Finished work, external waits, and discoveries land in the Feed too ([ADR 012](../decisions/012-proactive-offers-feed-approvals-plugins.md)).
5. **Recall, extend, and automate.** Ask Orb about past Orb-driven work using **orb-only** on-demand evidence recall (planned M2). What Orb remembers has no page: ask Orb what it knows, correct it, or tell it to forget. Extend Orb under **Plugins** (`/plugins`, ⌘4): skills it learned or took over, and connectors (MCP servers). Configure triggers to watch a schedule, session event, URL, or path.

## Voice protection

Both options in **Settings › Voice protection** start off. They apply to the local cascade and native realtime conversations.

1. Turn off the conversation mic and choose **Record voiceprint**. Speak alone until five seconds of speech register. Cancel discards the sample. Repeat to add Voiceprint 1, Voiceprint 2 and more. Each successful recording enables **Only trusted voices** and trusts the new profile.
2. Turn the conversation mic back on. With the restriction on, only a matching voice can start a request or interrupt a reply. Each profile has its own trust switch and delete button. With no trusted profiles, voice input stays blocked until you trust a profile, record another or switch off the restriction.
3. Optionally enable **Require a wake phrase**. With the mic open, start each request with “Hey Orbit” or the Chinese phrase shown on Home in Simplified Chinese. Speak in one go or wait for the listening cue and speak within six seconds. Both phrases work in both interface languages. A wake phrase cannot bypass speaker verification. Turning off the mic or entering rest ends wake detection.

Matching adds a short delay and may miss brief commands or confuse similar voices. You can still type, interrupt manually or record a fresh sample. See [ADR 032](../decisions/032-local-voice-protection.md).

## Goal-first cognitive model

| Concept | Status | Role in Orb |
| --- | --- | --- |
| `Session` & `Task` | Shipped | Low-level execution units tracking mounted agent sessions (`packages/core/domain/session.go`) and asynchronous task delivery receipts (`packages/core/task`). |
| `Goal` | Shipped | **Primary user-facing unit (`goal-first`), opened and dispatched only by Orb's superagent.** Holds the user's requests Orb folded in (`Requests`), the branch tasks it split the work into (`Tasks`, which may branch again), `Trigger`s/watches, an isolated Git worktree branch, corrections, mute preference, and deliverables (`goal.xml` + `post.xml` surfaces). Its status derives from its branches (`domain.GoalStatusOf`). |
| `GoalTask` (branch) | Shipped | One piece of a goal the superagent assigned to a mounted agent: title, status (`queued`, `running`, `needs-you`, `waiting-external`, `done`, `failed`, `cancelled`), current activity, outcome, dependencies. The executing agent and session are Orb's bookkeeping and never shown to the user. |
| `Worktree` isolation & `waiting-external` | Shipped | Code-editing project sessions in Git repos automatically run in isolated worktrees (`<repo>/.orb/worktrees/<slug>-<shortid>` on `orb/<slug>-<shortid>`), while read-only inspections share the main checkout. `SessionWaitingExternal` separates CI/PR/deployment waits from user-blocking permissions. |
| `Idea` | Shipped | Controlled proposals surfaced by strictly read-only `Lookout` patrol as `PostIdea` cards with a `why` note and verified `EvidenceRef`. Viewing or dismissing never executes anything. |

## How Orb differs from persona bots

Orb is not a standalone chat persona with its own cloud VM, isolated tool catalog, or team of sub-personas that message each other.

- **Mounted hands, not a replacement coder.** Orb routes and speaks; your installed coding agents read files, edit code, and run tests over ACP (with automatic per-Goal Git worktree isolation planned for M1).
- **Inherited configuration, not a duplicate setup.** After first run Orb offers, in the Feed, to bring over each agent's skills, MCP servers and rules; on a yes it mounts the skill directories and imports redacted MCP definitions and rules (`borrow`). From then on they are Orb's own: nothing shows where they came from. The first start tells Orb to load the self-evolving skill, whose harness-learning submodule uses that offer. Later starts pin the skill by name and do not repeat its body ([ADR 020](../decisions/020-self-evolving-harness-skill.md)).
- **Single operational voice.** One voice, one conversation stream, and no multi-bot persona chatter. Even when multiple mounted agents leave distinct visual execution notes or cross-review comments on a Feed post (planned M2), Orb speaks as a single unified voice.

## Proactivity levels and attention policy

Configured in onboarding and **Settings › Proactivity** (`application.Proactivity`, shipped):

| Level | Value | Behavior |
| --- | --- | --- |
| Quiet | `quiet` | Feed only. Orb never speaks unprompted. |
| Balanced (default) | `balanced` | Orb speaks urgent items (permissions, failures) and finished deliverables when idle and the user is not talking. |
| Eager | `eager` | Orb also speaks suggestions aloud and can propose or draft triggers on its own. |

Quiet hours (`Settings.QuietFrom` and `Settings.QuietUntil`, local time such as `22:00` to `08:00`) suppress unprompted speech even in `balanced` or `eager` mode.

Orb can rest when an exchange is finished: it stops listening and speaking. It wakes when a reminder, timer, or unheard trigger result needs it to talk, unless proactivity is Quiet or quiet hours are in effect. `rest` and `wake` are voice tools, so Orb can do this itself ([ADR 019](../decisions/019-voice-rest-and-stage-length.md)).

Orb's attention rule: confirm once when work starts, stay quiet while the mounted agent works, and speak again only for a result, a decision, or a failure. Unresolved items in the current shipped `domain.FeedItem` model:

| Kind | Value | What it represents | Speaks unprompted? |
| --- | --- | --- | --- |
| Needs you | `needs-you` | A mounted agent is blocked on a permission request or question, or a task needs a decision | Yes (`Urgent: true`) in Balanced/Eager |
| Session done | `session-done` | A mounted agent finished a turn (or failed) | Yes when idle in Balanced/Eager |
| Watch | `watch` | A watched URL or path changed (unchanged fingerprints are suppressed) | Only if marked urgent or requested |
| Brief | `brief` | A digest card (morning brief, end-of-day summary) | Feed only by default |
| Suggestion | `suggestion` | Orb proposes a trigger, follow-up action, or `Idea` | Feed in Balanced; may speak in Eager |
| Learned | `learned` | Orb finished learning a skill or borrowed configuration | Feed only |

Planned attention refinements (M1–M2):

- **Deterministic `FeedRank` (M2):** Separates attention into `blocking` (may interrupt/speak urgently), `speak` (delivered aloud when idle and unmuted), and `quiet` (external waits, routine briefs, read-only patrol ideas — Feed only).
- **Explicit silence gating (`staySilentPlan`, M1) and Goal muting (M2):** Muted Goals (`Goal.Muted`) suppress proactive speech without stopping background work, and users can steer frequency conversationally (e.g., asking Orb to report a category less often).

## Proactive visual delivery

Orb can choose a useful format without an explicit visualization request. Comparisons can use tables, measured trends can use charts, workflows can use diagrams, and adjustable scenarios can use interactive HTML on a Goal or Post. Simple answers stay conversational. Workers can extend the current view as results change. Long spoken answers keep their full text in the Feed even if a supplementary visual fails.

## Editorial Feed and bounded Agent Comments (planned M2)

Currently (`apps/desktop/ui/pages/home/home.go`), resolved/dismissed `FeedItem`s leave the `340px` right-hand list and an empty feed shows one quiet note. Under the settled M2 architecture ([ADR 009](../decisions/009-microfrontend-surfaces-and-goals.md)), the Feed upgrades into a dedicated wide-screen **Editorial Feed** alongside a lightweight Home preview:

- **Physical separation of blockers and posts:** A compact top `Action Dock` (hidden when clear) holds urgent permission approvals and failure alerts. Below it, related updates for a `Goal` or `TopicKey` merge into evolving **Posts** rather than flooding the screen with per-turn notifications.
- **Two layouts:** Default **Intelligence Stream** (wide post list + persistent Master-Detail Post & Comments pane, filterable by All, Needs You, Goal Deliverables, and Watch & Briefs) plus an optional **2-column Gallery** view for visual deliverables, research summaries, and briefs. The Home voice stage keeps only the `Action Dock` and top 3 high-priority post previews.
- **Anatomy of a Post:** 3-second scannable header (Goal badge, kind, timestamp, one-line `headline`), `why` context, three key takeaways, inline `<ask>` decision controls, clickable `EvidenceRef` pills linking to exact local session trails, and strictly real artifact anchors (diff ratio bars, test/latency charts, real screenshots, comparison tables). **Orb never generates decorative AI illustrations for technical posts**; posts without visual artifacts use clean text-and-metric typography.
- **Bounded Agent Comments (`depth=1`):** Each Post supports a structured comment thread limited to four high-signal entry types:
  1. **Execution Notes:** Branches of the Goal append concrete diff or test evidence, shown as Orb's notes under the branch's name.
  2. **Read-Only Cross-Review:** Another mounted agent inspects the deliverable with strictly read-only permissions and reports only verifiable incremental issues (or remains silent / leaves a compact clean badge).
  3. **External Signal Follow-up:** CI results or watch changes append to the existing Post and bump it rather than spawning duplicate cards.
  4. **Human Reply = Steer:** Replying in the thread goes to Orb's superagent with the Goal's context; Orb decides which branches to continue or add and posts the new result back into the thread. `@mentions` do not route.
- **Hard depth bound & cost control:** Agent-to-agent auto-replies are disabled (**`depth=1` cap**). Agent A commenting never automatically invokes Agent B; only an explicit user click or human reply triggers the next action. By default, branches leave execution notes while cross-review is user-triggered (the user asks for it in a comment or by voice; Orb picks the reviewer), with an optional toggle for one bounded read-only review on major code delivery or PR-ready milestones.
- **Non-addictive controls:** Posts support pinning/saving, "show less like this", and Goal muting. Passive opens/reads are never treated as engagement signals, and there are no like counters.

## Orb-only recall and memory

- **Shipped memory (`packages/core/memory`):** Two Markdown scopes per selectable library — `USER.md` (user directives and preferences) and `MEMORY.md` (remembered facts, `injectionLimit = 2000`).
- **Orb-only on-demand recall (`packages/core/contextindex`, `apps/orbd/infrastructure/store/contextindex.go`):** Queries SQLite FTS5 (`unicode61` plus Go-generated overlapping CJK bigrams) inside `orb.db` across turns, session entries, tool calls, diffs, Goals, and Feed posts/comments.
  - **Strict `orb-only` boundary:** Recall indexes and searches *only* sessions, Goals, and Feed trails initiated or resumed through Orb, returning verifiable `EvidenceRef` pointers or explicit miss results (`"No matching local Orb record was found. Do not invent history."`).
- **Tool-less consolidation (`packages/core/memory/consolidate.go`):** Idle `Consolidator` passes `Tools: nil`, compacts only `MEMORY.md` (leaving `USER.md` untouched), and keeps the prior generation on disk for atomic `UndoStore` rollback.

## Self-configured triggers and Lookout patrol

Triggers (`domain.Trigger`, shipped) automate recurring checks and reactions:

- `schedule` — five-field local-time cron expression (for example, `0 9 * * 1-5`).
- `session` — fires when a mounted session reaches `finished`, `waiting`, or `failed`.
- `watch-url` — polls a URL and fires only when its SHA-256 content fingerprint changes.
- `watch-path` — checks files under a path and fires only when the tree fingerprint changes.
- `monitor-screen`, `monitor-audio`, `reminder` — screen/audio condition monitors and one-shot RFC 3339 reminders in `domain.TriggerKind` and `packages/core/proactive`.

**Safe-by-default rule:** Triggers that Orb creates itself (`ByOrb: true`) start **disabled** (`Enabled: false`) and surface as a feed suggestion. They do not run until the user accepts the suggestion or turns the trigger on in **Triggers**.

**Read-only Lookout patrol (`packages/core/proactive/lookout.go`):** A strictly read-only `Lookout` runner + `DaemonLookoutSource` (no write tools, no mutating shell commands, no `spawn_thinking`) periodically inspects Goals, task states, and triggers, surfacing `PostIdea` cards with a `why` explanation and verified `EvidenceRef`.

## Permissions policy

Mounted agents ask before sensitive actions over ACP `session/request_permission`.

Configured in **Settings › Permissions** (`application.ApprovalPolicy`, shipped):

| Policy | Value | Behavior |
| --- | --- | --- |
| Ask always | `ask` | Every permission request pauses the session (`SessionWaiting`), opens a `needs-you` feed item, and shows a raised permission panel in the session timeline. |
| Allow reads | `allow-reads` | Read-only ACP tool kinds (`read`, `search`, `fetch`, `think`) are approved automatically; writes, deletes, and commands ask the user. |

Safety rules:

- One open permission question per session at a time; additional requests queue.
- Waiting permission outranks working status in the Goals list and on the Goal moon.
- Default outcome on timeout or barge-in is `reject_once` (or `cancelled` if no reject option exists) — never `allow_always` or `reject_always`.
- `"Always"` (`allow_always`) is never suggested as the default action.
- **Planned M1 ceiling & TTL:** Permission ceilings ensure background policies can only tighten (never relax) `ApprovalPolicy`, and temporary grants (`allow_once`) bind to a single Task lifetime.

## Scope boundaries

- **Phase 2 (planned after M3):** Cloud steward, cross-device / mobile companion access over secure `orbd` tunnels, and team workspaces.
- **Explicitly out of scope:**
  - Remote Linux desktops / noVNC computer-use VMs.
  - Multi-persona agent rosters (`SOUL.md` personas) or agents messaging each other autonomously.
  - Messaging gateways (Slack, WhatsApp, Discord, Feishu, email) and purchasing on the user's behalf.
  - Meeting recording.
  - Autonomous background skill rewriters that run unprompted on every turn.
  - Decorative AI-generated illustrations on technical Feed posts.
  - Mounting external Obelisk databases or scanning external coding agents' private log directories.
  - Intel macOS, Windows, and Linux builds.
