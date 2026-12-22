# Settings Information Architecture

> Architecture and design specification for Orb's redesigned Settings experience.
> Synthesizes internal codebase audits, a static bundle inspection of `/Applications/Muse.app` v18.2, reference implementations (`~/code/Arion`, Orca, Lody), and desktop UX guidelines (Apple macOS HIG, NN/g, Baymard, W3C WAI-ARIA APG).

---

## 1. Executive Summary

### Why the current Settings page fails

Orb's existing `apps/desktop/ui/pages/settings/` renders **~25+ controls across 7 heterogeneous groups** in a single `MaxWidth(760)` scrolling column (`kit.Page` + `ui.Scroll`) with no directory, tabs, or search:

1. **Flat single-scroll wall.** Reaching `Status` (`health`) or `Hands` (`agents`) requires scrolling past `Computer use`, `Voice protection`, the tall `Appearance` preview card, and up to 6 `Starter prompts` rows.
2. **Untitled grab-bag at the top.** `Language`, `Speaking up`, `Agent permissions`, `Self-improvement`, and `Default folder` sit together in an untitled card, mixing general app preferences, agent autonomy, and safety permissions.
3. **Fragmented configuration mental model.** `Models` (`/models`), `Plugins / Skills / Connectors` (`/plugins`), `Account`, and `Settings` (`/settings`) are reachable only from the bottom-left avatar popup (`widgets/sidebar/account.go`), with zero cross-links inside Settings (for example, `Status` reports `Hearing: Not ready` with no link to `/models`).
4. **Inconsistent hint and disclosure placement.** Explanations appear inline under some labels (`Proactivity`, `ComputerScreen`, `VoiceGuard` prompts), behind `kit.Hint` info icons on others (`Approval`, `SelfImprove`, `AppearanceColor`, `AppearanceMood`, `AppearanceLively`), and between label and switch for `GuardPrompt`.
5. **No search and incomplete deep-linking.** Users cannot search settings. The `go_to` tool reveals only 4 of 7 sections (`computer_use`, `voice_protection`, `agents`, `health`), omitting `appearance`, `suggestions`, and top-level preferences.
6. **Missing macOS integration and `Esc` exit.** `⌘,` is wired only via `root.Shortcut(ui.Cmd, ui.KeyComma)` — there is no native app-menu `Settings…` item or tray `Settings` item, and `Esc` does not exit Settings.
7. **Brittle coordinate-based tests.** `computer_test.go` (`ClickAt(600, 169)`) and `voiceguard_test.go` (`ClickAt(724, 52)`, `ClickAt(724, 108)`) depend on fixed row coordinates.

### Design thesis

Combine four proven patterns into one native, Sunbeam-compliant experience:

- **Muse's domain coverage** (adapted to Orb's real surface): give core AI, voice, computer use, permissions, plugins/connectors, and external agents clear first-class destinations rather than burying them behind an avatar menu.
- **Linear's sidebar-replacement mode**: clicking Settings (`⌘,`) replaces the main workspace sidebar in place inside the 1240 × 800 main window (preserving the 248 DIP rail and top-right docked Orb), anchored by a sticky `← Back` control that restores the exact prior route.
- **Orca's scored CJK-aware search**: place a compact search field directly below `← Back` that ranks section titles, entry titles, descriptions, and cross-locale EN + zh-Hans keywords, jumping straight to the matching section and flashing the target anchor row.
- **Apple macOS HIG / NN/g chunking**: organize 10 top-level destinations into **4 semantic groups** (2–4 items each) with short headers, dual-cue active rows, progressive disclosure for dependent controls, and a pinned Account footer.

---

## 2. Reference Comparison

Findings come from four independent sources: Orb's codebase (`apps/desktop/ui`), `~/code/Arion` and `.workspace/refs/` (`orca`, `Lody`), a read-only static inspection of `/Applications/Muse.app` v18.2 (`com.meta.endo`, build `1143315753`), and external desktop UX standards.

