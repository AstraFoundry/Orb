# UI patterns

Rules and component anatomies for `apps/desktop/ui`.

## Copy rules

1. **Every user-facing string lives in `ui/shared/copy`.** Views never hardcode English or Chinese text. Add a `copy.Key` in `apps/desktop/ui/shared/copy/messages.go` with both `en` and `zh-Hans` entries, and read it via `cat.Text(key)` or `cat.Format(key, args...)`.
2. **No redundant labels.** Do not repeat what a title, icon, or control state already says. If a switch is on or a list is self-explanatory, do not add a subtitle restating it.
3. **Sentence case, plain language.** No exclamation marks, no emoji, no error codes, no stack traces. User-facing problems in domain `Problem` fields are short, plain sentences explaining what happened.
4. **Live language switching.** Changing language in onboarding or Settings updates `Settings.Language` immediately; `ui/app` sets `.Lang("en" | "zh-Hans")` on the root row so font fallback matches the active catalog.

## Status in words with colored marks

State is communicated in words first, paired with a small colored mark. Never color a sentence red or orange to convey status.

- **Agents (`entities/agent.Availability`):** `kit.Dot` in `Success` (ready), `Warning` (needs auth), `Danger` (broken), or `Faint` (probing/missing/unknown), next to the status word or `Problem` in `t.Muted`.
- **Goals and branch tasks (`entities/goal.Mark` and `TaskMark`):** the same vocabulary, plus a dashed ring in `t.Muted` for a queued branch and a short `t.Faint` bar for a cancelled one. Words come from `goal.Status` and `goal.TaskWord`. Agents appear only on a goal's workflow canvas and the read-only session page it opens (below); no agent mark appears on goal rows, comments or evidence ([ADR 010](../decisions/010-superagent-owned-goals.md), relaxed for watching by ADR 018).
- **Sessions (`entities/session.Mark` and `Status`):**
  - Working / starting: animated turning ring in `t.Text` over `t.Border` track.
  - Waiting (permission): 8 DIP dot in `t.Warning`.
  - Failed: 8 DIP dot in `t.Danger`.
  - Done and unread: 7 DIP dot in `t.Success`.
  - Idle and read / closed: quiet outline ring in `t.Faint`.
  - Status text stays in `t.Text`.
- **Dependency health (`pages/settings`, `pages/onboarding`):** 7 DIP `kit.Dot` (`Success` ready, `Faint` preparing, `Warning` not ready, `Danger` unavailable) beside the word in `t.Text`.

## Empty notes

Use `kit.EmptyNote(c, t, state, next)` when a list or panel has nothing to show yet:

- First line: what is missing (`theme.Body`, weight 500, `t.Text`).
- Second line (optional): the next step (`theme.Body`, `t.Muted`, 1.5 line height).
- Left-aligned with 20 × 16 DIP padding inside a flat card or column. Used for an empty feed, empty skills, empty connectors and empty triggers.

## Home board anatomy (`ui/widgets/board`)

Home's right rail is the board behind what Orb just said ([ADR 027](../decisions/027-home-board-behind-the-reply.md)). It never lists the Feed: the Feed is its own page, and the sidebar counts what waits on the user.

- **What it shows** (`board.Content`):
  - **In this reply:** the goals and posts Orb's latest reply talks about (its `ActionReferenced` actions), in the order named, at most four.
  - **In progress:** with none, the goals with a branch running.
  - With neither, Home has no rail and the conversation takes the width.
- **Header:** the title ("In this reply" or "In progress"), and a ghost ↗ that opens the Goals.
- **Goal card:** a flat `kit.Card` (14 DIP padding, `kit.Enter`):
  - **Head line:** the status mark and word, the project's name, and the goal's estimate at the right.
  - **Title:** `Heading` 500, at most 2 lines.
  - **Body:**
    - **In this reply:** `goal.Now` in `t.Muted`.
    - **In progress:** each running branch with a small spinner, its title · activity, and its own estimate.
  - **Progress:** "2 of 4 done".
  - **Question:** when a question waits on the goal, one flat row with a `Warning` dot, its first line and ↗. It opens the owning Goal.
  - **Click:** the card opens the goal.
