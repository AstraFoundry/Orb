# ADR 034 · Personal instructions for scheduled Feed editions

## Status

Accepted (amended by [ADR 045](045-proactive-feed-seeding.md)). Extends [ADR 033](033-goal-boards-and-editorial-reader.md). See the [research and historical control](../research/feed-preference-memory.md) and [current tests and measurements](../quality/feed-preferences.md).

> **Amendment ([ADR 045](045-proactive-feed-seeding.md)):** When `Sources` is empty, not paused, and not opted out via `Reset` or `Forget`, Orb may deterministically auto-seed `Sources` and `Interests` from a curated, built-in public HTTPS catalog using local read-only `USER.md` and non-default `Instructions`. Raw `USER.md` and chat transcripts still never leave the device over HTTP, and explicit grants, mutes, pause, and opt-out continue to take precedence.

## Decision

**Edit opens Home with an unsent request.** Someone who wants two weeks of coverage on speech recognition should be able to ask in the same place they normally talk to Orb. The reader may also bring their own comment or a recent topic into that draft. The reader chooses when to send. A discussion alone has no effect on future editions.

The ordinary assistant can propose up to four changes in the reader's language. The user sees the actual values, any expiry and whether the change replaces all instructions. Applying commits the proposal and requests a check. Closing the preview leaves preferences intact. A temporary change carries the absolute date shown in the preview, even if approval comes later. The model has no Apply tool.

### Which preferences reach the next edition?

**Runtime · ADR 034**. Each due scan takes one consistent snapshot. This view omits media processing, corrections and retries.

```mermaid
flowchart TD
    E["Edit in Feed"] -->|prefill| H["Home draft"]
    H -->|user sends| A["Assistant proposes rules"]
    A -->|user applies| P[("Reader profile")]
    V["Vote or undo"] -->|replace vote| F[("Story feedback")]
    P -->|rules and grants| S["Due scan snapshot"]
    F -->|active signals| S
    S -->|eligible evidence| G["Tool-free research"]
    G -->|candidate| B{"Still eligible?"}
    B -->|yes| R["Published stories"]
    B -->|no| D["Discard draft"]
    R -->|rank| U["For You"]
    P -.->|current rules| U
    F -.->|current votes| U
```

Trace [Home](../../apps/desktop/ui/pages/home/feed.go), [the proposal action](../../apps/desktop/ui/shared/runtime/feed_preferences.go), [Research.Scan](../../apps/orbd/infrastructure/surface/research.go), [the journal](../../apps/orbd/infrastructure/store/editorial.go) and [Rank](../../packages/core/editorial/reader.go). Refresh with the [diagram guide](../README.md#reading-and-refreshing-diagrams).

### Storage and trust

Reuse the local [reader profile](../../apps/orbd/infrastructure/store/migrations/010_editorial.sql) and the revision and undo pattern in [Orb memory](../../packages/core/memory/memory.go). The single source of truth is the Markdown in SQLite. `FEED.md` is an explicit import or export, with no second writable copy to synchronize. Keep the three previous instruction texts. Undo only restores text. Forget clears text and history. Reset additionally clears votes, retries and reading grants. The daemon owns revision checks, history and vote timestamps.

[Compile](../../packages/core/editorial/preferences.go) validates up to 8 KiB of UTF-8 Markdown and at most 48 active rules. For example, given a check before May 15, 2027, the following document temporarily prioritizes one subject and keeps the writing preference after it expires.

```markdown
# My Feed
- focus: speech recognition | until=2027-05-15T00:00:00Z
- exclude: press release
- style: Give measured latency first and identify the test conditions.
```

| Input | Consequence |
|---|---|
| Source grants, mutes, pause and alert controls | Only explicit settings can change these. Every story must pass visibility checks. Pausing stops research. |
| `only`, `exclude` | Filter new candidates and For You by topic, headline and summary. Exclusions win. Multiple only rules admit any match. Latest, Saved and Discussions retain their independent semantics. |
| `focus`, `less`, `source` | Prioritize or demote matching subjects. The last focus or less rule for a subject wins. A preferred URL cannot grant access. |
| `language`, `depth`, `layout`, `style`, `visual`, `cover` | Advise the research model. Language, depth and layout use the last active value each. Plain prose is coverage guidance. Only structured filters have deterministic enforcement. |
| Vote or undo | Update the item and recalculate temporary affinity. Duplicate hides the item in For You. Weak evidence demotes the item. Neither trains a topic. A source reason affects the source alone. |
| Read, save, comment, source text or model reply | Keep the receipt, bookmark or conversation separate from learned topics. An explicit click can bring the user's own comment to Home for editing. |

An expired override reveals any earlier active rule. Dates use RFC 3339. A reader who needs a hard block should use a mute or exclusion with an identifiable term. Ambiguous wording and synonyms can evade literal matching.

### Scheduled execution and invalidation

1. Serialize manual and minute ticks. Check pause, grants and per-source intervals. For the first due source, read the profile, compile effective rules and collect story metadata and votes in one SQLite transaction. Close it before network work. Reuse the snapshot for the run.
2. Use the source digest and selection settings to skip unchanged pages. A subject edit can reconsider a skipped page at the next eligible check. Style alone leaves that decision intact. Previously published fingerprints remain ineligible. A vote affects ranking without initiating a crawl.
3. Provide redacted source text, effective instructions, interests, muted topics, up to 20 recent visible stories, at most 32 topic aggregates and the current source's preference and weight. Keep profile history, thread text, Goals, general memory and work receipts out of automatic research. The configured model sees any text the reader explicitly sends on Home.
4. Recheck revision, pause and expiry before drafting and publication. Validate evidence and media. Recheck eligibility under the store lock for corrections and alerts. Preserve opt-in alerts, quiet hours and the frequency budget. Record only the latest outcome per authorized source in [reader_runs](../../apps/orbd/infrastructure/store/migrations/011_reader_runs.sql). A failure leaves the previous successful digest intact.
5. Rank with current data on a new page. The WebView offers refresh when a vote or expiry changes the ordering. Frozen For You cursors cannot continue past their first expiry. Revocations invalidate cached pages and remove source check metadata.

### Ranking and limits

For an effective vote up to seven days old, use `vote × 0.6 × 2^(-age_in_days / 3)`. Age starts at vote time. Legacy votes without a timestamp remain on their items. Clamp topic and source aggregates and their combined score to ±0.9. Explicit interest and demotion use ±4. A discovery item in the sixth slot gets a 0.4 bonus when eligible. Preserve freshness, unseen preference and adjacent author and topic penalties. Quote length supplies no quality bonus.

The [open-source review](../research/feed-preference-memory.md#open-source-implementation-review) informed the choice to expose instructions separately from inferred signals. A second memory service or collaborative ranker would add synchronization and privacy costs without a demonstrated need. Remaining evaluation includes blind human judgments of usefulness, factual grounding and comprehension, live voice behavior, cross-source corroboration and cost under real workloads. The synthetic replay measures ordering and expiry only.
