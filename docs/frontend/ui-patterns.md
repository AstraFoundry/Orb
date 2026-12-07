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
- **Goals and branch tasks (`entities/goal.Mark` and `TaskMark`):** the same vocabulary, plus a dashed ring in `t.Muted` for a queued branch and a short `t.Faint` bar for a cancelled one. Words come from `goal.Status` and `goal.TaskWord`. No agent mark appears beside a goal or branch ([ADR 010](../decisions/010-superagent-owned-goals.md)).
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
- Left-aligned with 20 × 16 DIP padding inside a flat card or column. Used for an empty feed, empty skills, empty triggers, empty facts, empty borrowables, and an empty session.

## Feed rail anatomy (`ui/widgets/feed`)

Home's right rail previews `store.FeedCards()`: each post, carrying the decisions of the feed items it covers (same topic `feed:{id}`, same trigger, or a session of its goal), then the feed items no post covers. Blocking first, then worth a look, then quiet; muted posts stay out. The header is the `Feed` title, the card count, and a ghost `ArrowUpRight` button (tooltip "Open Feed") to `/feed`.

Each card is a flat `kit.Card` (14 DIP padding, `kit.Enter` transition):

1. **Header row:** a 6 DIP `Warning` dot when blocking, the lead agent's mark (or the kind icon), the post kind or item source in `Caption` `t.Muted`, and a relative time — or, for a bare item on hover, a ghost dismiss (`X`).
2. **Headline:** `Heading` weight 500, max 2 lines.
3. **Why:** the post's `<why>` (or first takeaway), one line in `t.Muted`.
4. **Actions and comments (optional):** pill buttons 28 DIP tall. A decision that waits on the user is in ink, since yellow is reserved for the Orb on Home: the primary action filled (`t.Text` on `t.Canvas`), the others outlined. Other actions use `t.FlatFace`. A comment count pill sits at the end, its tooltip the full count.
5. **Click:** a post opens `/feed/{post}`; an item about work Orb handed off opens the goal its branch serves, and names that goal as its source instead of the agent.

## Feed page anatomy (`ui/pages/feed`)

A master-detail reader under the `Feed` title bar (blocking count with a `Warning` dot, ghost Refresh).