- **Post card:** the kind icon and word, the time, the headline and the why. It opens the post.
- **Captions:** they draw no chip for a referenced item; the board shows it.
- **"N need you" on the stage line** opens the most urgent Goal.

## Goals and earlier deliveries (`ui/pages/goals`)

The work directory groups goals by project. Search, source, completed and archived views narrow it. A stable selection opens the latest revision. Start with criteria and next step, then show Backlog, In progress, Waiting and Done. A narrow stage stacks lanes in reading order. Select a branch to inspect its session. Select Discuss to anchor a draft to the card. A quoted card links to the current card even after it moves. A prior revision opens in a read-only dialog. Restoring plan fields creates a new revision.

The **New goal** dialog (`.work-dialog`) uses the shared [Sunbeam modal dialog anatomy](design-system.md#modal-dialog-anatomy) synced with Feed reading preferences (`#prefs`): raised panel surface, `resize: none` recessed editor well with calm neutral focus border and `⌘/Ctrl+Enter` submit, and a `40 DIP` pill footer (`Cancel` ghost pill + primary ink pill). It omits a duplicate header `×`, relying on footer `Cancel`, `Esc`, and backdrop click. Read-only revision dialogs use a single footer `Close` pill.

Surface the oldest unresolved decision above the composer. A card can focus its own question. Choices are typed actions. A reply in the same thread remains discussion. Preserve unsent text while reloading after a conflict. Legacy delivery links keep the original document and answer controls in the work shell. Search earlier deliveries from Home.

## Editorial Feed (`ui/pages/feed`)

For You, Latest, Discussions and Saved share the same image requirement. Lead with one illustrated feature and use a compact image alongside every subsequent headline. Decode the small rendition first. Reserve space during higher-resolution promotion. Keep diagrams intact. Give each linked headline and image a single keyboard stop. Votes, discussion and saving are separate actions. Search covers the ranked collection. A new-arrivals control keeps the reading position stable.

**Edit** opens the focused Home composer with a localized draft. Never send on navigation. Suppress suggestions while editing. Sending restores the prior draft. Escape stops speech first, then dismisses a pending preview or restores the draft if there is no preview. A voice proposal can be dismissed without focusing the composer.

**Review** follows the [pinned Feed decision](https://github.com/AstraFoundry/Orb/commit/74c13e58cffac6f65f5a52ae10d970c6265c3697) above the composer and reuses the [plugin confirmation](../../apps/desktop/ui/entities/plugin/view.go#L444) button order. Center the [Sunbeam](https://github.com/AstraFoundry/design/blob/main/packages/web/skills/sunbeam/SKILL.md) panel at its content width, up to 460 DIP. Keep a short rule and its expiry together. Group Cancel and Apply at the trailing edge with an 8 DIP gap and 40 DIP targets. Wrap the pair together in narrow windows. Long rules and replacements scroll independently above the actions. Only Apply writes the change.

The sliders control opens reading preferences (`#prefs` in the web shell, `preferences()` in the native fallback) as one natural-language editor backed by `FEED.md` instructions; deterministic source grants, mutes, pause, and cadence stay intact and can be changed through Orb at the top right. It follows the shared [Sunbeam modal dialog anatomy](design-system.md#modal-dialog-anatomy) synced with **New goal** (`.work-dialog`): raised panel surface, `16px / 600` UI sans header with optional info hint and no duplicate `×`, `resize: none` recessed editor well with calm neutral focus border and `⌘/Ctrl+Enter` submit, and a `40 DIP` pill footer holding Cancel and Apply (plus Undo only when instruction history exists). See [ADR 034](../decisions/034-feed-preferences.md).

The detail view includes source, exact supporting quote, interpretation, limits and discussion. Preserve drafts per article and reply. Sending a comment and delegating work have different controls. Only count a continuous second at 75% visibility, using the smaller of viewport height and story height. Reset on hiding, navigation and interruption.

## Embedded documents (`ui/shared/shell`)

**How does each document reach its data?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    R["MyGo router"] -->|Goals| W["index.html"]
    R -->|Feed| F["reader.html"]
    R -->|Headless tests| N["Native fallback pages"]
    W -->|work calls| G["GoalsBridge"]
    F -->|reader calls| B["FeedBridge"]
    G -->|board requests| T["Authenticated transport in Go"]
    B -->|reader requests| T
    T -->|HTTP read or command| S["Daemon surface server"]
    S -.->|Scoped WS event| T
```

Work and reading have different bridges. Both rely on Go for credentials and refresh through scoped events.

[`bootstrap/feed.go`](../../apps/desktop/bootstrap/feed.go) · [`bootstrap/reader.go`](../../apps/desktop/bootstrap/reader.go) · [`bootstrap/surfaces.go`](../../apps/desktop/bootstrap/surfaces.go)

The [embedded shell](../../apps/desktop/ui/shared/shell/) receives data through the host. A change event signals a refresh. The daemon credential stays in Go.

The host owns two WebViews. Serve index.html for work and reader.html for articles through the existing MyGo frontend. Keep theme and fonts shared. The host binds GoalsBridge and FeedBridge. Authenticated asset access remains in Go. Each WebView keeps its own focus, scroll, updates and loading state. Native MyGo renderers cover fallback and headless verification. See [ADR 033](../decisions/033-goal-boards-and-editorial-reader.md).

## Sidebar (`ui/widgets/sidebar`)

The sidebar is navigation only.
- **Rows.** One row per section: Orb (with its voice phase), **Feed**, **Goals** and **Triggers**.
- **The foot is the account** ([ADR 025](../decisions/025-astrafoundry-account-and-avatar-menu.md)): the avatar and name, or "Account and settings" under a person glyph. The avatar is the profile picture, else the name's initials, else the glyph. It opens one menu (`ui.MenuBase`, Sunbeam panel) that holds:
  - the account: name and email; or, signed out, "AstraFoundry account" with "Everything works without an account." and Sign in as its one primary action; or Cancel while the browser round trip runs;
  - the rarely visited pages: Models, Plugins (with its count) and Settings;
  - Sign out, when signed in.
- **Status and shortcuts on the foot.** A failure shows in the header in `Danger`. While ⌘ is held, the foot shows ⌘ 5 6 7 for the pages in its menu. Memory has no page. The Feed badge counts unread discussions. The Goals badge counts distinct outcomes needing attention. No row folds, and no list some page already shows appears here; goals and their branches live in the Goals section. There is no per-agent "new task" button and no list of loose sessions; ⌘N focuses Orb's composer on Home. Sessions are not pages: a link to `/session/{id}` resolves to `/goals/{goal}`, the goal its branch serves.

## Keyboard

The sidebar footer contains only the account menu. Option Space toggles listening globally. If registration fails, the tray and composer omit the chord. The docked Orb remains clickable in either state. Its brightness signals listening, so reserve title bar space only for the Orb. Other keycaps appear after holding ⌘ for 300 ms via `kit.Hints` and `kit.Keys`.

- Window: ⌘1–⌘7 in order: Orb, Feed, Goals, Triggers, then the avatar menu's Models, Plugins and Settings (each row shows its keys in place of its count; the avatar shows ⌘ 5 6 7), ⌘N to type to Orb on Home, ⌘, Settings, ⌥Space to talk from any app (under the Orb on Home), Esc to stop Orb speaking (on the stop button).
- Work shell: ⌘↵ answers the pending decision with Orb's recommendation (keys on that choice), ⌘[ or Esc leaves an agent's session (keys by Back), `j`/`k` or ↑/↓ move through the list, `r` replies. The web view swallows key events, so the shell forwards the window's ⌘-keys (`FeedBridge.Shortcut`) and reports ⌘ held (`FeedBridge.HoldCmd`) so the sidebar shows its keys too; the window tells the shell when it shows hints (`keys:hints`).
- A new shortcut gets its keycaps where it acts; one without a hint is a bug.

## Page tools (ADR 013)

**How can voice use an action on the active page?** · [Sequence · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
sequenceDiagram
    autonumber
    participant P as Active page
    participant H as Desktop host
    participant V as Daemon voice tools
    P->>H: Declare context, tools and risks
    H->>V: SetPage
    V->>V: Read current page context
    opt User requests a page operation
        V->>H: page.tool
        H->>P: Dispatch available action
        P-->>H: Result or error
        H-->>V: Tool result
    end
```

A declaration exposes a bounded tool set. Dispatch resolves the current page before running a control.

[`declarePage`](../../apps/desktop/ui/app/app.go#L313) · [`RunPageTool`](../../apps/desktop/ui/shared/runtime/page.go#L101)

[Page declarations](../decisions/013-open-page-as-orb-tools.md) cover Orb's window. Looking at another application requires a separate screen capability.

Every page of the main window tells Orb what it shows and what Orb may do there (`Tools(...)` in each page package; `app.declarePage` adds `go_to`). A new control on a page either gets a page tool, with its risk (`read`, `write`, `destructive`), or a note on why it is not one. Context is compact JSON in plain ids and words, never secrets. A tool does exactly what the control does: same provider call, same refresh, same toast-free failure (its error is the agent's to say).

## System Settings guide (`ui/pages/guide`, `bootstrap/guide.go`)

A successful AG-UI `go_to` brings the main window forward. The `computer_use`, `voice_protection`, `agents` and `health` destinations scroll once to the matching group, including on an already open Settings page. Navigation changes no preferences. See [ADR 047](../decisions/047-setup-navigation.md).

**Settings › Computer use** keeps separate Screen Recording and Accessibility rows visible. Each missing permission has a Set up button that opens only its own macOS pane. The host checks grants on entry, focus return and guide changes. Once both are granted, one Computer control menu starts, stops or changes the current session. Text and images is available only with Always. More settings expands screen viewing, pacing and scroll approval. Keep screen viewing reachable when control is unavailable or screen viewing is off. Starting a session and expanding this local disclosure are user actions. Existing page tools can propose changes inside a session. An unbundled build points to Orb.app.

**Settings by request.** Home and Settings expose the same preference actions through the versioned page contract. Other pages can navigate to Settings. A local Save action confirms wider agent access, increased autonomy, voice protection changes, automatic scrolling and active-window sharing. A pending sharing request expires with the session. System grants, voice enrollment and secret entry require the user.

**Bottom voice pill.** Voice and computer control share one nonactivating window. Display ink stays behind that pill, including while the drawing is in progress. Clearing the canvas restores the pill's normal level. Keep its bottom center fixed when content grows or collapses. The Orb toggles the microphone in both modes. The voice caption opens Home. Suppress duplicate captions in the main window while controlling another app.

**Computer mode.** Use one 58-point Sunbeam row for the Orb, instruction and Stop. Keep the controls available with the microphone off. Show Send for a draft and Collapse for an empty field. Keep the sharing indicator in the expanded and compact rows. A pending decision places the action, preview, approval buttons and Stop above the instruction field. Keep the field available for a correction. Starting a nonblank instruction in Home or the pill withdraws the pending decision. Short actions fit inline. For eligible browser reviews, show **Browse for this task** alongside the one-step decision and refusal. Keep Stop visible above the preview in this layout and reserve room for all three actions in both languages. Limit replies to two visible lines and allow more room for the exact input preview. Both scroll at their height limit.

The host reuses Arion’s nonactivating, tray-owned flyout. It follows the System Settings window at 30 fps and checks permission at a slower cadence. It hides while Settings is in the background, stops when the window goes away and times out after 10 seconds if the window never appears. Closing the card dismisses the guide. Completion requires observed consent. On completion the originating Orb window regains focus.

- **Computer permissions.** The layout follows the Grok Bot 1.11.1 drag guide. A 48-point tile with Orb’s Finder icon and a grip straddles the upper edge of a 100-point panel. The tile transfers the running Orb.app bundle. A second, click-through flyout shows the estimated list area and demonstrates the gesture twice. Reduce Motion gives a static direction cue. During a drag, the tile fades and the instruction changes to where to drop it. If access is still missing five seconds after a successful drop, show how to enable the switch. Screen Recording may require reopening Orb. Leave System Settings open for the user.
- **Microphone.** Request undetermined access through the macOS prompt. After denial, open the Microphone list and show a switch-only guide under the pane. Its tray shows the app macOS lists, including the responsible host for an unbundled build. Recheck the microphone when access is granted.

## Plugins page (`ui/pages/plugins`)

The segmented control switches between Plugins, Skills and Connectors.

- **Plugins:** installed and built-in plugins, each with its own detail page.

- **Skills:** the learn field (a website address or an app; drop a file onto it), then each skill's kind icon, name, a badge for what it drives (Website, App, Command; none for a plain instruction skill), description, commands as mono chips, a learning shimmer or a failure line, and a trash ghost on hover.
- **Connectors:** each MCP server by its own icon, per MCP's icon protocol (`serverInfo.icons`: `src`, `mimeType`, `sizes`, `theme`; `entities/connector`). Orb shows an icon drawn for the window's appearance before one for either and never one for the other, then a scalable one, else the smallest at least twice the tile size. It only renders base64 `data:` PNG, JPEG, WebP or SVG whose bytes match the type, with no script or `foreignObject` in an SVG; anything else falls back to a plug. The tile is half-opaque when the connector is off. Then the server's name, a `Local` (stdio) or `Remote` badge, the redacted command or URL in mono, and a remove ghost on hover. Empty: "No connectors yet · Ask Orb to connect an app or a service".
- Nothing shows where a skill or connector came from ([ADR 012](../decisions/012-proactive-offers-feed-approvals-plugins.md)).

## Onboarding anatomy (`ui/pages/onboarding`)

**Which setup routes require microphone access?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    W["Welcome"] -->|Use keyboard| K["Select model or defer setup"]
    W -->|Voice| M["Microphone permission"]
    M -->|Use keyboard| K
    K -->|continue| H["Home"]
    M -->|Granted| B["Thinking model"]
    B -->|check providers| Q{"Quick setup?"}
    Q -->|Yes| C["Confirm providers and output"]
    C -->|Start listening and verify| H
    C -->|Switch failed| V["Voice settings with mic off"]
    Q -->|No| V
    V -->|Ready| H
    V -->|More settings| A["Hands, Speaking and Hello"]
    A -->|finish| H
```

Keyboard entry reaches Home without opening the microphone. The quick voice route checks providers before starting capture.

[`onboarding/onboarding.go`](../../apps/desktop/ui/pages/onboarding/onboarding.go) · [`startVoice`](../../apps/desktop/ui/pages/onboarding/quick.go#L67)

These are entry routes. [Voice protection](../project/product.md#voice-protection) applies on the Mac that captures audio.

The 840 × 560 window keeps the language switch on every step. The left pane shows the Orb and the agents discovered during setup.

- Keyboard users choose **Use keyboard** on Welcome or the microphone page. They can choose a model and enter Home without microphone access. Going back from model selection returns to Welcome. Skipping model setup leaves configuration for later.
- Once the microphone request succeeds, advance to Thinking. When a ready model, recognition source and local output are available, show the speech providers and audio destination before **Start listening**. Use installed local sources where possible. A cloud recognition offer requires the selected model provider and an eligible speech registry entry. Keep other configurations in the manual picker. Confirm the active sources and health before opening Home on this path. A failed switch returns to the picker with the mic off. A successful first selection can persist if the second fails.
- **More settings** keeps the full voice route available through Voice, Hands, Speaking and Hello. Granting permission alone never starts capture. Once the microphone, language model, recognition and output are ready, the voice page offers **Open Orb** and **More settings**. A missing local model has a download action. Selecting it alone cannot establish readiness.
- Home indicates when a pause submits speech. Enter submits text, Shift+Enter inserts a newline and the editor keeps focus across the first answer. The signed-out account menu exposes Settings. The active proactivity description stays visible.
- Home and other pages show foreground task progress. Click the docked Orb to toggle listening. A short, completed, single-line answer to a spoken question begun on the current page appears there for up to 30 seconds. The button opens Home. Earlier conversations and task reports retain a neutral link. The live voice capsule retains priority during speech. A completed written report uses the shared Markdown renderer and opens at the beginning. A result links to the matching task by ID. The agent label comes from task events.
- A decision toast follows a successful answer receipt. Declining one request leaves the parent goal available for another approach.
