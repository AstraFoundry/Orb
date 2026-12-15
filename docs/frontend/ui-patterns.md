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

Surface the oldest unresolved decision above the composer. A card can focus its own question. Choices are typed actions. A reply in the same thread remains discussion. Preserve unsent text while reloading after a conflict. Legacy delivery links keep the original document and answer controls in the work shell. Search earlier deliveries from Home.

## Editorial Feed (`ui/pages/feed`)

For You, Latest, Discussions and Saved share the same image requirement. Lead with one illustrated feature and use a compact image alongside every subsequent headline. Decode the small rendition first. Reserve space during higher-resolution promotion. Keep diagrams intact. Give each linked headline and image a single keyboard stop. Votes, discussion and saving are separate actions. Search covers the ranked collection. A new-arrivals control keeps the reading position stable.

The detail view includes source, exact supporting quote, interpretation, limits and discussion. Preserve drafts per article and reply. Sending a comment and delegating work have different controls. Only count a continuous second at 75% visibility, using the smaller of viewport height and story height. Reset on hiding, navigation and interruption.

## Embedded documents (`ui/shared/shell`)

The host owns two WebViews. Serve index.html for work and reader.html for articles through the existing MyGo frontend. Keep theme and fonts shared. The host binds GoalsBridge and FeedBridge. Authenticated asset access remains in Go. Each WebView keeps its own focus, scroll, updates and loading state. Native MyGo renderers cover fallback and headless verification. See [ADR 033](../decisions/033-goal-boards-and-editorial-reader.md).

## Sidebar (`ui/widgets/sidebar`)

The sidebar is navigation only.
- **Rows.** One row per section: Orb (with its voice phase), **Feed**, **Goals** and **Triggers**.
- **The foot is the account** ([ADR 025](../decisions/025-astrafoundry-account-and-avatar-menu.md)): the avatar and name, or "Sign in" under a person glyph. The avatar is the profile picture, else the name's initials, else the glyph. It opens one menu (`ui.MenuBase`, Sunbeam panel) that holds:
  - the account: name and email; or, signed out, "AstraFoundry account" with "Everything works without an account." and Sign in as its one primary action; or Cancel while the browser round trip runs;
  - the rarely visited pages: Models, Plugins (with its count) and Settings;
  - Sign out, when signed in.
- **Status and shortcuts on the foot.** A failure shows in the header in `Danger`. While ⌘ is held, the foot shows ⌘ 5 6 7 for the pages in its menu. Memory has no page. The Feed badge counts unread discussions. The Goals badge counts distinct outcomes needing attention. No row folds, and no list some page already shows appears here; goals and their branches live in the Goals section. There is no per-agent "new task" button and no list of loose sessions; ⌘N focuses Orb's composer on Home. Sessions are not pages: a link to `/session/{id}` resolves to `/goals/{goal}`, the goal its branch serves.

## Keyboard

Every shortcut shows itself while ⌘ is held (after 300 ms, so a quick ⌘C never flashes them), as Sunbeam's `Kbd` keycaps beside what it presses (`kit.Hints`, `kit.Keys` over `sunbeam.Keys`), and nowhere else; letting go hides them.

- Window: ⌘1–⌘7 in order: Orb, Feed, Goals, Triggers, then the avatar menu's Models, Plugins and Settings (each row shows its keys in place of its count; the avatar shows ⌘ 5 6 7), ⌘N to type to Orb on Home, ⌘, Settings, ⌥Space to talk from any app (under the microphone), Esc to stop Orb speaking (on the stop button).
- Work shell: ⌘↵ answers the pending decision with Orb's recommendation (keys on that choice), ⌘[ or Esc leaves an agent's session (keys by Back), `j`/`k` or ↑/↓ move through the list, `r` replies. The web view swallows key events, so the shell forwards the window's ⌘-keys (`FeedBridge.Shortcut`) and reports ⌘ held (`FeedBridge.HoldCmd`) so the sidebar shows its keys too; the window tells the shell when it shows hints (`keys:hints`).
- A new shortcut gets its keycaps where it acts; one without a hint is a bug.

## Page tools (ADR 013)

