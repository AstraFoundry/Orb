# ADR 033 · Current Goal boards and an independent editorial reader

## Status

Accepted. Amends the shared-shell, work-delivery, approval and attention decisions in ADRs 009, 011, 012, 014, 019, 022, 023 and 027. Retains Goal ownership (010), project filing, isolated branches (029), permission policies and voice interruption semantics.

## Context

The legacy timeline mixed agent work, permissions, long voice answers and reading. Disabling publication could hide a decision or the only complete copy of a result. An article inferred from task activity also exposes private material to an unrelated recommendation process.

The installed Muse 16.1 build 1137910674 was inspected statically with reverse-engineer-anything. The shipped Hatch routes at byte ranges [5083439,5189442) and [2589243,2699923) in Resources/hatch/index.html have separate queries and invalidation. The client distinguishes tracked and user goals, supports nested outcomes and measures a continuous second of reading. The file SHA-256 is a9c7430442aee045fc9ca18b11380c6bdd7920b9bc55477382e216ee46635c7a. These findings cover client behavior only. Orb owns the board journal, feedback semantics and ranking rules.

## Decision

* Keep MyGo and the existing Sunbeam tokens, two embedded documents and native fallback views. The page slices depend on shared/runtime. The host owns routing, theme and authenticated local transport. The work shell retains access to old delivery links. The reader has its own actions, profile, ranking cursors, updates and drafts.
* Use Orb's GoalBook, session journal, validated XML, comment snapshots, typed decisions, task manager, trigger scheduler and watch text extraction. Arion's shared presentation conventions remain applicable. This work needs Orb's specific receipt identities and decision owners. The Muse code and services are outside the implementation.
* Project trusted tasks and requests into board heads. Preserve editable fields across execution changes. Check field revisions for edits and the current head for lifecycle commands. Keep cards anchored across lane moves. Record change actor, command identity and outbox events with snapshots. A restore applies plan fields only. Changes to scope invalidate remembered Goal grants.
* Record terminal Markdown and evidence alongside the task checkpoint. Resolve ownership from request and branch receipts, including archived Goals. Index unowned answers and outstanding decisions on Home. Preserve existing handler identity for outstanding legacy offers. The name FeedItem remains in older internal protocols for operational notices.
* Use a separate, opt-in source list for research. A work watch alone conveys no reading grant. Research supplies untrusted text and explicit and effective preference signals to a tool-free model. Publication checks a verbatim quote, permission, stable subject, source digest and both image renditions. It can produce no story. A valid quotation establishes provenance, not the correctness of the interpretation. Corrections stay in the original thread.
* Use current signed votes to recompute affinity, diversify results and keep Latest chronological. Keep saved, seen and discussion positions independent. Only an explicit delegation enters work attribution. In a card discussion a separate confirmed operation may set the next step. An ordinary comment has no grant authority.

## Consequences

SQLite migrations 009 and 010 are additive. Existing surface files retain their IDs. The historical collection keeps earlier material, including ambiguous posts whose rights and illustration cannot be verified. Each eligible new publication needs a readable image. A damaged small rendition can be rebuilt from a verified large asset or a reproducible original illustration. Recheck grants on every read. Keep cached views in memory during an outage and refresh on reconnect. Cursors are process-local and a stale cursor requires a fresh page.

A filesystem write and SQLite commit cannot share one transaction. Managed assets and documents precede listing. Only matching staged documents may be resumed. The task journal can reconstruct missing result projections. Notifications are hints, with authoritative reads after reconnect. Deduplicate writes at the destination. The owner of an ambiguous work submission must resolve it before a retry.

## Alternatives considered

A second filter on the old timeline would preserve a shared publication and failure path. An edition-only design would require a prompt before reading. Either approach prevents a user with zero Goals from receiving independent observations. Rebuilding complete results from branch summaries loses evidence beyond their display limit.

## References

See [upgrade and recovery](../operations/goal-reader-upgrade.md), [product](../project/product.md) and [verification](../quality/testing.md).
