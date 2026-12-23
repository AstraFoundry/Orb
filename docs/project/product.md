# Product

Orb is one voice interface for the coding agents already installed on your Mac.

## Who it is for

Developers on Apple silicon Macs who already use local coding agents (Cursor, Claude Code, Codex, Antigravity, OpenCode, Kimi, Qwen) and want to start, steer, and review parallel agent work by voice without juggling terminal tabs, losing cross-agent context, or repeating configuration.

## Core loop

1. **Talk or type to Orb.** Open the microphone (click the Orb, press `Alt+Space`, or use the menu bar item) or type in the composer. The resident daemon (`apps/orbd`) stays alive even when desktop windows close. A packaged update does not cut that process off while a voice session or a task is still running; the new app keeps using it and switches over once the work is finished. A development build never replaces a running daemon. The home stage shows one or two short sentences. A longer answer is that short reply on the stage, and the full text is a Feed post ([ADR 019](../decisions/019-voice-rest-and-stage-length.md)).
2. **Orb attributes intent and delegates.** Orb's Main Agent (`packages/core/agent`) chooses an enabled mounted agent over `BackendPort` (`ACP`, `A2A`, or native adapter), opens or resumes a session, and acknowledges once in one sentence. Under the **Goal-first** model, only Orb's superagent opens goals ([ADR 010](../decisions/010-superagent-owned-goals.md)): it attaches each request to an existing active `Goal` that serves the same outcome, opens a new one, or merges duplicates, then splits the work into branch tasks and dispatches each to a mounted agent. Short one-off Q&A turns do not create a Goal. The user never picks, prompts or mentions a sub-agent.
   The user can tell Orb which model to use for a branch. Orb selects it from the mounted agent's available models and keeps that selection on the branch's session. [ADR 030](../decisions/030-worker-model-selection.md)
3. **Follow current work.** Open Goals with ⌘3. Select a project or outcome to see the latest board. Interrupting speech leaves the work running.
4. **Answer in context.** Home points to pending decisions and preserves long answers. Open Feed with ⌘2 for independent illustrated reading. See [ADR 033](../decisions/033-goal-boards-and-editorial-reader.md).
5. **Recall, extend, and automate.** Ask Orb about past Orb-driven work using **orb-only** on-demand evidence recall (planned M2). What Orb remembers has no page: ask Orb what it knows, correct it, or tell it to forget. Extend Orb under **Plugins** (`/plugins`, ⌘4): skills it learned or took over, and connectors (MCP servers). Configure triggers to watch a schedule, session event, URL, or path.

## Voice protection