- **Master list (340 DIP, `t.Sidebar`):** a Posts/Goals segmented switch; for posts, filter chips All / Blocking / Deliverables / Watch / Ideas. Rows carry a 3 DIP rank bar (`Warning` blocking, `t.Text` worth a look, `t.Border` quiet; for goals, the status color), the kind icon and word, a tabular time (full date in the tooltip), a 2-line headline, a 1-line why (goals: the branch that needs the user, or "2 of 5 done"), the post's goal, a comment count, and on hover ghost pin/mute buttons. Muted posts sink to the end and fade.
- **Stage (640 DIP reading width):** kind, rank and goal pills (the goal pill opens the goal; its tooltip is the branch), pin/mute ghosts, the headline in Fraunces, progress (goals) and time, then the LiteXML document:
  - `why` as a bar-led strip, `takeaways` as a flat list, `section` with a `SectionTitle`, `p`/`ul`/`ol`, bordered `table`.
  - `codeblock` in a flat mono card with a copy ghost; `diff` as a stat pill (`+N`/`−N`, files, branch).
  - `chart` drawn from ChartSpec v1 (bar, line, area, pie, scatter) in ink and semantic colors, with values in the tooltip.
  - `mermaid` as a card with its source.
  - `details` as a disclosure; `steps` as a numbered list.
  - `ask` as option chips. The recommended option has a dot, with "Recommended" in its tooltip. Once answered, the chosen chip stays marked and the others stop taking clicks.
  - `evidence` as pills, "branch title · #entries", that open the goal the branch serves; the touched files are in the tooltip.
  - A goal then lists its **Branches** (status mark, title, what it is doing or what it came to, its git branch; a branch's own branches indented under it, status word at the right) and **You asked** (the requests Orb folded into the goal, quoted, with when).
- **Comments:** threads one level deep (Xiaohongshu style). A root comment shows avatar, author, role pill, time, the quoted passage (click to scroll to it), text, evidence and Reply; replies sit in a flat box indented under it. Work Orb handed off comments as executor, reviewer or watcher, authored "Orb · <branch title>" with Orb's own avatar; the agent behind it is never named.
- **Composer:** reply/quote context, the field ("Reply to Orb"), an ink send button once there is text, and an outlined **Ask review** pill. Its tooltip says reviews only run when asked. Every reply and review request goes to Orb, which picks any reviewer; there is no `@mention` picker.
- **Failures:** a change that fails shows a toast: "That didn't go through", or "Saved, but Orb didn't get it" when orbd saved the comment but could not hand it to Orb.

## Feed web shell (`ui/pages/feed/shell`)

In the window, the feed page hosts one `*mygo.WebView` (`store.SurfaceView`) showing the embedded shell: plain HTML, CSS and JavaScript (`index.html`, `style.css`, `icons.js`, `i18n.js`, `render.js`, `app.js`) served by `mygo.SetFrontend(shell.Frontend())` at `mygo://localhost/`, with Orb's fonts under `fonts/`. It mirrors the native page above with richer interaction: selecting a passage offers "Comment" to quote it; `j`/`k` move through the list; `r` focuses the composer; the mermaid card draws flowcharts offline with a source toggle and copy.

- **Transport:** every read and change is `mygo.call("FeedBridge.<Method>")` — `Feed`, `GetDetail`, `PostComment`, `PostAnswer`, `AskReview`, `SetDelivery`, `SelectGoal`, `CopyText`, `OpenURL`, `GetThemeLang`, `GetContext`, `GetFocus`, `Asset`. The page never fetches orbd itself: its CSP sets `connect-src 'none'`, and orbd's `sameOrigin` check would refuse its POSTs.
- **Events from Go:** `theme:sync` (dark flag, language, and `theme.Tokens.CSS()` custom properties), `feed:focus` (the route's post or goal), `surface:update` (after a reload), `context:sync` (a goal's branches changed). `GetContext` maps each session carrying a branch to its goal and branch title, so evidence and comments can be named without naming agents.
- **Errors:** the bridge returns only `not-delivered` or `failed`; the shell shows its own localized toast. Causes go to the log.
- **Assets:** images arrive as data URLs; dynamic HTML assets load in an `<iframe sandbox="allow-scripts">` from orbd's sandbox route, whose URL carries the token in its query. The token never appears as text.
- **Copy:** the shell's `I18N` dictionary mirrors the `Feed*` keys in `ui/shared/copy` in `en` and `zh-Hans`; `shell_test.go` checks both languages have the same keys.

## Sidebar goals (`ui/widgets/sidebar`)

The **Goals** section lists the goals Orb's superagent opened, most urgent first (`Store.Goals()`), at most six before "Show more". A row is the goal's status mark, its title, and a tabular `done/total`; the tooltip says what matters now (`goal.Now`). Clicking opens `/feed/goal/{id}` and unfolds the goal's branches: status mark, title, and under it what the branch is doing (or, when it needs the user or failed, that word first); settled branches drop the second line and fade. Branches of branches sit 14 DIP further in. There is no per-agent "new task" button and no list of loose sessions; ⌘N focuses Orb's composer on Home. Sessions are not pages: a link to `/session/{id}` resolves to the goal its branch serves.

## Onboarding anatomy (`ui/pages/onboarding`)

Standalone non-resizable 840 × 560 window with `TitleBarHidden`:

- **Left art pane (320 DIP):** Motion-blurred night-sky photograph (`ui/shared/assets/night.jpg`), bottom ink scrim gradient, and the Orb (132 DIP) rendered in dark scheme (`sunbeam.Scheme(c, true, ...)`) as the single solid focal surface. The Orb responds live: it wakes when microphone permission is granted and grows a moon for each ready, enabled agent found on the Hands step.
- **Right content pane (grow, 44 DIP inset, 420 DIP content width):**
  - Top bar (draggable): animated progress stepper pills on the left, `EN` / `中文` segmented language switch on the right.
  - Step body (6 steps): `Welcome` → `Microphone` (requests OS permission, or opens System Settings if denied) → `Hands` (probes local agents with staggered spring entrance and enable switches) → `Borrow` (scans and selects other agents' MCP/skills/rules) → `Speaking` (proactivity radio cards) → `Hello` (dependency health summary).
  - Footer: `Back` ghost button on the left (after Welcome), `Continue` / `Skip` / `Borrow · N` / `Start talking` primary button on the right.
