# ADR 045 · Proactive Feed seeding from a curated catalog

## Status

Accepted. Amends [ADR 034](034-feed-preferences.md) for the curated catalog auto-seeding exception only. Extends [ADR 033](033-goal-boards-and-editorial-reader.md).

## Context

Fresh Orb installs started with no row in `reader_profile`, so `editorial.Defaults()` returned `Sources: nil` and `Instructions: ""` ([reader.go](../../packages/core/editorial/reader.go#L40)). `Research.Scan` iterates over `p.Sources` ([research.go](../../apps/orbd/infrastructure/surface/research.go#L67)), so with zero sources it executed zero checks and returned `nil` silently even though the research loop started at daemon boot.

Two product gaps compounded this cold-start problem:

- Simplifying the reading preferences dialog (`#prefs`) removed manual HTTPS URL fields in favor of natural-language instructions. On a fresh install, a user could describe what they wanted to read and still receive zero stories indefinitely.
- Conversation memory (`USER.md`) never reached Feed. The only conversation-to-Feed bridge (`propose_feed_preferences` / `ApplyFeedProposal` in [feed_preferences.go](../../apps/desktop/ui/shared/runtime/feed_preferences.go)) required a manual click and could only edit `Instructions`, not grant `Sources`.

### External reference

Static inspection of the installed `/Applications/Muse.app` v18.2 client bundle (`Contents/Resources/hatch/index.html`) shows a natural-language Feed model with a singleton `fullPrompt` via `GET/PATCH /api/feed/prompt`, a default unedited prompt card (`Tnr()`) that collapses to a single header sliders button after customization, refresh state via `feed.regenerate` and `feed.status` (`refreshInProgress`, `freshestGeneratedAtMs`), and a scoped `allow_for_your_feed` permission rather than manual URL lists. Server-side runtime behavior of Muse was not observed; only the static client bundle informs this design.

## Decision

Adopt **Option A**: automatically seed `Sources` and `Interests` from a curated, built-in public HTTPS catalog once Orb has a clear local topical signal, while keeping ADR 034's privacy and fetch boundaries intact.

### 1. Core catalog and matching API (`packages/core/editorial`)

- **Curated public source catalog** ([catalog.go](../../packages/core/editorial/catalog.go)): exports `CatalogSource` and `Catalog() []CatalogSource` returning fresh slices in stable tie-break order. Entries use live-verified HTTP 200 zero-redirect RSS/Atom feeds compatible with `proactive.ReadSource` (`status == 200`, `text/*` or `*xml`, no redirects, port 443, public IP only) and satisfy `Profile.Valid()` (exact `https://`, no query string, no fragment, no userinfo). Keywords are unambiguous bilingual (English and `zh-Hans`) aliases resolved locally.
- **Deterministic seeding** ([seed.go](../../packages/core/editorial/seed.go)): exports `SeedPlan`, `DefaultInstructions(lang)`, `IsDefaultInstructions(s)`, `ExtractTopics(text)`, and `PlanAutoSeed(current, prefText, optedOut)`.
  - `DefaultInstructions(lang)` supplies plain-language display copy for an unedited Feed; `IsDefaultInstructions(s)` ensures unmodified defaults never trigger seeding.
  - Matching strips HTML comments (such as inherited agent instructions in `USER.md`), URLs, `#` headings, and default lines, and uses only positive coverage rules (`focus`, `only`, `cover`) plus `current.Interests` and read-only `USER.md`. Exclusions, source hints, presentation rules, boilerplate, and everyday greetings/verbs (including a standalone/capitalized `Go` guard) cannot trigger seeding on their own.
  - `PlanAutoSeed` returns an empty plan if `optedOut`, `current.Paused`, or `len(current.Sources) != 0`. It filters out `MutedSources` and `MutedTopics`, reserves up to one source per matched topic before filling duplicates, caps auto-selected `Sources` at **4** and `Interests` at **6**, and validates the resulting profile with `Valid()`.

### 2. Runtime wiring, persistence, and opt-out (`apps/orbd`)

- **Read-only preference callback** ([research.go](../../apps/orbd/infrastructure/surface/research.go), [engine.go](../../apps/orbd/internal/runtime/engine.go)): adds `Research.PreferencesText func() string`, wired in `engine.go` to read `USER.md` from the selected memory library without modifying `packages/core/memory`. Hermetic tests that leave `PreferencesText` nil remain idle.
- **Auto-seed orchestration** ([autoseed.go](../../apps/orbd/infrastructure/surface/autoseed.go)):
  - On `Research.Scan`, when `len(p.Sources) == 0`, reads `USER.md` outside `s.mu.Lock()`, runs `PlanAutoSeed`, preserves any existing explicit `Interests` (up to the 6-item cap), and writes via `SetProfile` using the caller's revision so concurrent edits win (`ErrConflict` defers to the edit's scheduled scan).
  - Reuses `research_checks` with reserved key `reader:auto-seed` to store either the last seeded preference digest (preventing redundant writes on repeated one-minute ticks) or `"opted-out"`, avoiding a schema migration. `SetProfile` and `RecordCheck` run as separate SQLite transactions serialized under `s.mu.Lock()`; a crash between them is a known minor atomicity gap.
  - Triggering auto-seed during a scan proceeds directly with the seeded profile and notifies `preferencesChanged`, so the first edition starts immediately instead of waiting for the 60-minute interval.
- **Opt-out vs explicit intent**: `Reset` and `Forget` clear `research_checks` and then record `"opted-out"` under `reader:auto-seed`, blocking passive background `USER.md` scans across restarts. Saving explicit non-default `Instructions` in `#prefs` when `Sources` is empty represents direct user intent and opts back in.

### 3. Calm cold-start UI

- On `for-you` with no active search query, show `"Stories appear as Orb gets to know you."` (`"随着 Orb 逐渐了解你，内容会自动出现。"`) with no button nagging users to paste URLs. Other tabs (`latest`, `discussions`, `saved`) and active searches keep the minimal empty label (`"No stories yet"` / `"暂时没有文章"`).

### Privacy and SSRF boundaries

- Zero raw `USER.md`, `MEMORY.md`, or chat transcripts are sent over HTTP. Topic extraction and catalog matching run purely locally.
- Outbound fetches remain strictly behind `proactive.ReadSource` ([reading.go](../../apps/orbd/infrastructure/proactive/reading.go)): exact granted URL, no redirects, port 443 only, public IP check, `text/*` or `*xml` response, and a 14,000-rune cap.
- Structured logging emits only counts (`slog.Info("feed seeded", "topics", ..., "sources", ...)`), never raw `USER.md` or private instructions at info level.
- Explicit user controls always win: `Paused`, manual `Sources`, `MutedSources`, `MutedTopics`, and `Reset`/`Forget` opt-out take precedence over passive seeding. User-authored `#prefs` rules and `MutedTopics` remain preserved on catalog sources.

## Consequences

- Fresh installs no longer sit permanently idle after removing raw URL forms from `#prefs`; once a user shares concrete standing interests or writes natural-language instructions, Feed begins producing grounded stories from curated public feeds.
- Deterministic matching avoids leaking private memory to external models or search services, and keeps hermetic tests without a `USER.md` reader completely idle.
- Topic matching is bounded by the curated catalog and its keyword rules. Niche domains or synonyms outside the catalog will not match automatically and remain a candidate for explicit source grants or a future opt-in discovery provider.
- The `SetProfile` + `RecordCheck` pair on `reader:auto-seed` avoids a schema migration at the cost of a narrow crash window between those two writes.
- Follow-up: consider an optional subtle notice when the first auto-seeded story appears, and evaluate cold-start relevance and opt-out clarity on real sessions.

## Alternatives considered

- **Keep manual URL configuration required.** Rejected because it leaves new users stranded with an empty Feed once URL inputs are removed from `#prefs`.
- **Call an LLM or web search directly from `Research.Scan` using raw `USER.md`.** Rejected because it sends private memory outside the automatic research boundary, expands prompt-injection risk, and bypasses the exact-URL allowlist.
- **Stage a `FeedProposal` card only, without automatic seeding.** Rejected as the sole cold-start path because Feed stays empty until the user notices and approves a separate card; the proposal flow remains available on Home for explicit instruction edits.

## References

- [ADR 033 · Goal boards and editorial reader](033-goal-boards-and-editorial-reader.md)
- [ADR 034 · Personal instructions for scheduled Feed editions](034-feed-preferences.md)
- [Feed preference memory research](../research/feed-preference-memory.md)
- [catalog.go](../../packages/core/editorial/catalog.go) and [seed.go](../../packages/core/editorial/seed.go)
- [autoseed.go](../../apps/orbd/infrastructure/surface/autoseed.go), [research.go](../../apps/orbd/infrastructure/surface/research.go), and [engine.go](../../apps/orbd/internal/runtime/engine.go)
- [proactive.ReadSource](../../apps/orbd/infrastructure/proactive/reading.go)
- [editorial.Defaults and Profile.Valid](../../packages/core/editorial/reader.go)
- Static client reference: `/Applications/Muse.app` v18.2 `Contents/Resources/hatch/index.html` (server-side runtime behavior unobserved)