**Where does Orb filter microphone input?** · [Data flow · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    M["Echo-cancelled microphone"] -->|capture| G["Desktop voice guard"]
    P["Local profiles and switches"] -->|filter settings| G
    G -->|Blocked| D["Discard locally"]
    G -->|Admitted| C["orbclient audio stream"]
    C -->|PCM frames| R["Daemon realtime session"]
    T["Typed request"] -->|No microphone| R
```

The desktop filters audio before sending it. A typed request bypasses the microphone entirely.

[`Start`](../../apps/desktop/bootstrap/core.go#L194) · [`voiceguard/filter.go`](../../apps/desktop/infrastructure/voiceguard/filter.go)

Only admitted microphone input reaches the [voice pipeline](architecture.md#realtime-voice-policy-and-turn-arbitration). A capture grant and a request to start listening are separate decisions.

Both options in **Settings › Voice protection** start off. They apply to the local cascade and native realtime conversations.

1. Turn off the conversation mic and choose **Record voiceprint**. Speak alone until five seconds of speech register. Cancel discards the sample. Repeat to add Voiceprint 1, Voiceprint 2 and more. Each successful recording enables **Only trusted voices** and trusts the new profile.
2. Turn the conversation mic back on. With the restriction on, only a matching voice can start a request or interrupt a reply. Each profile has its own trust switch and delete button. With no trusted profiles, voice input stays blocked until you trust a profile, record another or switch off the restriction.
3. Optionally enable **Require a wake phrase**. With the mic open, start each request with “Hey Orbit” or the Chinese phrase shown on Home in Simplified Chinese. Speak in one go or wait for the listening cue and speak within six seconds. Both phrases work in both interface languages. A wake phrase cannot bypass speaker verification. Turning off the mic or entering rest ends wake detection.

Matching adds a short delay and may miss brief commands or confuse similar voices. You can still type, interrupt manually or record a fresh sample. See [ADR 032](../decisions/032-local-voice-protection.md).

## Goal-first cognitive model

| Concept | Status | Role in Orb |
| --- | --- | --- |
| `Session` & `Task` | Shipped | Low-level execution units tracking mounted agent sessions (`packages/core/domain/session.go`) and asynchronous task delivery receipts (`packages/core/task`). |
| `Goal` | Shipped | A stable outcome opened by the superagent. Its board combines user-owned plan fields with current execution, evidence, requests, watches and discussions. |
| `GoalTask` (branch) | Shipped | One piece of a goal the superagent assigned to a mounted agent: title, status (`queued`, `running`, `needs-you`, `waiting-external`, `done`, `failed`, `cancelled`), current activity, outcome, dependencies. Branch details identify the executor and session. |
| `Worktree` isolation & `waiting-external` | Shipped | Code-editing project sessions in Git repos automatically run in isolated worktrees (`<repo>/.orb/worktrees/<slug>-<shortid>` on `orb/<slug>-<shortid>`), while read-only inspections share the main checkout. `SessionWaitingExternal` separates CI/PR/deployment waits from user-blocking permissions. |
| `Idea` | Shipped | A supported Lookout observation belongs to the owning Goal. Viewing it does not authorize work. |

## How Orb differs from persona bots

Orb is not a standalone chat persona with its own cloud VM, isolated tool catalog, or team of sub-personas that message each other.

- **Mounted hands, not a replacement coder.** Orb routes and speaks; your installed coding agents read files, edit code, and run tests over ACP (with automatic per-Goal Git worktree isolation planned for M1).
- **Inherited configuration, not a duplicate setup.** After first run Orb offers, on Home, to bring over each agent's skills, MCP servers and rules; on a yes it mounts the skill directories and imports redacted MCP definitions and rules (`borrow`). From then on they are Orb's own: nothing shows where they came from. The first start tells Orb to load the self-evolving skill, whose harness-learning submodule uses that offer. Later starts pin the skill by name and do not repeat its body ([ADR 020](../decisions/020-self-evolving-harness-skill.md)).
- **Single operational voice.** One voice, one conversation stream, and no multi-bot persona chatter. Even when multiple mounted agents leave distinct visual execution notes or cross-review comments on a Feed post (planned M2), Orb speaks as a single unified voice.

## Proactivity levels and attention policy

Configured in onboarding and **Settings › Proactivity** (`application.Proactivity`, shipped):

| Level | Value | Behavior |
| --- | --- | --- |
| Quiet | `quiet` | Silent updates. Orb never speaks unprompted. |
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
| Brief | `brief` | A digest card (morning brief, end-of-day summary) | Quiet by default |
| Suggestion | `suggestion` | Orb proposes a trigger, follow-up action, or `Idea` | Silent in Balanced, may speak in Eager |
| Learned | `learned` | Orb finished learning a skill or borrowed configuration | Home |

Planned attention refinements (M1–M2):

- **Deterministic `FeedRank` (M2):** Separates attention into `blocking` (may interrupt/speak urgently), `speak` (delivered aloud when idle and unmuted), and `quiet` (external waits, routine briefs, read-only patrol ideas — Feed only).
- **Explicit silence gating (`staySilentPlan`, M1) and Goal muting (M2):** Muted Goals (`Goal.Muted`) suppress proactive speech without stopping background work, and users can steer frequency conversationally (e.g., asking Orb to report a category less often).

### Returning to a goal

The [background worker](../../apps/orbd/internal/runtime/briefing.go) prepares evidence before the [voice runtime](../../packages/core/realtime/return.go) decides whether to take the first turn.

**What lets Orb speak first on return?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    T["Latest task finishes while listening is off"] -->|Check goal and receipt| G{"New eligible fact?"}
    G -->|No| S["Stay silent"]
    G -->|Balanced| B["Select a line locally"]
    G -->|Eager| E["Tool-free model selection"]
    E -->|Decline| S
    E -->|Selected fact| R["Hold one update in memory"]
    B -->|Selected fact| R
    R -->|Optional Eager offer| P["Post goal comment"]
    R -->|Explicit return| A{"Still eligible?"}
    A -->|No| S
    A -->|Yes| W["Listen first for 650 ms"]
    W -->|User input or other notice| S
    W -->|Still eligible| V["Offer once with original receipt"]
```

Preparation needs a recent result from the focused goal. The one-shot invitation can expire or yield to the caller without losing the goal comment.

[`prepareReturn`](../../apps/orbd/internal/runtime/briefing.go#L161) · [`tryOpening`](../../packages/core/realtime/return.go#L41)

The proposal and the spoken update have separate lifetimes. Opening the full receipt cancels the pending opening. See [the regression checks](../quality/testing.md#returning-to-a-goal).

When work finishes while listening is off, Orb can prepare a short update in the background. It uses the latest explicit voice, typed or desktop task linked to a single goal. It compares the two most recent receipts and skips matching lines. A newly worded report of no change may still appear. A new conversation turn clears the previous focus. Orb does not inspect the foreground app for this feature.

- **Balanced** takes one short line from the result locally. **Eager** can send the goal title and up to six candidate lines to the configured model for one tool-free selection. The model can decline or select an existing question from the receipt. Orb posts a proposed next step to the goal discussion, where it remains available even without voice. A suggestion does not authorize a new job.
- An explicit listening gesture after at least five minutes can offer one update from the last 24 hours. The gap starts from the latest turn, request, listening stop or explicit activation. This opening cannot wake the microphone by itself. Onboarding, startup, reconnects and scheduled wakes do not request one.
- Quiet mode, quiet hours, muted or archived goals, a changed working context, shared work, a higher-priority notice or an already delivered result suppress the opening. Fetching the full receipt also dismisses it. Orb leaves at least 650 ms after capture starts for the user to speak. Speaking, typing or interrupting takes priority and cancels this opportunity.
- The opening is held in daemon memory and expires on restart. It uses the original task's notification lease and playback receipts. The goal's result and any posted suggestion remain available. Existing reminder and trigger behavior is unchanged.

These timings are provisional Orb defaults. See the [design evidence](../research/muse-return-briefing.md) and [regression checks](../quality/testing.md#returning-to-a-goal).

## Goals and current work

Goals open on a current board. Projects, user goals, ongoing tracking and completed work offer alternate ways to find the same outcome. A child outcome has its own success criterion. Dependencies between execution steps do not create child outcomes. Edit titles, criteria and next steps directly. Branch state drives task movement through Backlog, In progress, Waiting and Done. Manual cards require a note to finish. Pausing holds further admissions and owned checks while running tasks settle.

Compare a prior revision or restore its editable fields. Expand results for complete redacted text. Both the reader and agents can start a discussion or reply on the board or a specific card. Setting the next step requires a separate confirmation. Grant permission only through the decision controls. Home keeps one-off answers, unowned choices and earlier deliveries.

## Editorial Feed

**Which source changes can become stories?** · [Runtime · ADR 034](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    S["Opted-in reading source"] -->|fetch and redact| C{"Eligible change?"}
    C -->|Yes| R["Tool-free research"]
    R -->|candidate| V{"Checks pass?"}
    V -->|Yes| P["Publish or update story"]
    V -->|No| N["No new story"]
    C -->|No| N
    P -->|load story| A["Recheck access on read"]
    A -->|Allowed| F["For You or Latest"]
    F -->|Signed votes| L["Preference and ranking signals"]
    L -.->|For You| F
```

Research checks both the source digest and active selection rules. A change of focus can bring back previously skipped evidence. Votes affect personalized ranking while Latest stays chronological.

[`check`](../../apps/orbd/infrastructure/surface/research.go#L128) · [`Rank`](../../packages/core/editorial/reader.go#L185)

Publication checks cover consent, a verbatim quote, a stable subject and image renditions. A watch used for work does not grant reading access. The [editorial reader](../decisions/033-goal-boards-and-editorial-reader.md) keeps its own feedback and source history.

Choose allowed public HTTPS pages in reading preferences. Orb sends readable source text, recent story excerpts, active instructions, interests, muted topics and feedback summaries to the configured model. Interests are optional. Pausing stops new research. Removing a URL revokes its stories. Ordinary tasks, private Goal logs and raw conversations are excluded from discovery.

For You ranks by relevance, feedback and freshness. Latest stays chronological. Discussions returns to participating threads. Saved is independent of votes. Every visible item has an image, author, headline and summary before opening. Open the article to inspect evidence, interpretation, uncertainty and the cited source. New arrivals wait above the current reading position.

Choose **Edit** to return to Home with an editable request. Complete it by typing or ask by voice. Review the proposal and choose **Apply to Feed** to save it. The next due run reads the approved instructions. Settings hold sources, delivery, recent feedback, prior versions and Markdown import and export. See [ADR 034](../decisions/034-feed-preferences.md).

Vote up or down, tap again to clear or undo a change. Optional reasons adjust future selection. A comment does not imply approval. Both people and agents can start or reply to threads. Use Delegate to Orb to request work. Urgent reading alerts are opt-in and subject to quiet hours and a frequency budget.

## Following up on an attempt

In a continuing Cascade session, a question can refer to a failed edit, a decision to leave a drawing alone, or an earlier successful result. Orb should explain the specific known constraint, distinguish uncertainty from rejection and avoid claiming an unseen result. A question alone never retries a command. Following a side conversation, a new request to continue uses the latest confirmed state. The short-lived task reference expires and does not survive a daemon restart.

## Orb-only recall and memory

Cascade can select earlier Orb records, read the selected library, or request a change based on an explicit current instruction. A search miss means no matching evidence was returned. Saved facts and historical messages cannot authorize actions. [Recall boundaries](../research/orb-memory-recall.md) describe what each source can establish.

- **Shipped memory (`packages/core/memory`):** Two Markdown scopes per selectable library — `USER.md` (user directives and preferences) and `MEMORY.md` (remembered facts, `injectionLimit = 2000`).
- **Orb-only on-demand recall (`packages/core/contextindex`, `apps/orbd/infrastructure/store/contextindex.go`):** Queries SQLite FTS5 (`unicode61` plus Go-generated overlapping CJK bigrams) inside `orb.db` across turns, session entries, tool calls, diffs, Goals, and Feed posts/comments.
  - **Strict `orb-only` boundary:** Recall indexes and searches *only* sessions, Goals, and Feed trails initiated or resumed through Orb, returning verifiable `EvidenceRef` pointers or explicit miss results (`"No matching local Orb record was found. Do not invent history."`).
- **Tool-less consolidation (`packages/core/memory/consolidate.go`):** Idle `Consolidator` passes `Tools: nil`, compacts only `MEMORY.md` (leaving `USER.md` untouched), and keeps the prior generation on disk for atomic `UndoStore` rollback.

## Self-configured triggers and Lookout patrol

**Which background paths can launch work?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    P["Orb proposes a trigger"] -->|create rule| D["Disabled rule"]
    D -->|User enables| R["Scheduler"]
    R -->|Schedule or event| T["Eligible run"]
    R -->|URL or path watch| F{"Changed?"}
    F -->|Yes| T
    F -->|No| S["Wait for next check"]
    T -->|Delegated work| M["Task manager"]
    T -->|Reminder| A["Attention policy"]
    M -->|Result| A
    L["Read-only Lookout"] -->|patrol findings| V["Verify references and cooldown"]
    V -->|Useful finding| G["Goal suggestion"]
```

Enabled rules can schedule work. Lookout validates evidence and publishes suggestions without running the suggested task.

[`proactive/scheduler.go`](../../packages/core/proactive/scheduler.go) · [`proactive/watch.go`](../../packages/core/proactive/watch.go) · [`RunOnce`](../../packages/core/proactive/lookout.go#L84)

Triggers (`domain.Trigger`, shipped) automate recurring checks and reactions:

- `schedule` — five-field local-time cron expression (for example, `0 9 * * 1-5`).
- `session` — fires when a mounted session reaches `finished`, `waiting`, or `failed`.
- `watch-url` — polls a URL and fires only when its SHA-256 content fingerprint changes.
- `watch-path` — checks files under a path and fires only when the tree fingerprint changes.
- `monitor-screen`, `monitor-audio`, `reminder` — screen/audio condition monitors and one-shot RFC 3339 reminders in `domain.TriggerKind` and `packages/core/proactive`.

**Safe-by-default rule:** Triggers that Orb creates itself (`ByOrb: true`) start **disabled** (`Enabled: false`) and surface as a proposal on Home. They do not run until the user accepts the suggestion or turns the trigger on in **Triggers**.

**Read-only Lookout patrol (`packages/core/proactive/lookout.go`):** A strictly read-only `Lookout` runner + `DaemonLookoutSource` (no write tools, no mutating shell commands, no `spawn_thinking`) periodically inspects Goals, task states, and triggers, surfacing `PostIdea` cards with a `why` explanation and verified `EvidenceRef`.

## Computer permissions on macOS

If a request needs disabled computer control or screen viewing, Orb asks the window to show **Settings › Computer use**. A missing Screen Recording permission also leads here. When a requested agent is known but unavailable, Orb can show the agent settings. These shortcuts depend on the app advertising the destination. Enable access yourself. When Orb offers to continue, say “continue” as the next turn within three minutes. You can also open **Settings › Computer use** in Orb.app. Choose **Set up** beside Screen Recording or Accessibility. Drag Orb from the guide into that list, or turn on its existing switch. Orb returns when macOS confirms access. Follow any macOS request to reopen Orb.

For screen viewing alone, grant **Screen Recording**. Accessibility allows control of other apps. Each permission is independent. New profiles default to **Always** during calls. Existing profiles keep their saved choice. Screen viewing still requires macOS permission and sharing active-window images with a model requires a separate opt-in for each control session.

Under **Computer use**, choose **Off**, **Text only** or **Text and images** for this session. Images require **Always** and a new choice each session. The shortcut starts in text mode. **More settings** contains screen viewing, speed and permission to scroll without asking. Screen viewing remains accessible without Accessibility. With this image grant, eligible Cascade models can receive a fresh foreground image for a matching spoken or typed request. An image-capable realtime voice model can receive changed foreground pictures during the call. Cascade uses individual images. Explicit questions about the entire display use a separate capture path.

You can interrupt a review by typing in Home or the control pill. The first nonblank edit withdraws the review and pauses earlier work. Clearing the draft cannot approve the old action. If Cascade cannot verify a new request while control is active, Orb ends control and frame sharing. It keeps completed desktop drawings. Press Escape twice to stop locally if the host cannot confirm the stop.

A side question, a read-only inspection or a sketch can interrupt one desktop task. To return within three minutes, refer to that task explicitly. A short answer to the side conversation cannot approve an earlier question. Orb rechecks the target window, preserves field-only limits and requests fresh approvals. It will not automatically retry input that may already have landed. [ADR 052](../decisions/052-live-continuity.md)

With computer control active, ask Cascade to open one named Mac application. Review its name and path in the bottom pill. Orb checks that the selected application came forward. A request about the desktop uses a fresh primary-display read. A request about Orb's own page uses the selected internal route, which can be hidden. [ADR 043](../decisions/043-computer-targets.md)

When opening a browser for a longer request or reviewing an eligible browser step, choose **Browse for this task** to cover routine navigation in that browser for this request, for up to three minutes. The option covers scrolling, opening a tab, focusing the address bar, a simple Safari site address, search terms taken from your request in a recognized field, submitting the verified search and following eligible HTTPS links. Ordinary form fields, ambiguous links, buttons such as **Star**, file captures and account changes still need individual review. Choosing the single action leaves later steps subject to the usual review. Neither choice changes your saved preferences.

If controls move before input, Orb can read the same window again and choose a fresh target within the turn's step limit. A second change can trigger another read. If an input may have gone through, Orb can check the same window without repeating it. Manual intervention, refusal or loss of the target stops input. [ADR 048](../decisions/048-desktop-task-approval.md)

While macOS System Settings is in front, Orb pauses background window sampling, including while waiting for approval. A turn can still request a fresh observation. If a network pane is outside the visible sidebar, Orb can use the corresponding View menu command with approval. Opening the pane does not change a network switch.

Ask Orb to change settings from Home, including screen mode, action speed, language, workspace, appearance and starter prompts. Review changes to voice protection or broader permissions and click **Save** to approve. The user grants system access in macOS.

### Desktop questions and freehand drawings

Ask what is on the desktop for a fresh read of the main display, including while Orb is in front. Ask about the current window to limit the read to that window. Orb reports when its own window has focus or the other app returns no usable controls. Asking why an earlier read failed does not request another read.

With screen viewing enabled and Screen Recording permission, ask Orb to circle a pictured object, a printed name or a window. For a pictured object, Orb sends a picture of the entire main display to the configured vision model, even if only one item is of interest. Keep sensitive material off that display. Orb checks that the region is still current before drawing. It can misunderstand the object or ask for clarification. A follow-up such as “circle it again” uses the conversation to identify the subject and takes a fresh view.

For an explicit text label or window name, Orb matches the label or unobscured window locally. A confirmed match gets a temporary red outline for up to ten seconds. Marking does not launch apps, change focus or send input. An objection alone starts no new search.

With **When asked** or **Always** selected, ask for a sketch such as “draw a heart.” Orb draws on a transparent layer across the primary display. This request needs no screen image, Accessibility access or active control session. With a streaming provider, lines appear as coordinates arrive. A colorful sketch can build up in layers as each shape arrives. A filled shape appears whole. Cascade can draw circles, squares, rectangles, lines, arcs, polylines and simple polygons with explicit dimensions. A filled polygon can have inward corners. Its edges cannot cross. Providers that deliver the whole drawing at once play it locally afterward. Interrupting an unfinished drawing removes its preview and preserves earlier work.

Cascade can draw a regular grid as alternating cells or as intersecting lines on a uniform background. For a line grid, dimensions count the lines, including the outer edges. If a new grid plan repeats the same color for both parts, Cascade can ask the model once for contrasting colors while keeping the layout fixed. The desktop receives the complete grid as one drawing. Later additions can sit directly on the intersections. Orb can place a symbol or shape by row and column and move it by whole cells or intersections in a later turn. You can size a shape relative to the distance between neighboring positions. On a rectangular grid Orb uses the shorter interval. Moving or recoloring the shape preserves its dimensions. Text symbols have a standard size. An occupied address on another layer is protected against accidental replacement. If the placement is rejected before submission, the original drawing stays unchanged. Nothing continues in the background.

A final drawing can extend a preview even when the provider changes the formatting of the same coordinates. If a streamed drawing fails validation before submission, Orb explains that the drawing did not finish. Any preview was temporary. The unfinished request stays available for an explicit retry in the same session. A previous clear stays in effect.

Orb announces a successful drawing or clear only after a matching result. If confirmation is missing after submission, the outcome can be unknown. Orb will not replay the operation on a simple continuation. When a proposed edit cannot be applied, Orb reports that the drawing did not change. It can ask for a missing detail.

When the intended correction is clear, you can identify a mistaken target or point out that an item was copied instead of moved. Cascade can correct the most recent member edit, move the original while withdrawing a recent duplicate, or resize an individual free outline. A translation shows the item traveling across the drawing. A question about a past change can be answered from confirmed changes without repeating the operation. If the drawing has changed again or the target is ambiguous, the earlier operation may no longer be reversible.

With Cascade you can add a separate object or revise a sketch by subject or creation order in the same session. Each independent drawing is one layer. You can ask Orb to choose a new palette, swap two colors or change all occurrences of one color in a layer. A palette change keeps the original points, labels and positions. Alternating cells and crossing lines need two distinct colors to keep their pattern. A question about the colors leaves the drawing alone. You can place a new label relative to an earlier shape. Changes to the base layer leave the positions of its additions intact. You can move a symbol to another cell, recolor a particular shape, place one item beside another or remove an item from a group. When you revise a layer, even one with only a single line or shape, the previous drawing stays visible until the replacement is ready. For complex artwork, several strokes can depict one subject and a change can still require a redraw. If generation stops before submission, ask Orb to continue the unfinished drawing. A failed spoken acknowledgement does not undo a confirmed sketch. Canceling an unfinished change leaves the previous drawing intact. A simple continuation cannot authorize another screen capture or a save.

If you challenge whether a drawing depicts the subject you named, Cascade can redraw it in place. A comment on taste alone leaves the drawing intact. Say “leave it as is” to keep it. Correcting a misplaced mark with a clear target requests a fresh lookup. A sentence that trails off does not. The previous target records what you asked for, without proving where a mark landed.

Cascade checks for unsupported promises before speaking a tool-free reply to a background assignment or an ordinary follow-up immediately after a drawing or mark. This can add a model round trip. It can retry once within the same permissions before dispatch. An earlier spoken promise grants no permission to act.

Switch apps or type under the drawing. On the same primary display, the drawing stays visible across macOS Spaces, including when you switch away from Orb in full screen mid-stroke. The bottom voice and control bar stays above the drawing when visible. After switching with **Control + Left Arrow** or **Control + Right Arrow**, a new display question reads the active Space. Orb cannot see all Spaces at once. Ask to clear the drawing, or hover near the start of the latest stroke and click the close control. Ending computer use, disabling visual tools, a daemon disconnect or a display configuration change also dismisses it.

### Front-window control

Orb.app includes [AUV](https://github.com/moeru-ai/auv/releases/tag/v0.0.44). Select **When asked** or **Always** under **Seeing the screen**. Start in **Computer use** or press **Option Shift Space** with the target app in front. Type or turn on the microphone. The active session shares accessible window text with the configured model when it observes a window. Keep sensitive information out of the window.

Computer use expands the voice pill at the bottom of the screen. Click the Orb there to toggle the microphone. A quiet microphone leaves the controls available. End control to return to the usual voice display.

Ask to open a visible changes panel or click a button to work in the current window. Ask explicitly for a code review to send work to an agent. A correction declining delegation on its own does not repeat the last action or approve a pending request. An interrupted permission prompt remains available on the goal.

When the front app has no visible document, an explicit observation can ask permission to bring the top visible window on the main display forward. Check the app and window title. Approval covers only the focus change. A click needs its own review. Changing the target during review stops the step.

Ask Orb to point to a control, circle it, add a colored note or clear the marks. With live window sharing, Orb can also mark a short, unique caption in the picture. If you ask for both a mark and an explanation, Cascade can explain after placing the mark. A caption alone cannot be clicked. If the words are hard to distinguish, describe the location.

You can edit short plain fields up to 120 characters. With live sharing on, Orb can also share a fully visible multiline editor with the model and replace part of one line at a time. The editor must support text selection. The limit is 120 characters per line and 1,024 UTF-16 units in total. Orb can plan changes across several distinct lines. For a rewrite, the same provider can check the proposed document before you review each individual change. If the check finds missing or unrelated changes, Orb can revise the proposal once and check it again before writing. Stopping leaves earlier edits in place.

When you ask Orb to open an app and continue, it can briefly wait for the window to become readable. If controls change before input, Orb can discard the old step, inspect the same window again and decide what remains. Orb checks each new target against the current permissions. A different foreground app, a refusal or an uncertain click stops this recovery. Pointer movement alone can interrupt a pending click or drag without ending a read-only observation.

Cascade can explain a recent failed move even if you ask after restarting Orb. It can retain one movement result for up to a day in the selected memory library. Restarting does not restore the drawing or permission to operate a window. When switching between speech and typing without restarting, the confirmed drawing is available for up to 30 minutes after the last change, subject to a fresh check of the target.

With Cascade, you can correct a search term or answer a question about an unfinished desktop request without repeating the browser name. Orb checks the same app again before acting. An answer applies to the latest question on the next turn, for up to three minutes. Changing the subject or declining ends that continuation. A search term may itself contain a command or question. Restrictions on physical input still apply across a correction. When Orb cannot place a requested mark, it can ask about the target without switching to physical input. You may need to review the new input. After submitting a browser search, Orb checks the new view before reporting the result. See [desktop dialogue](../decisions/049-desktop-dialogue.md).

Review inputs locally. Moving the pointer or pressing a key after approval can stop a pending input. Marks attached to a window are cleared when you switch windows. Ask explicitly to save edits. You can allow scrolling without review and adjust the delay before each input. A requested window screenshot or three-second silent recording needs approval and stays in Downloads.

In live mode, you can opt in to sharing the active window with a compatible model. Switching apps can share the new foreground window. With a current picture, ask Orb to underline a visible word or place a label relative to a caption. These marks follow the window bounds and leave the document unchanged. The eye shows when sharing is enabled. Sharing resets when control ends.

If screen viewing or computer control blocks an eligible request before the first action, enable it and ask Orb to continue on the next turn within three minutes. Orb checks the original request again and asks for its usual approvals. A canceled action or uncertain click cannot be resumed this way. Opening a System Settings pane and changing its switch are separate actions.

Use the square to interrupt a working step. Use the launch shortcut or press Escape twice within one second to end control. Three minutes without a successful step also ends it. The microphone is independent. Press Command D with the panel focused to toggle it. See [scope and test evidence](../research/skydive.md).

## Permissions policy

**How does a permission answer reach its owner?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    Q["Agent requests an operation"] -->|request ID and options| P["Resolve policy and valid grants"]
    P -->|Ask| U["Pending decision for owner"]
    U -->|Explicit answer| C["Check scope and grant ceiling"]
    C -->|Allowed option| A["Respond to original request"]
    C -->|Invalid| B["Reject invalid answer"]
    P -->|Already permitted| A
    P -->|Denied| D["Decline operation"]
```

A pending operation needs an applicable grant or an explicit answer. The task manager validates grant scope before responding.

[`allowsGrant`](../../packages/core/task/permission.go#L39) · [`RespondAuthorization`](../../apps/orbd/infrastructure/gateway/acp/client.go#L218)

A discussion comment alone grants no permission. See [the ACP exchange](../backend/api-conventions.md#acp-wire-conventions-infrastructureacp) and [task grant handling](../../packages/core/task/permission.go).

Mounted agents ask before sensitive actions over ACP `session/request_permission`.

Configured in **Settings › Permissions** (`application.ApprovalPolicy`, shipped):

| Policy | Value | Behavior |
| --- | --- | --- |
| Ask always | `ask` | Every permission request pauses the session (`SessionWaiting`), opens a pending action, and shows a raised permission panel in the session timeline. |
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
  - Unrelated decorative illustrations and fabricated charts.
  - Mounting external Obelisk databases or scanning external coding agents' private log directories.
  - Intel macOS, Windows, and Linux builds.
