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

## Feed card anatomy (`ui/widgets/feed`)

Each unresolved `domain.FeedItem` renders as a flat `kit.Card` (14 DIP padding, 8 DIP vertical gap, `kit.Enter` transition):

1. **Header row:** 14 DIP kind icon (`t.Warning` for `needs-you`, `t.Muted` otherwise), `Source` in `Caption` `t.Muted`, and either a relative timestamp (`kit.Since`, tabular figures) or — on hover — a 22 DIP ghost dismiss (`X`) button.
2. **Title:** `Heading` weight 500 in `t.Text`, max 2 lines with ellipsis.
3. **Body (optional):** Short Markdown rendered via `kit.Markdown` in compact mode (`Body`).
4. **Actions row (optional):** Pill buttons (30 DIP tall, radius 15). For `needs-you` cards, the `Primary` action uses an ink fill (`t.Text` on `t.Canvas`) so yellow remains reserved for the Orb on the home screen; secondary actions use `t.FlatFace`.
5. **Card click:** If `SessionID` is set, clicking the card opens `/session/{id}`.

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