Every page of the main window tells Orb what it shows and what Orb may do there (`Tools(...)` in each page package; `app.declarePage` adds `go_to`). A new control on a page either gets a page tool, with its risk (`read`, `write`, `destructive`), or a note on why it is not one. Context is compact JSON in plain ids and words, never secrets. A tool does exactly what the control does: same provider call, same refresh, same toast-free failure (its error is the agent's to say).

## System Settings guide (`ui/pages/guide`, `bootstrap/guide.go`)

When Orb sends the user to a System Settings privacy list, it opens the list with a borderless, nonactivating card under the Settings window, ported from Arion. The card hangs from the menu bar icon (`mygo.NewFlyout` with `Tray`).

- **Where it sits:** under the Settings window, lined up with the pane beside the 230 DIP sidebar, as wide as the pane (360 DIP at least), inside the display's work area. Where the window reaches the bottom of the screen, the card overlaps its foot. It follows the window at 30 fps by reading the window server (`infrastructure/macos.FindSettingsWindow`, no Accessibility trust needed), and hides while System Settings is not in front.
- **What it says:** an up arrow, one line and a close ghost, over a tray (48 DIP) holding the very entry to look for, drawn as the list draws it: the app's Finder icon and its name with `.app` (112 DIP tall in all). The entry is Orb's own .app or, run outside one (`go run` from a terminal), the first ancestor app (`infrastructure/macos.ResponsibleApp`), which is the app macOS asks the consent for; the line then says so. The Microphone list only lists apps that asked, so its card says to find the entry and switch it on, scrolling down a long list. Lists that take a drop (Accessibility, Screen Recording) make the tray's app draggable (`DragData` of the bundle, `CursorGrab`, half-faded while dragging).
- **Before it opens:** if Orb never asked for the microphone (status not determined), there is no entry to find. Opening the microphone, or the onboarding button, asks macOS directly. The system prompt both answers and adds Orb to the list. System Settings is only for a permission that was already denied.
- **When it goes:** once the consent is given (`AVCaptureDevice`, `CGPreflightScreenCaptureAccess`, `AXIsProcessTrusted`), it closes and brings back the Orb window that asked. For the microphone it also asks Orb to recheck. It also closes when the user closes it, when System Settings quits or never opens (10 s), or when another guide replaces it. It fades in each time it appears.

## Plugins page (`ui/pages/plugins`)

What Orb can use, under the `Plugins` title with a two-way segmented control for the tabs:

- **Skills:** the learn field (a website address or an app; drop a file onto it), then each skill's kind icon, name, a badge for what it drives (Website, App, Command; none for a plain instruction skill), description, commands as mono chips, a learning shimmer or a failure line, and a trash ghost on hover.
- **Connectors:** each MCP server by its own icon, per MCP's icon protocol (`serverInfo.icons`: `src`, `mimeType`, `sizes`, `theme`; `entities/connector`). Orb shows an icon drawn for the window's appearance before one for either and never one for the other, then a scalable one, else the smallest at least twice the tile size. It only renders base64 `data:` PNG, JPEG, WebP or SVG whose bytes match the type, with no script or `foreignObject` in an SVG; anything else falls back to a plug. The tile is half-opaque when the connector is off. Then the server's name, a `Local` (stdio) or `Remote` badge, the redacted command or URL in mono, and a remove ghost on hover. Empty: "No connectors yet · Ask Orb to connect an app or a service".
- Nothing shows where a skill or connector came from ([ADR 012](../decisions/012-proactive-offers-feed-approvals-plugins.md)).

## Onboarding anatomy (`ui/pages/onboarding`)

Standalone non-resizable 840 × 560 window with `TitleBarHidden`:

- **Left art pane (320 DIP):** Motion-blurred night-sky photograph (`ui/shared/assets/night.jpg`), bottom ink scrim gradient, and the Orb (132 DIP) rendered in dark scheme (`sunbeam.Scheme(c, true, ...)`) as the single solid focal surface. The Orb responds live: it wakes when microphone permission is granted and grows a moon for each ready, enabled agent found on the Hands step.
- **Right content pane (grow, 44 DIP inset, 420 DIP content width):**
  - Top bar (draggable): animated progress stepper pills on the left, `EN` / `中文` segmented language switch on the right.
  - Step body (6 steps): `Welcome` → `Microphone` (requests OS permission; if denied, **Open System Settings** opens the Microphone list with the settings guide under it, see below) → `Hearing` (the speech model, Qwen3-ASR 1.7B run by speech.cpp as Arion runs it: a card with the model and, by `State.SpeechModel`, a **Download · 2.0 GB** button, a progress bar with "Go on; it keeps downloading", a checking bar, ready, or the problem with **Try again**. When Arion is on this Mac its verified model is reused in place and the card says so; nothing downloads) → `Hands` (probes local agents, rows fading in as they are found, with enable switches) → `Speaking` (proactivity radio cards) → `Hello` (dependency health summary). Taking over other agents' setup is not a step: Orb offers it on Home afterwards.
  - Footer: `Back` ghost button on the left (after Welcome), `Continue` / `Skip` / `Start talking` primary button on the right.
