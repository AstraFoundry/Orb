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
  - **Question:** when a question waits on the goal, one flat row with a `Warning` dot, its first line and ↗. It opens the Feed's queue, where it is answered: Home asks nothing.
  - **Click:** the card opens the goal.
- **Post card:** the kind icon and word, the time, the headline and the why. It opens the post.
- **Captions:** they draw no chip for a referenced item; the board shows it.
- **"N need you" on the stage line** opens the Feed's queue.

## Feed and Goals page anatomy (`ui/pages/feed`)

The Feed (`/feed`) and the Goals (`/goals`) are two sections of the window ([ADR 011](../decisions/011-feed-and-goals-as-separate-sections.md)), drawn by the same package with `Props.Section` and a `feed.State` each. Each is a master-detail reader under its title bar: `Feed` or `Goals`, what waits on the user counted beside a `Warning` dot, and a ghost Refresh. Neither has a switch to the other; the sidebar switches sections.

- **Master list (340 DIP, `t.Sidebar`):**
  - Feed rows (native fallback page): filter chips All / Blocking / Deliverables / Watch / Ideas / Archived head the list (the Goals have All / Archived); the window's shell replaces them with search and views (below). The native Goals list groups goals by project (`goal.ByProject`) under a folder mark, the project's name and how its goals stand. The list is flat chrome: no row has a face at rest, and a blocking row shows its rank only as a dot; no row carries an edge bar or a status-colored wash. Hover darkens a row to the flat face (`FlatFace`); the selected row and a pressed one sit a step darker on `FlatHover`, never lighter than the list. A pinned post shows a pin icon after its kind word. Each row shows the kind icon and word, a tabular time (full date in the tooltip), a 2-line headline, a 1-line why, the post's goal, a comment count, and on hover ghost pin/mute buttons. Muted posts sink to the end and fade.
  - Goal rows: no face when the goal needs the user, only the status dot and word; the status mark, word and time, the title, and the branch that matters now with what it is doing (`goal.Now`, empty when nothing needs the user, failed or runs). Then "2 of 5 done" and the git branch. No word repeats on a row.
