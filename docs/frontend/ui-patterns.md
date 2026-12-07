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
5. **Click:** a post opens `/feed/{post}`; an item with a session opens `/session/{id}`.

## Feed page anatomy (`ui/pages/feed`)

A master-detail reader under the `Feed` title bar (blocking count with a `Warning` dot, ghost Refresh).

- **Master list (340 DIP, `t.Sidebar`):** a Posts/Goals segmented switch; for posts, filter chips All / Blocking / Deliverables / Watch / Ideas. Rows carry a 3 DIP rank bar (`Warning` blocking, `t.Text` worth a look, `t.Border` quiet; for goals, the status color), the kind icon and word, a tabular time (full date in the tooltip), a 2-line headline, a 1-line why (goals: each agent's progress), agent marks with names in the tooltip, a comment count, and on hover ghost pin/mute buttons. Muted posts sink to the end and fade.
- **Stage (640 DIP reading width):** kind, rank and goal pills (the goal pill opens the goal; its tooltip is the branch), pin/mute ghosts, the headline in Fraunces, agents and time, then the LiteXML document:
  - `why` as a bar-led strip, `takeaways` as a flat list, `section` with a `SectionTitle`, `p`/`ul`/`ol`, bordered `table`.
  - `codeblock` in a flat mono card with a copy ghost; `diff` as a stat pill (`+N`/`−N`, files, branch).
  - `chart` drawn from ChartSpec v1 (bar, line, area, pie, scatter) in ink and semantic colors, with values in the tooltip.
  - `mermaid` as a card with its source.
  - `details` as a disclosure; `steps` as a numbered list.
  - `ask` as option chips. The recommended option has a dot, with "Recommended" in its tooltip. Once answered, the chosen chip stays marked and the others stop taking clicks.
  - `evidence` as pills, "session title · #entries", that open the session; the touched files are in the tooltip.
- **Comments:** threads one level deep (Xiaohongshu style). A root comment shows avatar, author, role pill, time, the quoted passage (click to scroll to it), text, evidence and Reply; replies sit in a flat box indented under it. Agents comment as executor, reviewer or watcher.
- **Composer:** reply/quote context, the field ("Comment, or @mention an agent"; typing `@` opens the agent picker for `@claude`, `@codex`, `@cursor`, `@gemini`), an ink send button once there is text, and an outlined **Ask review** pill. Its tooltip says agents only review when asked. Without a mention, Orb names a ready agent not already behind the post (`Store.ReviewRequest`).
- **Failures:** a change that fails shows a toast: "That didn't go through", or "Saved, but the agent didn't get it" when orbd saved the comment but could not hand it to the agent.

## Feed web shell (`ui/pages/feed/shell`)

In the window, the feed page hosts one `*mygo.WebView` (`store.SurfaceView`) showing the embedded shell: plain HTML, CSS and JavaScript (`index.html`, `style.css`, `icons.js`, `i18n.js`, `render.js`, `app.js`) served by `mygo.SetFrontend(shell.Frontend())` at `mygo://localhost/`, with Orb's fonts under `fonts/`. It mirrors the native page above with richer interaction: selecting a passage offers "Comment" to quote it; `j`/`k` move through the list; `r` focuses the composer; the mermaid card draws flowcharts offline with a source toggle and copy.

- **Transport:** every read and change is `mygo.call("FeedBridge.<Method>")` — `Feed`, `GetDetail`, `PostComment`, `PostAnswer`, `AskReview`, `SetDelivery`, `OpenSession`, `SelectGoal`, `CopyText`, `OpenURL`, `GetThemeLang`, `GetContext`, `GetFocus`, `Asset`. The page never fetches orbd itself: its CSP sets `connect-src 'none'`, and orbd's `sameOrigin` check would refuse its POSTs.
- **Events from Go:** `theme:sync` (dark flag, language, and `theme.Tokens.CSS()` custom properties), `feed:focus` (the route's post or goal), `surface:update` (after a reload), `context:sync` (sessions or agents changed).
- **Errors:** the bridge returns only `not-delivered` or `failed`; the shell shows its own localized toast. Causes go to the log.
- **Assets:** images arrive as data URLs; dynamic HTML assets load in an `<iframe sandbox="allow-scripts">` from orbd's sandbox route, whose URL carries the token in its query. The token never appears as text.
- **Copy:** the shell's `I18N` dictionary mirrors the `Feed*` keys in `ui/shared/copy` in `en` and `zh-Hans`; `shell_test.go` checks both languages have the same keys.

## Session timeline anatomy (`ui/pages/session`)

1. **Header:** Draggable title bar with the agent's `Tile` (32 DIP), session title, agent name + mono `Cwd`, status mark + word, a ghost stop (`Square`) button while working or waiting, and a compact 28 DIP Orb toggle.
2. **Plan card (optional):** Flat `kit.Card` at the top of the scroll area with a `done/total` tabular counter and checkboxes (`completed` filled ink with check, `in_progress` ringed dot, `pending` border ring).
3. **Timeline entries (max width 760 DIP, auto-follows bottom unless scrolled up):**
   - `user`: Right-aligned flat bubble (`t.FlatFace`, radius 16). When `By == "orb"`, a small yellow dot and "Sent by Orb" caption sit above it.
   - `agent`: Left-aligned Markdown (`kit.Markdown`), streaming indicator on the last entry while working.
   - `thought`: Collapsible toggle with brain icon and chevron; shows 2 lines with ellipsis when collapsed.
   - `tool`: Single-line button row with kind icon, title, diff stats (`+N` green / `−N` red, or file count), and status icon (spinner, danger alert, or check). Expands inline to show file diffs (removed lines over added lines in `JetBrains Mono`) and mono output (max 24 lines).
   - `permission`: Raised `sunbeam.Panel` while pending (`Warning` hand icon, title, mono detail, `PrimaryButton` for first `allow_once`, `GhostButton` for reject, `Button` for others). Collapses to a quiet flat row once answered.
   - `status`: Centered `Caption` label between two 1 DIP `t.Border` lines.
4. **Direct composer:** `widgets/composer` with `NoMic: true`, sending prompts directly to `store.Orb.Prompt(id, text)`.

## Onboarding anatomy (`ui/pages/onboarding`)

Standalone non-resizable 840 × 560 window with `TitleBarHidden`:

- **Left art pane (320 DIP):** Motion-blurred night-sky photograph (`ui/shared/assets/night.jpg`), bottom ink scrim gradient, and the Orb (132 DIP) rendered in dark scheme (`sunbeam.Scheme(c, true, ...)`) as the single solid focal surface. The Orb responds live: it wakes when microphone permission is granted and grows a moon for each ready, enabled agent found on the Hands step.
- **Right content pane (grow, 44 DIP inset, 420 DIP content width):**
  - Top bar (draggable): animated progress stepper pills on the left, `EN` / `中文` segmented language switch on the right.
  - Step body (6 steps): `Welcome` → `Microphone` (requests OS permission, or opens System Settings if denied) → `Hands` (probes local agents with staggered spring entrance and enable switches) → `Borrow` (scans and selects other agents' MCP/skills/rules) → `Speaking` (proactivity radio cards) → `Hello` (dependency health summary).
  - Footer: `Back` ghost button on the left (after Welcome), `Continue` / `Skip` / `Borrow · N` / `Start talking` primary button on the right.
