# Design system

Orb uses **Sunbeam**, AstraFoundry's design system, rendered natively with MyGo (`github.com/egoist/mygo/ui`) and `github.com/AstraFoundry/design/packages/mygo/sunbeam` ([ADR 005](../decisions/005-sunbeam-design-system-and-bundled-faces.md)).

## Principles

1. **Warm ink, one yellow.** Neutrals are warm ink (`ink-50` through `ink-900`). Yellow (`yellow-500`) marks the awake Orb or the one primary action on a screen, nothing else.
2. **Flat chrome, raised floating layers.** Material follows elevation, not the component.
3. **Nothing moves without input.** Motion explains a real state or answers real sound, then rests. No idle breathing, no decorative pulses.
4. **Concentric corners.** Nested rounded elements use `inner radius = outer radius − inset`.
5. **Every color is a token.** Views read `theme.Tokens` resolved by `theme.Apply(c)` or `theme.Resolve(c)`. No physical hex values or `dark:` branches in views.

## Tokens (`ui/shared/theme`)

**How do native views and web content share a theme?** · [Data flow · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    S["Sunbeam palette and geometry"] -->|base tokens| T["Orb semantic tokens"]
    M["Light or dark appearance"] -->|appearance| T
    T -->|semantic roles| N["Native MyGo views"]
    T -->|CSS variables| B["Web shell theme variables"]
    B -->|theme sync| W["Goals and Feed"]
    B -->|bridge theme| P["Plugin frames"]
    O["Orb style and selected theme"] -->|design profile| F["Orb figure"]
```

Native views consume semantic tokens. The shell exports a scoped representation for embedded content.

[`theme/theme.go`](../../apps/desktop/ui/shared/theme/theme.go) · [`SurfaceThemeNow`](../../apps/desktop/ui/shared/runtime/surface.go#L320) · [`shell/plugin.js`](../../apps/desktop/ui/shared/shell/plugin.js)

See the [frame bridge](../plugins/ui-contract.md#33-the-bridge-orb-bridge1) for theme updates after a web view opens.

`theme.Resolve` maps Sunbeam's light and dark palettes into `theme.Tokens` and adds one semantic color Sunbeam does not define (`Warning`):

| Token | Source (light / dark) | Use |
| --- | --- | --- |
| `Canvas` | `sunbeam.Background` | Main window ground |
| `Sidebar` | `Background` mixed 2.5% / 3.5% toward `Foreground` | Flat left sidebar ground |
| `Card` | `sunbeam.Card` | Grouped flat cards on the canvas |
| `Border` / `Hairline` | `sunbeam.Border` / halfway between `Border` and `Card` | Card edges / dividers inside cards |
| `Text` / `Muted` / `Faint` | `Foreground` / `MutedForeground` / `Faint` | Text hierarchy alongside size and weight |
| `Subtle` | `sunbeam.Muted` | Quiet fills: command chips, code blocks, icon wells |
| `Accent` + `AccentText` | `Primary` (`yellow-500`) + `PrimaryForeground` (`ink-900`) | The one primary action, the awake Orb; never light text on yellow |
| `AccentSoft` / `AccentInk` | `Accent` / `AccentForeground` | Highlight wash / accent as ink or line |
| `Success` / `Danger` / `Info` | `sunbeam.Success` / `Danger` / `Info` | Settled outcomes, failures, informational marks |
| `Warning` | `#e6780a` / `#f29233` (Orb addition) | Waiting on the user (permission requests, `needs-you`, needs auth) |
| `FlatFace` / `FlatHover` | `sunbeam.FlatFace` / `FlatFaceHover` | Flat control fills, composer pill, sidebar hover/selection |
| `Scrim` | `sunbeam.Scrim` | Shadows, contact halo, and onboarding photo scrim |
| `OrbPaper` / `OrbShade` | `Ink50`/`Ink300` (light), `Ink200`/`Ink600` (dark) | Sleeping Orb and session moons |
| `OrbLit` / `OrbDeep` | `Yellow500` / `Yellow700` | Awake Orb surface and its turned-away shade |

### The one-yellow rule

On the home screen, the awake Orb itself is the yellow focal point. Feed cards therefore use an ink-filled button (`t.Text` background, `t.Canvas` text) for urgent lead actions rather than adding a second yellow fill. On other screens (onboarding, session permission panel, new task dialog, skills learn bar), yellow belongs to the single primary button (`sunbeam.PrimaryButton`).

## The feed web shell

The feed page's embedded web shell (`ui/pages/feed/shell`) follows the same system in CSS. Its colors are CSS custom properties that Go sends with `theme:sync` from `theme.Tokens.CSS()`, so the shell follows the window's appearance; until the first sync, a `prefers-color-scheme` fallback with the same Sunbeam values applies. It loads the bundled faces with `@font-face`: Fraunces for headlines, IBM Plex Sans (then PingFang SC) for UI, JetBrains Mono for code, times and counts (`font-variant-numeric: tabular-nums`). Yellow stays out of it: urgent actions and the send button are ink. Tooltips (`data-tip`) carry what a label would repeat. Entrance motion is a short fade (list rows and comment threads have none, so filters and replies never replay it), and none under `prefers-reduced-motion`.

## Shared modal and panel tokens

[`theme/theme.go`](../../apps/desktop/ui/shared/theme/theme.go) (`Tokens.CSS()`) and [`shell/style.css`](../../apps/desktop/ui/shared/shell/style.css) export the shared Sunbeam elevation and well tokens so Goals (`index.html`), Feed (`reader.html`), and native views resolve from one source. `style.css` loads before surface stylesheets (`board.css`, `reader.css`). Both `:root[data-theme="dark"]` and `@media (prefers-color-scheme: dark)` provide dark fallbacks until the first `theme:sync`.

| CSS custom property | Purpose |
| --- | --- |
| `--well-face` / `--well-shadow` | Recessed wells inside raised panels (editor textareas, segmented tracks) |
| `--flat-face-pressed` | Pressed state for flat controls |
| `--panel-face-from` / `--panel-face-to` | 180° surface gradient for raised panels and dialogs |
| `--panel-edge` / `--panel-highlight` | Translucent outer edge and 1 px top inner highlight |
| `--panel-shadow` | Three-layer elevation shadow for raised dialogs and panels |

## Focus indicators

CSS Selectors Level 4 treats text-editable `<input>` and `<textarea>` elements as **always matching `:focus-visible`**, even on mouse click or programmatic `.focus()`. Pair focus feedback with the control type so dark and light surfaces stay calm without sacrificing keyboard visibility:

- **Text inputs, textareas, and search bars (web and native):** never draw a harsh bright white or opaque `#ffcc00` yellow outer ring on click. Use a calm neutral in-place border shift paired with the visible caret:
  - **Web shell:** `outline: none;` with `border-color: color-mix(in srgb, var(--text) 22%, transparent)` inside wells and dialogs (and subtle `--border` inset / `--flat-hover` fill on sidebar search wraps).
  - **Native MyGo:** `t.Border.Mix(t.Text, 0.25)` on the focused wrapper container (with `FocusRing(false)` on the inner input), avoiding outer `Shadow` halos in `t.Accent`.
- **Non-text controls (buttons, links, tabs, switches, info icons):** preserve a clear `2 DIP` `:focus-visible` outline for keyboard navigation (WCAG 2.2 SC 2.4.7).
- **Upstream MyGo `v0.8.3` quirk:** although MyGo tracks `FocusVisible()` for general controls, `kindInput` skips `ringShown()` and `inputBorder` checks `in.Focused()` while mutating `borderC = t.Accent` (`#ffcc00`). Custom-wrapped and borderless fields therefore set `FocusRing(false)` and shift the wrapper border neutrally.

## Flat chrome vs raised panels

- **Flat chrome:** The window, sidebar, composer pill, list cards (`kit.Card`, `kit.Rows`), and feed cards sit in the flow with flat fills (`t.Card` + 1 DIP `t.Border`, or `t.FlatFace`), no gradients, and no drop shadows.
- **Raised panels:** Layers that float above the window's flow take Sunbeam's raised material (`sunbeam.Panel`, `sunbeam.Dialog`, `sunbeam.Select` popups, tooltips).
  - In a session timeline, an **unanswered permission request** is rendered inside `sunbeam.Panel` because it floats above the timeline's flow until answered; its `allow_once` option is that page's one yellow `sunbeam.PrimaryButton`. Once answered, it collapses to a quiet flat row.
  - `features/newtask` uses `sunbeam.Dialog` for the same reason.

## Modal dialog anatomy

Reading preferences (`#prefs`), choice pickers (`#choices`), work dialogs (`.work-dialog`, including New Goal), and the native `sunbeam.Panel` fallback share one canonical Sunbeam dialog anatomy:

- **Surface and backdrop:** raised panel surface (`--panel-face-from` → `--panel-face-to`, `1px solid --panel-edge`, `inset 0 1px 0 --panel-highlight`, `--panel-shadow`), `24px` radius in web (`RadiusTile` `28 DIP` native), `34%` scrim backdrop (`color-mix(in srgb, var(--scrim) 34%, transparent)`), `160ms` fade-in, `width: min(92vw, 480px)`, `22 × 24 × 20` padding.
- **Header:** single row with a `16px / 600` UI sans title and an optional inline info hint icon.
- **One dismiss control (restraint rule):** never pair a header `×` button with a footer `Cancel` when both perform the same discard action:
  - **Action dialogs** (`#prefs`, `.work-dialog` for New Goal / `editor` / `confirmNext`, and the native `preferences()` fallback) omit the header `×` and rely on the footer `Cancel` pill, `Esc`, and backdrop click (matching Sunbeam `Dialog` and macOS HIG sheets).
  - **Read-only dialogs** without a Cancel/Primary pair (such as `versionDialog`) show a single footer `Close` pill (no `×`).
  - **Single-dismiss pickers** without a footer `Cancel` (such as `#choices`) keep one right-aligned circular `30 × 30` ghost `×` button with a localized `aria-label`.
- **Recessed editor well:** `--well-face` + `--well-shadow`, `12px` radius, `14 × 16` padding, **`resize: none`**, `--faint` placeholder, warm-ink `::selection`, calm neutral focus border, and `⌘/Ctrl+Enter` submit.
- **No decorative mode tabs:** only add a segmented selector when each option changes real backend behavior; **New goal** goes directly from its title to the outcome editor.
- **Footer actions:** right-aligned with an `8px` gap — Cancel is a `40 DIP` ghost pill (no resting box), and Primary is a `40 DIP` ink pill (`--text` background, `--canvas` foreground). Destructive or confirmation prompts using `Dialog.ask` (`role="alertdialog"`) keep a non-dismissible scrim.

## Bundled typography (`ui/shared/typography`)

Three font families under the SIL Open Font License are embedded via `go:embed` in `ui/shared/typography/fonts/` and registered once at startup by `typography.Register()`:

| Role | Family | Files | Use |
| --- | --- | --- | --- |
| Display | `Fraunces` | `Fraunces-Display.ttf` (static 72 pt optical size, weight 400) | Page titles (`kit.PageTitle`, onboarding step titles) at weight 400, `-0.02` tracking. Never bold or italic. |
| Text | `IBM Plex Sans` | `IBMPlexSans-{Regular,Medium,SemiBold}.ttf` | All UI labels, body copy, captions, and headings (`theme.Apply` sets `th.Font = TextFont`) |
| Mono | `JetBrains Mono` | `JetBrainsMono-Regular.ttf` | Working directories, diffs, command outputs, skill commands, summaries |

Simplified Chinese falls back to system faces (PingFang SC on macOS).

Type scale in DIPs (`ui/shared/theme`): `Hero` 40, `Display` 28, `Title` 20, `Lead` 17, `Heading` 15, `Body` 13, `Caption` 11.5. Use `FontFeatures("tnum")` for counters, diff stats, and timestamps.

## Radii, spacing, and window geometry

- **Radii:** `RadiusXS` (2), `RadiusSM` (4), `RadiusMD` (6), `RadiusControl` (`RadiusLG`, 10), `RadiusCard` (`RadiusXL`, 14), `RadiusTile` (28), `RadiusPill` (full).
- **Spacing:** `GapTight` 4, `GapRelated` 8, `GapGroup` 28, `Gutter` 24.
- **Window geometry:** Main window defaults to 1240 × 800 (min 960 × 620) with `TitleBarHidden` (`TitleBar` 44 DIP), `SidebarWidth` 248 DIP, `FeedWidth` 340 DIP. Onboarding is fixed at 840 × 560 with a 320 DIP left art pane and 420 DIP content column.

### Control and row heights

Grouped cards rely on one shared control height so adjacent rows stay vertically balanced across mixed control types:

- **Control height (`40` DIP):** Sunbeam's `controlHeight` / `fieldHeight` is the standard height for `sunbeam.Segmented` (`32 + 2×4`), `sunbeam.TextInput`, `sunbeam.Button`, `sunbeam.Select`, and `kit.Select` ([`select.go`](../../apps/desktop/ui/shared/kit/select.go)).
- **`sunbeam.Field` does not set height:** It applies only the field surface, border, radius, and focus ring. Prefer `sunbeam.TextInput` for single-line fields in grouped rows; if calling `ui.TextInput` directly, pass `Height(40)` and `PaddingX(12)` explicitly.
- **Row rhythm (`56` DIP):** `kit.Row` ([`kit.go`](../../apps/desktop/ui/shared/kit/kit.go)) uses `MinHeight(56)` with `Padding(8, 16)`. Because `8 + 40 + 8 = 56`, rows holding a `Switch`, `Segmented`, `TextInput`, `Select`, `Button`, or a title with a single-line subtitle all render at the exact same `56` DIP height (`Δ = 0`). Rows with taller wrapped content grow naturally.
- **Same tier per card:** Do not mix control height tiers inside one `kit.Rows` card. A card that intentionally uses compact controls (for example, `34` DIP inputs and buttons in `pages/settings/suggestions.go`) must apply that tier to every row in the card.

## Motion rules

Curves and durations in `ui/shared/theme` match Sunbeam:

| Token | Curve / duration | Use |
| --- | --- | --- |
| `Page` | 320 ms `EaseOut` `(0.22, 1, 0.36, 1)` | Route and onboarding step transitions |
| `Fade` | 160 ms `EaseOut` | Anything arriving or leaving (`kit.Enter`: fade in place; exit fades and collapses in 140 ms) |
| `Settle` | 240 ms `EaseInOut` `(0.65, 0, 0.35, 1)` | On-screen elements changing shape (stepper dots) |
| `Quick` | 120 ms `EaseOut` | Hover and press feedback |

- **Arrivals fade, they do not perform.** Nothing rises, scales, pops, bounces or staggers in: no `Y`/`Scale` enter motion, no spring easing on arrival, no per-item delays. Switching a tab or filter swaps the content at once, with no transition on the rows. Motion with meaning stays: the Orb's flight to its dock, the onboarding steps sliding in the direction you move, and route changes.
- **Nothing moves without input.** Loops exist only for real waiting: a working goal's or branch's turning ring (`entities/goal.Mark`, `TaskMark`), the turning ring on a working moon, the thinking sweep on the Orb, and the learning shimmer on a skill row (`pages/plugins`).
- Respect `c.Preferences().ReduceMotion`: stop turning rings and fly the Orb to its dock at once when reduced motion is enabled.

## The Orb figure and moons (`ui/widgets/orb`)

The Orb is a GPU-shader sphere (`widgets/orb/shader.go`) resting above a soft `Scrim` contact halo. Its look is a design profile, `Settings.Orb` (`orbstyle.Style`, [ADR 028](../decisions/028-expressive-orb-and-design-profile.md)), that the user sets under Settings → Appearance and Orb changes itself with `set_appearance`:

- **Material** is numbers, not branches (`look.go` `materials`): gloss, roughness, scatter, rim, then metal, pearl, glass and matte weights. Ceramic is the default; glass, pearl, metal and clay are the others.
- **Color** is the awake color. Empty is `OrbLit`; a `#RRGGBB` derives its own terminator and core (`orbstyle.RampOf`), so every color reads as the same material. Paper stays the asleep color in every profile.
- **Asleep (`VoiceOff`):** Paper (`OrbPaper` / `OrbShade`), eyes shut in a ‿ arc, completely still: a closed microphone reads as a closed face.
- **Awake (`VoiceListening`, `VoiceHearing`, `VoiceThinking`, `VoiceSpeaking`):** Transitions to its color on a 700 ms spring; the eyes open with a small hop.
- **The face** (`face.go`, `look.go`) is two eyes in the plane that touches the ball where Orb looks, so a glance or a spin wraps round the ball. Each eye is one parametric shape (size, roundness, lid, slope, lower-lid arch, heart); an expression is a preset of both eyes plus gaze, roll, squash, blush and glow; presets blend and a spring with slight overshoot morphs between them. The face follows the phase (attentive while hearing, glancing up while thinking, livelier with the speaker level), then the resting mood, then the expression Orb chose (`State.Presence`). Eye styles: capsule, round, visor, none.
- **Life in beats:** blinks and glances are pure functions of time (`Life`, `NextBeat`); between beats the figure asks for no frames (`Painter.After`), so an idle Orb costs nothing. Liveliness scales them; Calm keeps only blinks. While the pointer is on the figure the eyes follow it, and now and then they glance at a moon that waits on the user.
- **Gestures** (nod, shake, bounce, hop, tilt, spin, wiggle, pulse, look-around, blink) are one-shot motions Orb plays with `express`; squash and stretch keep the ball's foot on its halo. Reduced motion drops gestures, life and springs.
- **Sound response:** `figureState.follow` reads live `Orb.Levels()` (`Mic` while listening/hearing, `Speaker` while speaking), easing upward with a 40 ms time constant and settling over 240 ms across 6 frequency bands. When silence settles (`energy <= 0.002` and no active phase or working moon), `moving()` returns false and stops requesting animation frames.
- **Thinking sweep:** Runs only while `VoicePhase == VoiceThinking` (420 ms `EaseInOut` blend).
- **Moons are the hands at work, and they stay put** ([ADR 014](../decisions/014-decisions-in-goal-comments.md)). Up to 7 moons sit on a tilted ellipse (`tilt = 0.26`) around the Orb (`pages/home.moons`). Each working agent gets one moon wearing its LobeHub mark: one per agent with a branch running or waiting on the user, a waiting branch winning. A goal that finished unread gets a plain moon. Moons never circle, so each stays where the pointer left it: `moonAngle` spreads them from the right, a little behind the ball, round the front to the left. A working moon carries a short turning arc; a waiting one has a `Warning` dot; a done one a `Success` dot. Hovering names the agent, the goal and the branch under the Orb; clicking opens the goal. The user still talks only to Orb.
- **One Orb per window, docked away from Home:** `ui/app` draws the window's single Orb above the pages (`App.orb`). On Home the stage keeps an empty slot (`home.State.Slot`, `home.OrbSize = 176`) and the Orb sits over it with its moons; on every other page it rests at the top right, `theme.DockOrb` (26 DIP) across, centered in the title bar 14 DIP from the edge, and title bars leave `theme.DockReserve` at their end for it. Navigating to or from Home flies it between the two along a quick spring (`dockFlight`: 460 ms, bounce 0.18), its size and position following one progress value, its moons shrinking away in the first 40 % of the flight (`Props.HideMoons`). It is the same figure throughout, so its shader, wake ripple, levels, tilt and press stay continuous, and a click anywhere, docked or in flight, starts or stops the conversation.
- **Compact mode:** Used in the floating voice capsule (`widgets/voicepill` in the HUD window; 32 DIP, no moons, no halo). The main window's capsule leaves its Orb out, since the docked Orb is on screen. One live line has one place: the home stage while that window is in front, the in-window capsule on any other page, and the floating capsule only while Orb is not the frontmost app. A web view holding the keyboard does not count as leaving Orb.