- **Stage (640 DIP reading width):** kind, rank and goal pills (the goal pill opens the goal among the Goals and carries an ↗), pin/mute ghosts, the headline in Fraunces, and time, then the LiteXML document:
  - `why` as the lead line, plain text, `takeaways` as a flat list, `section` with a `SectionTitle`, `p`/`ul`/`ol`, bordered `table`.
  - A `p` of bare text (no inline children; the composer keeps an event's text verbatim) is Markdown and draws with the comments' renderer: `kit.Markdown` natively, `markdown()` in the shell. A `p` with LiteXML inline markup (`b`, `i`, `code`, `a`, `evidence`, …) keeps its own inline rendering.
  - `codeblock` in a flat mono card with a copy ghost; `diff` as a stat pill (`+N`/`−N`, files, branch).
  - `chart` drawn from ChartSpec v1 (bar, line, area, pie, scatter) in ink and semantic colors, with values in the tooltip.
  - `mermaid` as a card with its source.
  - `details` as a disclosure; `steps` as a numbered list.
  - `ask` as option chips. The recommended option has a dot, with "Recommended" in its tooltip. Once answered, the chosen chip stays marked and the others stop taking clicks.
  - `evidence` as pills, "branch title · first file +N more", in plain sight. A pill opens the goal its branch serves, with an ↗, only from another page; on that goal's own page it is a plain label.
  - A goal then lists its **Branches**, headed by "2 of 4 done", the goal's only progress line. Under it sits the tree's progress strip (below). Each branch shows its status mark, title, what it is doing or what it came to, and its status word at the right, with a running branch's estimate under that word; a branch's own branches are indented under it. There is no separate list of requests: the first one opened the goal and its brief says it, and what the user added later reads as their comments (below). (In the window the shell draws the branches as the workflow canvas below.)
- **Decisions** ([ADR 014](../decisions/014-decisions-in-goal-comments.md)): the pinned card is a Sunbeam raised layer (panel surface); its choices are raised faces, Orb's recommendation the one raised yellow primary face, a refusal a plain face with a `Danger` ✕. A comment from Orb can carry an ask (`FeedComment.Ask`) — what a branch wants, its literal command as code, and the agent's options. The oldest pending one is pinned above the composer as a raised card (who asks, the question, the command, the option chips, and Reply to answer in words in its thread); it is the one place to act. The comment in the list shows only where it stands: "Waiting on you", the chosen answer with a check, or "No longer needed".
- **A goal's posts:** a goal's comments open with a pill for each Feed post written about it (its `goalId`), by priority: the post's headline with an ↗, tooltip "Open post". It opens the post in the Feed (`/feed/{post}`), where that post's own comments are; the goal's comments stay on the goal. It is navigation, not a page tool: Orb opens the same post with the Feed page's `open`.
- **Comments:** threads one level deep (Xiaohongshu style). A root comment shows avatar, author, role pill, time, the quoted passage (click to scroll to it), text and evidence; replies sit in a flat box indented under it. **Reply** sits at the right of a comment's header and shows only while the pointer is on the comment, or in ink on the thread being answered. A thread with an unsent draft shows **· Draft** there instead, and clicking it takes the draft up again. Work Orb handed off comments as executor, reviewer or watcher, authored "Orb · <branch title>" with Orb's own avatar; the agent behind it is never named.
- **Drafts stay where they were written:** what the user typed and has not sent is kept per post or goal and per thread (a new comment is its own place). Answering another thread, closing the reply, or opening another post or goal stashes it instead of carrying it along. Coming back to a post or goal brings back the thread it was answering if a draft waits there, and list rows with an unsent draft say **Draft**.
- **Composer:** one box, the field, with no band or rule around it (the page fades under it); reply/quote context, the field ("Reply to Orb") and one arrow-up send key inside it. The key is ink once there is text; with the field empty it rests on `FlatHover` in `Faint` and Enter does nothing. There is no Ask review control: a review is asked for in words ([ADR 024](../decisions/024-agent-subscriptions-glyphs-folding.md)). orbd refuses a blank comment too ([ADR 022](../decisions/022-comments-answered-in-thread.md)).
- **Follow-ups and answers in the thread** ([ADR 022](../decisions/022-comments-answered-in-thread.md)): what the user added to a goal after it opened — said to Orb, or in a comment on another post or goal — sits among the goal's comments by time as the user's comment, tagged "Said to Orb" or "From a comment" (a pill that opens that place); it has no Reply (`goal.FollowUps`). Orb answers every comment in that comment's thread, never as a new Feed post.
- **Internal links:** `orb://goal/<id>` and `orb://post/<id>`, as a Markdown link, a bare address or a LiteXML `a`, draw as a small pill (target or file icon, the link's words or the item's headline, ↗) that opens the goal among the Goals or the post in the Feed. When Orb opens or attaches another goal from a comment, its reply names it this way. The native fallback page leaves them as text. Every reply and review request goes to Orb, which picks any reviewer; there is no `@mention` picker.
- **Failures:** a change that fails shows a toast: "That didn't go through", or "Saved, but Orb didn't get it" when orbd saved the comment but could not hand it to Orb.

## Feed and Goals web shell (`ui/pages/feed/shell`)

**Attention model** ([ADR 023](../decisions/023-projects-layered-feed-and-search.md)):

- **Head.** The master list opens with a flat search field and a view menu (a dropdown, not chips).
  - **Search.** ⌘K or `/` focuses the field, Esc clears it, ↓ or Enter moves into the results. Free words match a post's or goal's document, comments, branches and requests. `project:`, `tag:`, `is:` and `kind:` narrow it (`ui/features/search`, `FeedBridge.Search`). A search looks through every view of the section and lists one Results group.
  - **Saving.** The bookmark ghost saves the search as a view. Saved views sit in the view menu under the built-in ones, with "Remove this view" for the one shown.
  - **Views.** The Feed has Inbox, Activity and Archived; the Goals have All goals and Archived.
- **Feed Inbox.** "Needs you" comes first, with its count and a `Warning` dot.
  - **What it holds.** Every pending comment ask, on any goal or post (`store.Decisions()`), oldest first, then blocking posts. A blocking post whose goal already has a question in the queue reads as a brief.
  - **Briefs** follow, pinned first, with an "N unread" note. A brief the user has not opened since it last changed carries a small `Info` dot before its headline.
  - **Activity** holds quiet and muted posts and lives only in the view menu.
  - **Empty.** When nothing waits and no brief exists, the Inbox says so in one line.
- **Decision rows and stage.** A question's row shows "Waiting on you", the question's first line, and its project mark with the goal or post it was asked on.
  - **The stage** shows the raised decision card, larger:
    - a pill to the goal or post (↗);
    - who asks and when;
    - the whole question as Markdown;
    - the literal command;
    - the choices: Orb's recommendation first in raised yellow with ⌘↵, the others with 1–9 keycaps (shown while ⌘ is held), a refusal with a `Danger` ✕;
    - "Discuss it there", which opens the goal.
  - **Choosing.** The row slides out and the toast says "Chose “…”" with Undo. The answer reaches Orb after five seconds, or at once if the page hides. The stage moves to the next question.
- **Goals list.** Goals are grouped by project.
  - **Group heads.** Each head shows the project's mark, its name, and "N need you · N in progress". The mark is the image the superagent found; without one, the glyph from `project.Glyphs` it chose, white (or ink on a light color) on the color it chose; without either, a quiet folder ([ADR 024](../decisions/024-agent-subscriptions-glyphs-folding.md)). Groups with a goal that needs the user come first, then the most recent. "No project" is last.
  - **Folding.** A project's head is a flat button with a chevron (`aria-expanded`); a click folds its goals away and out of keyboard navigation, and the head keeps its counts. Folds persist per viewer (`orb.goals.collapsed`).
  - **Reordering.** When rows change place (a pin, a new rank, a fold) each row and head springs from where it was to where it is (FLIP, `cubic-bezier(0.34, 1.32, 0.64, 1)`, 460 ms); the chevron turns on the same curve. Nothing moves under reduced motion.
  - **Goal rows** add up to two tag chips (a chip searches `tag:`). A post row's goal chip carries its project's mark.
- **Stage header.** A goal's header adds its project pill (searches `project:`) and its tag pills.
- **Live cards.** A goal's task results land on its one post as comments. The row's second line is the latest update. On reopening a post the user saw before, a thin `Info` line, "Since you last looked", marks where the new comments begin. Last-seen times and saved views are per-viewer conveniences in the web view's storage.

In the window, both the Feed and the Goals pages host one `*mygo.WebView` (`store.SurfaceView`) showing the embedded shell: plain HTML, CSS and JavaScript (`index.html`, `style.css`, `icons.js`, `i18n.js`, `render.js`, `flow.js`, `menu.js`, `app.js`) served by `mygo.SetFrontend(shell.Frontend())` at `mygo://localhost/`, with Orb's fonts under `fonts/`. It mirrors the native page above with richer interaction: selecting a passage offers "Comment" to quote it; `j`/`k` move through the list; `r` focuses the composer; the mermaid card draws flowcharts offline with a source toggle and copy.

- **Context menu (`menu.js`):** a right-click on a post or goal row, or on the open document, opens one small menu for that item instead of the browser's; a left-click still only selects. A post offers Open (when not already selected), Open goal (when it has one), Pin or Unpin, Mute or Unmute, and Copy headline. A goal offers Open, Copy headline, Copy branch and Copy worktree path, each only when it applies; the shell has no goal mute, so the menu offers none. Both end with Archive and Delete (not for a derived goal, which has no document); Delete asks first, Archive does not. Either one draws a line through the row's headline, slides the row out to the left and closes the gap (`leave` in `app.js`; skipped under reduced motion), then a toast says Archived or Deleted with Undo. An archived post leaves the Feed; an archived goal leaves the Goals and takes no new work. Both wait under the section's Archived chip, most recent first, where the menu offers Unarchive in place of Archive (and no pin or mute); Unarchive slides the row out without the line and puts it back in its section, with Undo. Items that do not apply are left out, never shown disabled. Esc, a click outside, scrolling, blur and resize close it; ↑/↓, Home/End and Enter move through it; it flips and clamps to stay 8 px inside the window. The native fallback page has no context menu: nothing in Orb wires MyGo's secondary-click menus yet.

- **No edge bars, washes or glows.** Attention never shows as a colored bar on any edge, a status-colored fill or border, or a halo; status colors mark dots and icons only (Sunbeam). In a set of cards, the one that waits on the user comes forward as Sunbeam's `Card` emphasis `focus` (the raised texture, a face gradient, a translucent edge and a highlight inside the top edge, on shadow level 3, from `--raised-*` and `--shadow-3`), and settled ones go `quiet` (the flat face, no hairline). The command an ask is about takes the same focus surface.
- **Workflow canvas (`flow.js`):** a goal's branches as Orb dispatched them, under **Workflow** with the "2 of 4 done" line. Orb sits on the left; each branch is a column right of the latest branch it flows from (its `dependsOn` and its parent), the rest beside Orb, and each column is ordered by where its branches come from. A node shows the agent's LobeHub mark and name ("Not assigned yet" before Orb picks one), the branch title, its line (`goal.Line`: why it waits, what it came to, or what it does), its status and "Try 2" on a retry. A branch that waits on the user, or failed, is the focus card; a running one is a plain card; done, queued and cancelled ones are quiet. Lines carry the work: ink with a moving dash into a branch that runs or waits on the user, faint and solid into a finished one, dashed while it waits, `Danger` into a failed one. The canvas spans the stage beyond the text column, centred, and scrolls sideways past that. New branches spring in (Sunbeam spring, staggered by column) the first time the window draws them; nodes already drawn stay still.
- **Progress strip and estimate (`entities/goal.Pace`):** under the heading, on both the canvas and the native list, a 4 px bar has one segment per state, sized by its count of branches: done (`Success`), running (ink), waiting, meaning queued or waiting on the user or others (`Border`), and failed (`Danger`). Cancelled branches are left out. Its tooltip counts them ("Done 3 · Running 1 · Waiting 1 · Failed 1"). While a branch runs, the goal's estimate ends the strip and a running node shows its own after its status. The estimate's tooltip says what it rests on. Go words every estimate (`goal.LeftText`, `ShellPace` and `ShellTask.Left`), and the shell asks for the Feed again each minute while the open goal has a running branch, so the estimate keeps up with the clock. The estimate rests on recorded times only. A branch starts when Orb added it or when the last branch it depends on finished, whichever is later, and a done branch's time runs from then to its last update. A running branch is estimated as the median time of finished branches minus its own elapsed time. The goal is estimated as elapsed × (1 − share) ÷ share, where share is (done + ½ running) ÷ branches. The goal estimate is never less than its slowest running branch. If no branch has finished, or a branch has already run longer than the median, a running branch counts as halfway and the text says it is rough ("Roughly 15m left" / "粗估还需 15 分钟"; otherwise "≈7m left" / "预计还需 7 分钟"). Estimates round so they claim no false precision: to the minute under ten minutes, to 5 minutes under an hour, then to the half hour; rough ones to 5 minutes, 15 minutes, then the hour. There is no estimate while nothing runs, or before a branch has run a minute, and nothing stands in for it: no "unknown" and no empty card. This follows DeepSeek Harness Timeline's task tree (`deepseek-ai/deepseek-harness`, `packages/experimental/timeline/src/client/TaskTree.tsx` and `Progress.tsx` at `da0d984`): its segmented done/active/pending/blocked bar, and its pace estimate, shown only while work runs. Orb's version differs in four ways. Branches carry no weights or subtasks, so each counts once. Running work earns half credit, so an estimate exists before the first branch finishes. Each running branch gets its own estimate from its finished siblings. The strip sits on the existing tree, not in a separate dock or sidebar.
- **Session page:** a node whose branch has a session opens it in place of the goal, read-only. The bar holds back (also Esc), the agent's mark, the branch title, the agent's name with the goal (which also goes back), and the branch status. Below, the present comes first at the bottom: Orb's latest instruction, the agent's plan, then that turn's thoughts (collapsed), tool calls (with their state; a changed file opens its diff, a call with output opens it), messages as Markdown and any permission it asked for with its answer. Earlier turns sit above, dimmed, for scrolling up into. The view stays pinned to the bottom while the agent streams unless the user scrolls up; entries update in place, so a selection or an open diff survives. There is no composer: the user talks to Orb on the goal.

- **Transport:** every read and change is `mygo.call("FeedBridge.<Method>")` — `Feed`, `GetDetail`, `PostComment`, `PostAnswer`, `AskReview`, `SetDelivery`, `SelectGoal`, `SelectPost`, `CopyText`, `OpenURL`, `GetThemeLang`, `GetContext`, `GetFocus`, `Asset`. The page never fetches orbd itself: its CSP sets `connect-src 'none'`, and orbd's `sameOrigin` check would refuse its POSTs.
- **Events from Go:** `theme:sync` (dark flag, language, and `theme.Tokens.CSS()` custom properties), `feed:focus` (the route's section, as kind `post` or `goal`, and the post or goal it names, if any; the shell remembers each section's selection), `surface:update` (after a reload), `context:sync` (a goal's branches changed). `session:update` (the goals' sessions whose state moved, so an open session page refetches). `GetContext` maps each session carrying a branch to its goal and branch title, so evidence and comments are named without naming agents, and lists the agents the canvas draws (name and LobeHub mark). `GetSession` returns one branch session for its page: status, activity, plan and timeline.
- **Errors:** the bridge returns only `not-delivered` or `failed`; the shell shows its own localized toast. Causes go to the log.
- **Assets:** images arrive as data URLs; dynamic HTML assets load in an `<iframe sandbox="allow-scripts">` from orbd's sandbox route, whose URL carries the token in its query. The token never appears as text.
- **What renders how (`render.js`):** every LiteXML block draws as DOM in the shell page itself, never through `innerHTML`. Only `<dynamic>` mounts a micro-frontend, in the sandboxed iframe above. A bare-text `p` goes through `markdown()`, the same DOM-only renderer as comments, so raw HTML in it stays text and only `http(s):`/`mailto:` links become links.
- **Copy:** the shell's `I18N` dictionary mirrors the `Feed*` keys in `ui/shared/copy` in `en` and `zh-Hans`; `shell_test.go` checks both languages have the same keys.

## Sidebar (`ui/widgets/sidebar`)

The sidebar is navigation only.
- **Rows.** One row per section: Orb (with its voice phase), **Feed**, **Goals** and **Triggers**.
- **The foot is the account** ([ADR 025](../decisions/025-astrafoundry-account-and-avatar-menu.md)): the avatar and name, or "Sign in" under a person glyph. The avatar is the profile picture, else the name's initials, else the glyph. It opens one menu (`ui.MenuBase`, Sunbeam panel) that holds:
  - the account: name and email; or, signed out, "AstraFoundry account" with "Everything works without an account." and Sign in as its one primary action; or Cancel while the browser round trip runs;
  - the rarely visited pages: Models, Plugins (with its count) and Settings;
  - Sign out, when signed in.
- **Status and shortcuts on the foot.** A failure shows in the header in `Danger`. While ⌘ is held, the foot shows ⌘ 5 6 7 for the pages in its menu. Memory has no page. The Feed and Goals rows count what waits on the user (`Store.FeedBadge`, `Store.GoalsBadge`) beside a `Warning` dot. No row folds, and no list some page already shows appears here; goals and their branches live in the Goals section. There is no per-agent "new task" button and no list of loose sessions; ⌘N focuses Orb's composer on Home. Sessions are not pages: a link to `/session/{id}` resolves to `/goals/{goal}`, the goal its branch serves.

## Keyboard

Every shortcut shows itself while ⌘ is held (after 300 ms, so a quick ⌘C never flashes them), as Sunbeam's `Kbd` keycaps beside what it presses (`kit.Hints`, `kit.Keys` over `sunbeam.Keys`), and nowhere else; letting go hides them.

- Window: ⌘1–⌘7 in order: Orb, Feed, Goals, Triggers, then the avatar menu's Models, Plugins and Settings (each row shows its keys in place of its count; the avatar shows ⌘ 5 6 7), ⌘N to type to Orb on Home, ⌘, Settings, ⌥Space to talk from any app (under the microphone), Esc to stop Orb speaking (on the stop button).
- Feed shell: ⌘↵ answers the pending decision with Orb's recommendation (keys on that choice), ⌘[ or Esc leaves an agent's session (keys by Back), `j`/`k` or ↑/↓ move through the list, `r` replies. The web view swallows key events, so the shell forwards the window's ⌘-keys (`FeedBridge.Shortcut`) and reports ⌘ held (`FeedBridge.HoldCmd`) so the sidebar shows its keys too; the window tells the shell when it shows hints (`keys:hints`).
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
  - Step body (6 steps): `Welcome` → `Microphone` (requests OS permission; if denied, **Open System Settings** opens the Microphone list with the settings guide under it, see below) → `Hearing` (the speech model, Qwen3-ASR 1.7B run by speech.cpp as Arion runs it: a card with the model and, by `State.SpeechModel`, a **Download · 2.0 GB** button, a progress bar with "Go on; it keeps downloading", a checking bar, ready, or the problem with **Try again**. When Arion is on this Mac its verified model is reused in place and the card says so; nothing downloads) → `Hands` (probes local agents, rows fading in as they are found, with enable switches) → `Speaking` (proactivity radio cards) → `Hello` (dependency health summary). Taking over other agents' setup is not a step: Orb offers it in the Feed afterwards.
  - Footer: `Back` ghost button on the left (after Welcome), `Continue` / `Skip` / `Start talking` primary button on the right.