| Dimension | Orb (Proposed) | Muse.app v18.2 (Observed) | Arion (`~/code/Arion`) | Orca (`.workspace/refs/orca`) | Lody (`.workspace/refs/Lody`) |
| --- | --- | --- | --- | --- | --- |
| **Window model** | Sidebar replacement inside main window (1240 × 800 default, 960 × 620 min) | Separate native window (`HatchSettingsWindowController`); web fallback modal (`≥800 × 600`) | Dedicated Settings window (`760 × 560` DIP) | Sidebar replacement inside main workspace | Embedded workspace settings view |
| **Sidebar width** | **248 DIP** (matches `theme.SidebarWidth` so rail never jumps) | `w-56` (**224 px**) in web fallback; native window width unknown | **210 DIP** | Fixed replacement rail | Fixed grouped rail |
| **Grouping & item count** | **4 named groups / 10 items** + pinned Account footer | **Flat list / 18 tabs**, no headers or dividers + pinned `Log out` footer | **Flat list / 11 items**, no headers + pinned `Account` card | Grouped `NavGroup[]` of `NavSection[]` | Purpose-based groups (headerless Personal, Workspace, Agent, Usage & billing, headerless About) |
| **Global settings search** | **Yes** — sticky `Search settings…` (`⌘F`), Orca-ported scoring + CJK/cross-locale | **No** (only 3 in-page fields: Connectors, Vault, Internal debug tools) | **No** | **Yes** — replaces nav list on query, first result auto-selected, highlighted matches | No global sidebar search |
| **Back / exit affordance** | Sticky **`← Back`** (`⌘[` / progressive `Esc`) + `⌘,` | Desktop: top-right `28 px` circular `×`; mobile: header `Back` | Sub-page `ChevronLeft` `Back` header (`Model`, `Memory`, `About`) | Top `ArrowLeft` back button | In-page `parent` subpage back row |
| **Sub-page handling** | Existing sub-routes (`/plugins/{id}`) + unified anchor reveal inside `/settings/*` | Nested routes (`keyboard-shortcuts` under `general`; `trusted-network` under `general`) | Drill-down sub-pages inside `Model`, `Memory`, `About` | `targetId` anchor scroll & highlight | `parent?: SettingsTabId` keeps parent nav item highlighted |
| **Data-driven catalog** | `features/settingsnav` single source of truth + parity tests | `kTt` enum + JSX `DA` list (order diverges slightly on mobile `sv` vs `iv`) | `sections` slice (`sections.go`) + `sections_test.go` parity guard | Typed `NavGroup[]` + `SettingsSearchEntry` cache | `settings-tabs.tsx` table |
| **Shared libs / notes** | `sunbeam` MyGo `v0.2.1-0.20261209035627-f51f43945ca3`, `mygo v0.8.3` | Swift/AppKit/SwiftUI/WebKit + Vite/Rolldown React (`hatch/index.html`, 47 MB) | Older `sunbeam` (`v0.0.0-20261111071340-da15d346be1a`), `mygo v0.8.3` | Electron/React reference | React component reference |

### Industry consensus behind the taxonomy

Across **Linear**, **Raycast**, **Cursor**, **VS Code**, **Obsidian**, **Discord**, **Slack**, **Notion**, **Arc**, **Claude Desktop**, **Wispr Flow**, and **Superwhisper**:

- **Sidebar replacement** (Linear) is preferred over a modal when settings include rich multi-tab pages (`Models`, `Plugins`), live permissions, and deep configuration tables.
- **Chunking mandatory above 8–10 items** (NN/g progressive disclosure, Miller's Law caveat): group into **3–4 semantic groups** of **2–5 items**, capped at **2 levels** of navigation depth.
- **Separate personal/daily from system/developer**: Claude Desktop isolates consumer extensions from developer config; Superwhisper separates *Essential* from collapsible *Advanced*; Slack/Notion draw a clear line between Personal and Workspace.
- **Voice-first promotion**: Wispr Flow and Superwhisper surface microphone, voice, and hotkey controls near the top rather than burying them under `Advanced`.
- **Single scanning axis & recognition over recall** (Baymard, NN/g): left label (+ concise muted helper text only when consequence is non-obvious), right-aligned control, live inline state (permission status, active model readiness, voiceprint count), and instant apply without mystery `Save` buttons unless batch/safety-gated.

---

## 3. Final Orb Settings Information Architecture

The taxonomy has **4 groups** and **10 sections** — every item maps to real, implemented Orb settings or existing sibling config pages (`/models`, `/plugins`). No placeholder or unimplemented tabs are added.

```mermaid
flowchart TB
    Back["Sticky header: ← Back + Search settings… (⌘F)"]
    Back --> G1["Group 1: Preferences / 偏好"]
    Back --> G2["Group 2: Voice & AI / 语音与模型"]
    Back --> G3["Group 3: Permissions & Tools / 权限与工具"]
    Back --> G4["Group 4: System / 系统"]
    G1 --> S1["General (/settings/general)"]
    G1 --> S2["Appearance (/settings/appearance)"]
    G1 --> S3["Behavior (/settings/behavior)"]
    G2 --> S4["Voice (/settings/voice)"]
    G2 --> S5["Models (/models)"]
    G3 --> S6["Computer use (/settings/computer)"]
    G3 --> S7["Permissions (/settings/permissions)"]
    G3 --> S8["Plugins (/plugins)"]
    G3 --> S9["Hands (/settings/agents)"]
    G4 --> S10["Status (/settings/status)"]
    G4 -.footer.-> Acc["Pinned Account footer"]
```

### Groups and sections

All icons come from vendored Lucide SVGs in `apps/desktop/ui/shared/icons/svg/` (verified present).

| Group | # | Section ID | Route | Icon | EN Label | zh-Hans Label | Controls & Contents |
| --- | --- | --- | --- | --- | --- | --- | --- |
| **Preferences** / `偏好` | 1 | `general` | `/settings/general` | `icons.SlidersHorizontal` | **General** | 通用 | Language (`settings.language`: EN / 简体中文), Default folder (`settings.workspace`, mono `TextInput`), **Keyboard shortcuts** reference table (`Settings ⌘,`, `Search ⌘F`, `Back ⌘[`, `Switch section ⌘1–⌘7`, `New prompt ⌘N`, `Voice hold`, `Stop/Close Esc`). |
| | 2 | `appearance` | `/settings/appearance` | `icons.Palette` | **Appearance** | 外观 | Live `orb.Figure` preview (88 DIP, click cycles gestures), Reset ghost action, Color swatches (`appearance.default` + `orbstyle.Swatches`), Theme selector (shown only when `len(State.Themes) > 0`), Material (`ceramic`/`glass`/`pearl`/`metal`/`clay`), Eyes (`capsule`/`round`/`visor`/`none`), Resting mood (18 `orb.mood.*` presets), Liveliness (`calm`/`natural`/`bright`). |
| | 3 | `behavior` | `/settings/behavior` | `icons.Sparkles` | **Behavior** | 行为 | Speaking up / proactivity (`quiet`/`balanced`/`eager`), Self-improvement (`off`/`ask`/`auto`, with voice safety rule: voice can only lower), **Starter prompts** (`suggestions` anchor: up to 6 editable prompt rows, Save/Remove, Add row, Reset). |
| **Voice & AI** / `语音与模型` | 4 | `voice` | `/settings/voice` | `icons.Mic` | **Voice** | 语音 | **Voice protection** (`voice_protection` anchor): error/retry & busy/cancel rows, Require a wake phrase (`guard.wake`), Only trusted voices (`guard.restricted`), dynamic Voiceprint rows (trust switch + remove trash), missing-trusted warning, Record/Close mic action. Cross-link → **Configure models** (`/models`). |
| | 5 | `models` | `/models` | `icons.Cpu` | **Models** | 模型 | Existing `pages/models` page (4 segmented tabs: `LLM`, `ASR`, `TTS`, `Realtime`), hosted directly inside the Settings navigation chrome so users move seamlessly between Voice, Models, and Status. |
| **Permissions & Tools** / `权限与工具` | 6 | `computer` | `/settings/computer` | `icons.Hand` | **Computer use** | 电脑使用 | `computer_use` anchor: macOS Screen Recording & Accessibility grant rows (`Open System Settings` guide trigger or `Granted`), unbundled notice fallback, Computer control master switch + progressive disclosure (`More`/`Less`): Automatically approve navigation, Share active window images with the voice model (when `Visual == "live"`), Screen viewing (`off`/`on-demand`/`live`), Action speed (`slow`/`balanced`/`fast`), Allow scrolling without asking (when `!AutoNavigation`), guide failure message. |
| | 7 | `permissions` | `/settings/permissions` | `icons.ShieldCheck` | **Permissions** | 权限 | `approval` anchor: Agent permissions (`approval.ask` Always ask / `approval.reads` Allow reads). Cross-links → **Open computer use** (`/settings/computer`), **Manage voice protection** (`/settings/voice`), **Manage plugins & connectors** (`/plugins`). |
| | 8 | `plugins` | `/plugins` | `icons.Puzzle` | **Plugins** | 插件 | Existing `pages/plugins` page (3 segmented tabs: `Plugins`, `Skills`, `Connectors`/MCP) and `/plugins/{id}` detail subpage with JSON-Schema `settingsForm`, hosted inside the Settings navigation chrome. |
| | 9 | `agents` | `/settings/agents` | `icons.Bot` | **Hands** | 外部助手 | `agents` anchor: detected external coding agents (`agent.Tile`, name, dot status/version, enable switch when `AgentReady`), footer `Check again` (`Orb.ProbeAgents`). *Note: `zh-Hans` uses `外部助手` instead of `助手` to stay distinct from `Agent permissions` (`助手权限`).* |
| **System** / `系统` | 10 | `status` | `/settings/status` | `icons.Activity` | **Status** | 状态 | `health` anchor: 4 read-only readiness rows (`Microphone`, `Hearing`, `Thinking`, `Voice` with icon, detail, status dot + `ready`/`preparing`/`not-ready`/`unavailable`). Cross-link → **Configure models** (`/models`) when Hearing, Thinking, or Voice needs attention. |

### Pinned Account footer

The bottom of the replaced Settings sidebar pins an **Account** footer card (modeled after Arion's `card: true` footer item and Muse's pinned footer slot), preserving Orb's existing `widgets/sidebar/account.go` state (avatar, display name, email/status, `Sign in` / `Cancel` / `Sign out`). Signing out or account actions stay accessible without consuming a top-level Settings category.

### Cross-links inside Settings

To eliminate Orb's previous silos without violating FSD rules (`pages/settings` must not import `pages/models` or `pages/plugins`):

- **Voice** links to `/models` (`Configure models` / `配置模型`).
- **Status** links to `/models` (`Configure models` / `配置模型`) for model/hearing/voice readiness.
- **Permissions** links to `/settings/computer` (`Open computer use` / `打开电脑使用`), `/settings/voice` (`Manage voice protection` / `管理语音抗干扰`), and `/plugins` (`Manage plugins & connectors` / `管理插件与连接器`).

All cross-links invoke the injected `Navigate(path string)` callback routed by `ui/app`.

### Legacy `go_to` and route alias mapping

`features/settingsnav.ResolveSection(raw string) (sectionID, anchorID string)` normalizes both canonical routes and legacy `go_to` / deep-link targets so existing agent tools and `TestGoToSettingsGroup` continue to resolve deterministically:

| Raw input (`raw`) | Resolved `sectionID` | Resolved `anchorID` | Notes |
| --- | --- | --- | --- |
| `""` / `"general"` | `"general"` | `""` | Default Settings landing section |
| `"appearance"` | `"appearance"` | `""` | Previously unrevealable |
| `"behavior"` | `"behavior"` | `""` | New canonical section |
| `"suggestions"` | `"behavior"` | `"suggestions"` | Previously unrevealable; jumps to Starter prompts card |
| `"voice"` | `"voice"` | `""` | New canonical section |
| `"voice_protection"` | `"voice"` | `"voice_protection"` | Legacy `go_to` alias preserved |
| `"models"` | `"models"` | `""` | Navigates to `/models` inside Settings chrome |
| `"computer"` | `"computer"` | `""` | New canonical section |
| `"computer_use"` | `"computer"` | `"computer_use"` | Legacy `go_to` alias preserved |
| `"permissions"` | `"permissions"` | `""` | New canonical section |
| `"approval"` | `"permissions"` | `"approval"` | Jumps to Agent permissions card |
| `"plugins"` | `"plugins"` | `""` | Navigates to `/plugins` inside Settings chrome |
| `"agents"` | `"agents"` | `""` | Legacy `go_to` alias preserved |
| `"hands"` | `"agents"` | `"agents"` | Natural synonym alias |
| `"status"` | `"status"` | `""` | New canonical section |
| `"health"` | `"status"` | `"health"` | Legacy `go_to` alias preserved |

### Planned package layout (FSD-compliant)

- `apps/desktop/ui/shared/copy/settingsnav.go` — EN + zh-Hans copy keys for chrome, groups, sections, shortcuts reference, cross-links, and search entry labels (`parity_test.go` guarded).
- `apps/desktop/ui/features/settingsnav/` — imports only `shared/*`, `features/search`, and Go stdlib:
  - `catalog.go` — `Group`, `Section`, `Entry`, `Groups()`, `Sections()`, `Entries()`, `FindSection`, `ResolveSection`, `IsSettingsRoute`, `ActiveSectionForPath`.
  - `search.go` — `Result`, `Search(query string, lang copy.Lang) []Result`.
  - `catalog_test.go` / `search_test.go` — parity guards modeled after Arion's `sections_test.go` (unique IDs, valid icons, non-empty EN + zh-Hans titles, alias resolution) and ranking/CJK/cross-locale search tests.

---

## 4. Navigation Chrome & Interaction Contracts

### Replaced sidebar mode

When `settingsnav.IsSettingsRoute(path)` is true (`/settings`, `/settings/*`, `/models`, `/models/*`, `/plugins`, `/plugins/*`), `widgets/sidebar` swaps its primary workspace navigation list for the **Settings sidebar** inside the same **248 DIP** rail (`theme.SidebarWidth`):

1. **Spatial stability.** Keeping the rail at 248 DIP with the same 1 DIP `t.Border` edge and top-right docked Orb (`theme.DockOrb = 26 DIP`, `theme.DockReserve = 54 DIP`) prevents layout jump when entering or exiting Settings (preserving `TestOrbDocksAwayFromHome`).
2. **Sticky top chrome** (stays fixed while the section list scrolls):
   - **`← Back`** button (`icons.ArrowLeft`, secondary quiet styling + subtle hover state, tooltip `⌘[`).
   - **`Search settings…`** field (32 DIP height, leading `icons.Search`, trailing static `⌘F` hint when empty and unfocused, inline clear `icons.X` button when non-empty).
3. **Directory body** (scrollable independently from the detail pane):
   - When the search query is empty: 4 named groups with compact headers and 10 section rows (with optional readiness/attention dot via `kit.Dot` or Arion-style `AttentionDot`, e.g., when macOS permissions are missing or a model/voice component is not ready).
   - When the search query is non-empty: search results **replace** the group list in place (Orca pattern), with the first result pre-selected so `Return` jumps immediately.
4. **Pinned footer**: Account card (unchanged capability: Sign in / Cancel / Sign out, identity summary).

### Keyboard & shortcut contract

| Shortcut | Context | Action |
| --- | --- | --- |
| `⌘,` | Outside Settings | Enter Settings (restores last visited section or `/settings/general`), storing `priorPath` |
| `⌘,` | Inside Settings | Toggle back to `priorPath` (Linear-style mode exit) |
| `⌘F` / `⌥⌘F` | Inside Settings | Focus and select the `Search settings…` input immediately |
| `⌘[` | Inside Settings (no nested sub-page) | Return to `priorPath` |
| `⌘[` | Inside nested sub-page (e.g., `/plugins/{id}`) | Step back one level to parent (`/plugins`) first (keeps `kit.SubPage` contract) |
| `↑` / `↓` | Search input or directory focused | Move active highlight through search results (when searching) or section rows |
| `Enter` / `Return` | Search results or section row focused | Activate highlighted item; if from search, navigate to `section.Route`, scroll to `entry.AnchorID`, and trigger highlight flash |
| `Esc` (progressive, W3C APG) | 1. Popover / menu / dialog open | Close transient overlay; keep focus in Settings / search |
| | 2. Search query non-empty | Clear search query, restore unfiltered 4-group directory |
| | 3. Search empty & inside Settings | Exit Settings back to `priorPath` (never discard unsaved dirty text edits silently; honor existing sub-page/edit guards) |
| `⌘1`–`⌘4` | Anywhere | Jump directly to `/` (`Home`), `/feed`, `/goals`, `/triggers` (exits Settings cleanly) |
| `⌘5` | Anywhere | Open `/models` (inside Settings chrome) |
| `⌘6` | Anywhere | Open `/plugins` (inside Settings chrome) |
| `⌘7` | Anywhere | Open `/settings` (inside Settings chrome) |
| `⌘N` | Anywhere | Jump to Home and focus composer |

**Compatibility note (`TestShortcutHints`):** holding `⌘` for 300 ms must continue revealing `kit.Hints` with keys `1`, `3`, `4`, `7`, `N`, `⌥`, `Space`. The `⌘5` / `⌘6` / `⌘7` numeric mapping remains unchanged so existing keyboard muscle memory and avatar-menu tests stay green.

### Prior route preservation

`ui/app.App` tracks the last non-Settings route (`priorPath`, defaulting to `"/"`):

- Navigating from a non-Settings route (e.g., `/goals/{id}` or `/feed`) to any route where `IsSettingsRoute(path)` is true records `priorPath`.
- Switching between sections inside Settings (`/settings/general` → `/models` → `/plugins` → `/settings/status`) **never overwrites** `priorPath`.
- Clicking **`← Back`**, pressing `⌘[`, or completing progressive `Esc` navigates directly back to `priorPath` (preserving the user's workspace context; route transitions use `theme.Page`, 320 ms `EaseOut`).
- Deep-links entered at startup without a prior route fall back cleanly to `"/"`.

### Active-row state and sub-pages

- `ActiveSectionForPath(path)` maps `/settings/{id}` via `ResolveSection`, `/models*` → `"models"`, and `/plugins*` → `"plugins"`.
- Nested plugin detail pages (`/plugins/{id}`) keep the **Plugins** sidebar item highlighted (Lody `parent` mapping pattern) while the detail pane displays the existing `kit.SubPage` back header.

---

## 5. Search Specification

Ported directly from Orca's `.workspace/refs/orca/src/renderer/src/components/settings/search/settings-search.ts` (cited per `CLAUDE.md` rule 5), adapted to Go in `ui/features/settingsnav/search.go`.

### Ranking tiers

Each indexed `Entry` is scored against the normalized query using the highest matching tier; ties preserve catalog order:

| Tier | Exact | Prefix | Substring | Notes |
| --- | :---: | :---: | :---: | --- |
| **Section title** (`PANE_TITLE_SCORE`) | `900` | `850` | `800` | Matches the parent section's title (e.g., `"Voice"` / `"语音"`) |
| **Entry title** (`ENTRY_TITLE_SCORE`) | `700` | `650` | `600` | Matches the individual setting label (e.g., `"Wake phrase"` / `"唤醒词"`) |
| **Description / hint** (`DESCRIPTION_SCORE`) | `500` | `450` | `400` | Matches concise helper/tooltip text |
| **Keywords** (`KEYWORD_SCORE`) | `300` | `250` | `200` | Matches cross-locale EN + zh-Hans synonym tags |
| **All-words fallback** (`ALL_WORDS_SCORE`) | — | — | `100` | Fires when every token matches somewhere across the entry's combined fields |

Guardrails (ported verbatim from Orca):

- `SETTINGS_SEARCH_QUERY_MAX_BYTES = 2048` (2 KiB query cap).
- `SETTINGS_SEARCH_NO_MATCH_SCORE = 0` (filtered out).
- `SETTINGS_SEARCH_EMPTY_QUERY_SCORE = 1` (returns unfiltered directory when empty).
- `SETTINGS_SEARCH_ALL_WORDS_MAX_TOKENS = 8` (disables multi-word fallback beyond 8 distinct tokens).
- `SETTINGS_SEARCH_PREFIX_MIN_LENGTH = 3` (Latin tokens shorter than 3 chars must equal a full word so `"on us"` cannot accidentally match `"optional"` or `"status"`).

### Unicode and CJK folding

1. **Fast path:** pure ASCII text is lowercased directly.
2. **Unicode path:** normalize to **NFD**, strip combining diacritics (`\u0300–\u036f`), lowercase, fold Turkish `ı → i`, then re-compose to **NFC** if non-ASCII remains.
3. **Unsegmented scripts:** detect runs of Han, Hiragana, Katakana, and Hangul (`\p{Script_Extensions=Han}`, `Hiragana`, `Katakana`, `Hangul`, keeping combining marks and Kana long-vowel mark `ー` attached to the preceding base) so unspaced CJK queries match substrings naturally without whitespace tokenization.
4. **Reuse:** align folding helpers with Orb's existing `features/search.Fold` where behavior matches.

### Cross-locale EN + zh-Hans keywords

Every `Entry` carries keywords in **both** English and Simplified Chinese, always indexed regardless of the active UI language:

- A user running the UI in **English** typing `"语言"`, `"麦克风"`, `"快捷键"`, `"声纹"`, or `"权限"` immediately matches `Language`, `Microphone` / `Voice`, `Keyboard shortcuts`, `Voiceprints`, and `Permissions`.
- A user running the UI in **Simplified Chinese** typing `"language"`, `"mic"`, `"hotkey"`, `"theme"`, `"api"`, `"mcp"`, `"ocr"`, or `"wake"` matches the same entries.

### Result rendering, empty state, and jump-to-anchor

- **Result row anatomy:** highlighted matching substring (`t.AccentSoft` wash or bold weight — never color-only), entry title, muted parent section breadcrumb (e.g., `Behavior` · `Starter prompts`), and optional icon.
- **First result auto-selected:** typing a query immediately highlights index `0`, so pressing `Return` jumps with zero extra arrow presses.
- **Jump-to-anchor + highlight flash:** selecting a result routes to the section (`ResolveSection`), scrolls `anchorID` into view inside the detail scroll container, moves keyboard focus to the row/control, and plays a brief highlight flash (border + subtle `t.AccentSoft` wash fading out over ~800 ms, respecting `ReduceMotion` by substituting a static border outline).
- **Empty state:** centered quiet message using `copy.SettingsSearchEmpty` — EN: `No settings match "%s"` / zh-Hans: `没有找到与“%s”匹配的设置` — plus a one-click `Clear search` (`清除搜索`) ghost button.
- **Accessibility:** announce result count changes and empty state politely (equivalent to `aria-live="polite"`), maintain a visible **2 px `:focus-visible` outline** on non-text controls (while the search input uses a calm neutral border shift — see [`design-system.md`](design-system.md#focus-indicators)), and support full keyboard traversal (`Tab` / `Shift+Tab` / `↑` / `↓` / `Enter` / `Esc`).

---

## 6. Visual & Layout Metrics

All colors, typography, radii, spacing, and motion reference Orb's semantic tokens in `apps/desktop/ui/shared/theme/theme.go` (resolved from Sunbeam). **No physical hex values or `dark:` branches are permitted in views.**

### Color & material rules

- **Sidebar surface:** flat `t.Sidebar` fill separated from `t.Canvas` by a 1 DIP `t.Border` divider — no drop shadows, no gradients.
- **One-yellow rule:** `t.Accent` (`yellow-500`) stays reserved for the awake/docked Orb and at most one primary button on a screen. Do **not** use yellow fills for sidebar active pills or category headers.
- **Sidebar contrast safeguard (`theme.Ink` pattern from Arion):** when adopting `ui.Sidebar`, swap sidebar icon/accent tint to ink (`t.Text` / `t.Muted`) rather than yellow (yellow icons fail 3:1 contrast on light surfaces) and clear surface override if inheriting native vibrancy.
- **Active nav item (dual-cue):** `t.FlatHover` (or `t.FlatFace`) pill background **plus** `t.Text` weight/color shift (never color alone).
- **Focus indicators:** the search field uses a calm neutral in-place border shift (`t.Border.Mix(t.Text, 0.25)`) paired with its caret — no opaque yellow outer halo on click — while non-text controls (nav rows, buttons, switches) keep a clear `2 DIP` `:focus-visible` outline. See [`design-system.md`](design-system.md#focus-indicators).
- **Status & attention marks:** `kit.Dot` with `t.Success` (ready), `t.Warning` (missing macOS permission, needs attention/auth, no trusted voiceprint), `t.Danger` (load/save error), `t.Muted` (unavailable/off).

### Geometry & spacing (8 pt grid + Sunbeam constants)

| Element | Metric | Source / Alignment |
| --- | --- | --- |
| Default / min window | `1240 × 800` / `960 × 620` DIP | Orb `design-system.md` (comfortably above HIG `720 × 470` floor) |
| Title bar | `44` DIP (`theme.TitleBar`) | Hidden title bar with traffic lights; right end reserves `theme.DockReserve` (`54` DIP) |
| Settings sidebar width | **`248` DIP** (`theme.SidebarWidth`) | Matches main sidebar (within HIG `200–240 pt` band + 8 DIP for bilingual labels/badges) |
| Search field height | `32` DIP | Inside sidebar sticky header, `RadiusMD` (`6` DIP) or `RadiusControl` (`10` DIP) |
| Sidebar group header | `11.5` DIP (`theme.Caption`), Medium/uppercase-tracked in EN, muted `t.Muted` | Top margin `16–20` DIP (`~theme.GapGroup`), bottom margin `4–6` DIP (`theme.GapTight`) |
| Sidebar nav row height | `32` DIP | Matches Orb's existing sidebar rows and HIG Medium (`28–32 pt`); pill radius `6` DIP (`theme.RadiusMD`), gap `2–4` DIP |
| Detail pane max width | `680–720` DIP centered (currently `760` DIP) | Prevents label-to-control eye-tracking chasm on wide displays; fluid scroll; `28–40` DIP vertical padding, `24–32` DIP horizontal (`theme.Gutter`) |
| Grouped card | `t.Card` fill + `1` DIP `t.Border`, `RadiusCard` (`14` DIP) | Inner `t.Hairline` dividers inset `16` DIP between rows |
| Setting row | `min-height: 56` DIP (`kit.Row`: `Padding(8, 16)`) | `8 + 40 + 8 = 56` DIP keeps `Switch`, `Segmented`, `TextInput`, `Select`, `Button`, and title+1-line subtitle rows identical in height (`Δ = 0`); horizontal padding `16` DIP |
| Control height scale | **`40` DIP** (Sunbeam `controlHeight` / `fieldHeight`) | Shared by `sunbeam.Segmented`, `sunbeam.TextInput`, `kit.Select`, and `sunbeam.Button`; `sunbeam.Field` does not set height, so never call raw `ui.TextInput` + `sunbeam.Field` without `Height(40)` and `PaddingX(12)` (guarded by `TestGeneralCardRowsShareEqualHeight`; see [`design-system.md`](design-system.md#control-and-row-heights)) |
| Concentric corners | `inner radius = outer radius − inset` | Orb `design-system.md` principle 4 |

### Bilingual EN / zh-Hans typography

| Role | Font Family | Size (DIP) | Weight / Rules |
| --- | --- | --- | --- |
| Page title | `Fraunces` (`theme.DisplayFont`) | `28` (`theme.Display`) | Weight `400`, `-0.02` tracking; never bold or italic |
| Section heading | `IBM Plex Sans` + `PingFang SC` fallback | `15` (`theme.Heading`) | `SemiBold` |
| Setting label & body | `IBM Plex Sans` + `PingFang SC` fallback | `13` (`theme.Body`) | `Regular` / `Medium` only at small sizes (avoid Thin/Ultralight — CJK strokes bleed); `1.25–1.4×` line-height for `zh-Hans` |
| Group header / hint / badge | `IBM Plex Sans` + `PingFang SC` fallback | `11.5` (`theme.Caption`) | `Regular` / `Medium`; concise labels: **1–2 words EN / 2–4 chars zh-Hans** |
| Paths, shortcuts, counters | `JetBrains Mono` (`theme.MonoFont`) | `11.5–13` | `FontFeatures("tnum")` for tabular alignment on numbers and counts |

### Motion

Uses Orb's existing Sunbeam curves in `theme/theme.go`:

- **Section / route switch:** `theme.Page` (320 ms `EaseOut`) for entering/exiting Settings; within Settings, swapping sections or filtering search rows swaps cleanly without per-row stagger.
- **Dependent row reveal / disclosure:** `theme.Fade` (160 ms `EaseOut`) — fade in place, no scale/bounce/rise.
- **Hover / press feedback:** `theme.Quick` (120 ms `EaseOut`).
- **Reduced motion:** honor `c.Preferences().ReduceMotion` — stop turning rings, skip dock flight animation, replace highlight pulse with a static outline.

---

## 7. Evidence Boundaries & Follow-Up Items

### Muse.app v18.2 evidence boundary

> **Tooling note:** REA MCP tools were not registered and the `rea` CLI was not installed during the inspection (`#8`). All `/Applications/Muse.app` findings come from read-only static inspection of the shipped bundle (`Contents/Info.plist`, `Contents/Resources/hatch/index.html`, `i18n/zh_CN.json`, `zh-Hans.lproj/Localizable.strings`). No binary decompilation sessions were opened and no REA Evidence IDs are claimed.

- **Observed (direct static evidence):**
  - Hybrid Swift/AppKit/SwiftUI/WebKit app (`com.meta.endo`, v18.2, build `1143315753`, `LSMinimumSystemVersion: 15.0`, `Sparkle.framework` 2.10.0) hosting an embedded 47,044,411-byte Vite/Rolldown bundle (`997` named `endo-chunk` modules).
  - Native window controller symbol `_TtC4Endo29HatchSettingsWindowController` (`openSettingsWindow`, `nativeSettingsWindow`).
  - Complete 18-item flat desktop tab enum (`kTt`) and JSX order (`DA` in `HatchSettingsDialogContent.react-BMhvzBr4.js`), plus `keyboard-shortcuts` (under `general`), `trusted-network` (under `general`), pre-shell 4-tab dialog (`HatchPreShellSettingsDialog`), and pinned `Log out` footer.
  - Web fallback dialog dimensions (`w-56` / `224 px` sidebar, `min-w-[500px]` detail pane, `h-[600px]`, `≥800 × 600 px`, `28 px` floating close button).
  - Absence of global Settings search; presence of 3 in-page search fields (`Connectors`, `Vault`, `Internal settings` debug tools).
  - Registered `JF(...)` shortcuts (`Cmd+,`, `Cmd+Shift+E`, `Cmd+/`, `Cmd+K`, `Cmd+F`, `Cmd+Shift+K`, `Cmd+Shift+D`, `Cmd+J`, `Cmd+.`, `Shift+Escape`).
  - Page-level controls across all 18 sections and verified `hk` localization strings found in `zh_CN.json` and `Localizable.strings`.
- **Inferred:**
  - Exact visual glyphs of inline SVG icons in `endo-initial-DxKfuD0n.js` where only minified component identifiers (`nY`, `I2`, `L2`, etc.) remain without semantic filenames.
  - Runtime visibility of feature-flagged tabs (`script-access`, `channels`, `encryption`, `trusted-network`, `internal-settings`) for any specific user account.
- **Unknown (not observable statically from shipped assets):**
  - Exact rendered `zh-Hans` tab titles for `Computer use` (`1JYQSr`) and `Dictation` (`4oE4wK`, though `Localizable.strings` contains `语音输入` in native prompts).
  - Exact default frame size, toolbar style, and vibrancy configuration of the native `HatchSettingsWindowController` `NSWindow` (Swift binary was not decompiled).

### Follow-up items

Tracked separately from this architecture spec (do not block the IA rollout):

1. **Update stale [`layers.md`](layers.md).** It still describes the legacy sidebar (Models/Plugins/Triggers/Settings as top-level rows and Goals inside `pages/feed`).
2. **Add native macOS app-menu `Settings… (⌘,)`.** Currently `⌘,` works only via `root.Shortcut(ui.Cmd, ui.KeyComma)` inside the focused window, not via the macOS application menu bar.
3. **Add menu bar tray `Settings` item.** The tray currently exposes only Open, Listen, and Quit.
4. **Decide fate of unexposed `application.Settings` fields.** `HoldToTalk`, `QuietFrom`, `QuietUntil`, and `MemoryLibrary` exist in core state with no UI in `pages/settings/`; either expose them under `Voice` / `Behavior` (with tests) or document why they stay deferred.
5. **Replace brittle coordinate-based tests.** Migrate `apps/desktop/ui/pages/settings/computer_test.go` and `voiceguard_test.go` off hardcoded `ClickAt(x, y)` coordinates onto semantic element/label lookups so row layout changes stop breaking tests.
6. **Port missing Arion kit primitives (optional polish).** Evaluate adding `kit.Disclosure` (animated reveal for dependent settings such as Computer use advanced toggles), `kit.RowFrame` / `kit.AttentionDot`, and `theme.Ink` from `~/code/Arion/apps/desktop/ui/shared/` to unify row spacing and sidebar contrast.
7. **Future `About` & `Advanced` sections.** When Orb gains update checking, diagnostics/log export, or destructive reset actions, split them into `About` and `Advanced` under the `System` group (keeping consumer toggles separate from developer/debug controls, matching Claude Desktop, Superwhisper, and Muse).
