# ADR 004: Operational feed and attention policy

## Title

Make Orb's proactive feed operational first, speak only for results, decisions, or failures, and keep self-configured triggers disabled until armed.

## Status

Accepted

## Context

Proactive agents fail when they interrupt constantly, generate magazine-style noise that buries blocking questions, or silently create background automations the user did not approve. Reference teardowns of `dsh-superagent-prototype`, Muse, Hermes Agent, and Grok Bot highlighted two clear lessons: take as little human attention as possible, and separate operational alerts from quiet briefings.

## Decision

1. **Operational feed first.** Feed items cover `needs-you` (permissions/questions), `session-done`, `watch`, `brief`, `suggestion`, and `learned`. Unresolved items appear newest-first; resolved or dismissed items leave the feed. A quiet system shows one empty note.
2. **Attention rule.** Confirm once when work starts, stay silent while the mounted agent works, and speak again only for a result, a decision, or a failure — and only when permitted by `Settings.Proactivity` (`quiet`, `balanced`, `eager`) and outside quiet hours.
3. **Safe-by-default triggers.** Triggers Orb creates itself (`ByOrb: true`) start disabled (`Enabled: false`) and surface as a feed suggestion. They execute only after the user accepts or enables them.
4. **Unchanged-content suppression.** URL and path watches compute SHA-256 content fingerprints (`infrastructure/watch`) and stay silent when nothing changed.

## Consequences

- Users can leave Orb listening all day without being interrupted by routine agent progress or unchanged watches.
- Blocking permission requests always surface clearly in the feed, sidebar, and session moons.
- Self-authored triggers are auditable and reversible before their first run.

## Alternatives considered

- **News/magazine feed as the primary surface:** Rejected. Drowns out running coding sessions and permission requests.
- **Auto-enabling agent-created triggers:** Rejected. Unexpected background actions erode trust in a local agent with access to coding tools.
- **Speaking every intermediate ACP update:** Rejected. Turns parallel coding sessions into constant audio clutter.

## References

- [`../research/reference-teardown.md`](../research/reference-teardown.md)
- [`../project/product.md`](../project/product.md)
- [`../frontend/ui-patterns.md`](../frontend/ui-patterns.md)
