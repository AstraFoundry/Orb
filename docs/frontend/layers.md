# Layers

Every package under `apps/desktop/ui` belongs to one of six FSD layers.

## `app`

Root of the main window (`apps/desktop/ui/app`). Owns the `ui.Router`, per-page state structs, route matching, and window-level overlays (`newtask.Render`, `sunbeam.Toasts`).

- `ui/app` — routes `/`, `/session/{id}`, `/skills`, `/triggers`, `/memory`, `/settings`.

## `pages`

Full screens composed from widgets, features, entities, and shared primitives. Pages hold local view state (scroll positions, open disclosure maps, form drafts) and wire callbacks to `runtime.Store` or router navigation. They do not contain core business rules.

| Package | Route / window | Role |
| --- | --- | --- |
| `ui/pages/home` | `/` | Orb stage with moons, live captions, composer, and the feed column |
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
| `ui/widgets/orb` | GPU shader sphere (`shader.go`), orbiting session moons, level smoothing, and hit testing |
| `ui/widgets/captions` | Live conversation transcript with spoken/unspoken split, partial text, and action chips |
| `ui/widgets/composer` | Flat pill input with optional mic toggle, send button, and stop-speaking button |
| `ui/widgets/feed` | Right-hand proactive feed column and feed cards |
| `ui/widgets/sidebar` | Left navigation column: Orb status row, mounted agents with attention-sorted sessions, and section links |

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
| `ui/shared/runtime` | `Store` bridging `application.Orb` to MyGo's main thread; `runtime/preview` scripted fake for `ORB_PREVIEW=1` and UI tests |
