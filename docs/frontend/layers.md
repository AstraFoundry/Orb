# Layers

Every package under `apps/desktop/ui` belongs to one of six FSD layers.

## `app`

Root of the main window (`apps/desktop/ui/app`). Owns the `ui.Router`, per-page state structs, route matching, and window-level overlays (`newtask.Render`, `sunbeam.Toasts`).

- `ui/app` — routes `/`, `/feed`, `/feed/{post}`, `/feed/goal/{goal}`, `/session/{id}`, `/skills`, `/triggers`, `/memory`, `/settings`; ⌘1–⌘6 open Home, Feed, Skills, Triggers, Memory and Settings. The feed route is a router layout (`r.View`), so moving between posts keeps the page and its one web view.

## `pages`

Full screens composed from widgets, features, entities, and shared primitives. Pages hold local view state (scroll positions, open disclosure maps, form drafts) and wire callbacks to `runtime.Store` or router navigation. They do not contain core business rules.

| Package | Route / window | Role |
| --- | --- | --- |
| `ui/pages/home` | `/` | Orb stage (a slot the window's one Orb sits over) with one moon per goal (`GoalMoon`), live captions, composer, and the feed rail |
| `ui/pages/feed` | `/feed`, `/feed/{post}`, `/feed/goal/{goal}` | Master list of posts and goals beside the one being read. In the window it hosts the embedded web shell (`pages/feed/shell`) in `store.SurfaceView`; without a web view (tests, snapshots) it draws the same surfaces natively. `FeedOf` and `ContextOf` build what the shell's bridge returns |
| `ui/pages/session` | `/session/{id}` | Session header, plan card, streaming timeline, permission panel, and direct composer |
| `ui/pages/skills` | `/skills` | Learn target field and list of web, app, CLI, and borrowed skills |
| `ui/pages/triggers` | `/triggers` | Schedules, session triggers, URL/path watches, enable switches, and delete controls |
| `ui/pages/memory` | `/memory` | Remembered facts and grouped borrowables (MCP, skills, rules) |
| `ui/pages/settings` | `/settings` | Language, proactivity, approval policy, workspace, brain, mounted agents, and dependency health |
| `ui/pages/onboarding` | Standalone 840 × 560 window | First-run six-step setup flow (Welcome, Microphone, Hands, Borrow, Speaking, Hello) |

## `widgets`

Self-contained composite UI blocks reused by pages or the app shell. Widgets may compose features, entities, and shared packages.

| Package | Role |
| --- | --- |
| `ui/widgets/orb` | GPU shader sphere (`shader.go`), fixed goal moons, level smoothing, and hit testing |
| `ui/widgets/captions` | Live conversation transcript with spoken/unspoken split, partial text, and action chips |
| `ui/widgets/composer` | Flat pill input with optional mic toggle, send button, and stop-speaking button |
| `ui/widgets/feed` | Home's feed rail: compact cards from `store.FeedCards()` (posts with the decisions of the feed items they cover, then uncovered items) and an Open Feed icon button |
| `ui/widgets/sidebar` | Left navigation column: Orb status row, the Feed row with its blocking count, goals with their sessions (`GoalGroups`), sessions under no goal, and section links |

## `features`

Complete user scenarios that can be triggered from multiple places. Features may import `entities` and `shared`, never `widgets` or `pages`.

| Package | Role |
| --- | --- |
| `ui/features/newtask` | Modal dialog (`sunbeam.Dialog`) to start a new session on a chosen agent and folder |

## `entities`

Domain presentation helpers: names, two-letter marks, status colors, and ordering. Entities hold no page layout or application orchestration.

| Package | Role |
| --- | --- |
| `ui/entities/agent` | Two-letter marks (`Cl`, `Cx`, `Cu`, `Oc`, `Ag`, `Ki`, `Qw`, `Ge`), `Tile`, `Name`, `Find`, `Availability` |
| `ui/entities/session` | `Status` word/color mapping, `ByAttention` sorting, and `Mark` (animated working ring or colored status dot) |
| `ui/entities/goal` | Goal `Status` word/color, `Mark`, agent marks, `Progress` line ("Codex Needs you · Cursor Done"), and `Path` (where a goal opens) |
| `ui/entities/post` | Post `Kind` word and icon, `Rank` color, comment `Role` word, and file counts |

## `shared`

Reusable infrastructure and primitives with no knowledge of specific pages or features.

| Package | Role |
| --- | --- |
| `ui/shared/theme` | Sunbeam semantic tokens, type scale, radii, spacing, window geometry, and motion curves |
| `ui/shared/typography` | Embedded OFL font files (Fraunces, IBM Plex Sans, JetBrains Mono) and `Register()` |
| `ui/shared/kit` | Small UI primitives (`Page`, `PageTitle`, `SectionTitle`, `Card`, `Rows`, `Row`, `Group`, `EmptyNote`, `Dot`, `Ghost`, `Chip`, `Markdown`, `Since`, `Until`, `Enter`) |
| `ui/shared/copy` | Bilingual message catalog (`en` and `zh-Hans`) |
| `ui/shared/icons` | Embedded Lucide SVG icons and LobeHub provider marks |
| `ui/shared/assets` | Embedded artwork (`night.jpg` for onboarding) |
| `ui/shared/runtime` | `Store` bridging `application.Orb` to MyGo's main thread; surface DTOs and the `SurfaceProvider` port (`surface.go`), goal grouping and feed cards (`goals.go`); `runtime/preview` scripted fake, with in-memory goals and posts, for `ORB_PREVIEW=1` and UI tests |
