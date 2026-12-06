# Product

Orb is one voice interface for the coding agents already installed on your Mac.

## Who it is for

Developers on Apple silicon Macs who already use local coding agents (Cursor, Claude Code, Codex, Antigravity, OpenCode, Kimi, Qwen) and want to start, steer, and review parallel agent sessions by voice without juggling terminal tabs or repeating configuration.

## Core loop

1. **Talk or type to Orb.** Open the microphone (click the Orb, press `Alt+Space`, or use the menu bar item) or type in the composer.
2. **Orb delegates to a mounted agent.** Orb chooses an enabled ACP agent (or the session already owning the thread), opens or resumes a session, and acknowledges in one sentence.
3. **Keep talking while agents work.** Each active session appears as a moon orbiting the Orb and as a row under its agent in the sidebar. You can barge in on Orb at any time; barge-in stops speech, never the coding session.
4. **Act on what needs you.** Permission requests, finished sessions, failures, and watch changes land in the feed. Click a card or moon to inspect the session timeline, diffs, and plan, or answer a permission request aloud or in the card.
5. **Save procedures and watches.** Ask Orb to learn a website or app as a reusable skill, or set up a trigger to watch a schedule, session event, URL, or folder.

## How Orb differs from persona bots

Orb is not a standalone chat persona with its own cloud VM, isolated tool catalog, or team of sub-personas that message each other.

- **Mounted hands, not a replacement coder.** Orb routes and speaks; your installed coding agents read files, edit code, and run tests over ACP.
- **Borrowed configuration, not a duplicate setup.** Orb mounts your existing skill directories and imports redacted MCP server definitions and rules from your other agents.
- **Single operational identity.** One voice, one conversation stream, and one session list grouped by the real agents on your machine.

## Proactivity levels

Configured in onboarding and **Settings › Proactivity** (`application.Proactivity`):

| Level | Value | Behavior |
| --- | --- | --- |
| Quiet | `quiet` | Feed only. Orb never speaks unprompted. |
| Balanced (default) | `balanced` | Orb speaks urgent items (permissions, failures) and finished sessions when idle and the user is not talking. |
| Eager | `eager` | Orb also speaks suggestions aloud and can propose or set up triggers on its own. |

Quiet hours (`Settings.QuietFrom` and `Settings.QuietUntil`, local time such as `22:00` to `08:00`) suppress unprompted speech even in `balanced` or `eager` mode.

## Feed item kinds and attention policy

Orb's attention rule: confirm once when work starts, stay quiet while the agent works, and speak again only for a result, a decision, or a failure.

| Kind | Value | What it represents | Speaks unprompted? |
| --- | --- | --- | --- |
| Needs you | `needs-you` | A mounted agent is blocked on a permission request or question, or a task needs a decision | Yes (`Urgent: true`) in Balanced/Eager |
| Session done | `session-done` | A mounted agent finished a turn (or failed) | Yes when idle in Balanced/Eager |
| Watch | `watch` | A watched URL or path changed (unchanged fingerprints are suppressed) | Only if marked urgent or requested |
| Brief | `brief` | A digest card (morning brief, end-of-day summary) | Feed only by default |
| Suggestion | `suggestion` | Orb proposes a trigger or follow-up action | Feed in Balanced; may speak in Eager |
| Learned | `learned` | Orb finished learning a skill or borrowed configuration | Feed only |

Resolved or dismissed items leave the feed. A healthy, quiet system takes no extra space: an empty feed shows a single empty note.

## Self-configured triggers

Triggers (`domain.Trigger`) automate recurring checks and reactions:

- `schedule` — five-field local-time cron expression (for example, `0 9 * * 1-5`).
- `session` — fires when a mounted session reaches `finished`, `waiting`, or `failed`.
- `watch-url` — polls a URL and fires only when its content fingerprint changes.
- `watch-path` — checks files under a path and fires only when the tree fingerprint changes.

**Safe-by-default rule:** Triggers that Orb creates itself (`ByOrb: true`) start **disabled** (`Enabled: false`) and surface as a feed suggestion. They do not run until the user accepts the suggestion or turns the trigger on in **Triggers**.

## Permissions policy

Mounted agents ask before sensitive actions over ACP `session/request_permission`.

Configured in **Settings › Permissions** (`application.ApprovalPolicy`):

| Policy | Value | Behavior |
| --- | --- | --- |
| Ask always | `ask` | Every permission request pauses the session (`SessionWaiting`), opens a `needs-you` feed item, and shows a raised permission panel in the session timeline. |
| Allow reads | `allow-reads` | Read-only ACP tool kinds (`read`, `search`, `fetch`, `think`) are approved automatically; writes, deletes, and commands ask the user. |

Safety rules:

- One open permission question per session at a time; additional requests queue.
- Waiting permission outranks working status in the sidebar and on the session's moon.
- Default outcome on timeout or barge-in is `reject_once` (or `cancelled` if no reject option exists) — never `allow_always` or `reject_always`.
- `"Always"` (`allow_always`) is never suggested as the default action.

## Out of Phase 1

The following are explicitly out of scope for Phase 1:

- Cloud steward, cross-device sync, and team workspaces (Phase 2).
- Remote Linux desktops / VNC computer-use VMs.
- Multi-persona agent rosters or agents messaging each other.
- Messaging gateways (Slack, WhatsApp, Discord, Feishu, email) and purchasing on the user's behalf.
- Meeting recording.
- Autonomous background skill rewriters that run unprompted on every turn.
- Intel macOS, Windows, and Linux builds.
