# ADR 012: Orb offers first, every approval lives in the Feed, plugins replace skills and memory pages

## Title

Orb's superagent proactively offers what it could do, such as taking over another agent's setup, and asks in the Feed. Every approval is answered in the Feed. Home only holds the conversation and the messages Orb pushes. Skills and connectors (MCP) share one **Plugins** page with two tabs. Memory has no page: it is Orb's own.

## Status

Accepted

- Amends [ADR 011](011-feed-and-goals-as-separate-sections.md) §1 (the sidebar's rows and shortcuts).
- Extends [ADR 007](007-voice-first-superagent-harness.md) and [ADR 004](004-operational-feed-and-attention-policy.md).

## Context

- **Onboarding.** It had a Borrow step: before the user had said a word to Orb, they had to pick other agents' MCP servers, skills and rules from a checklist. That puts setup work on the user, at the moment they know least about Orb.
- **Approvals.** These were split. Home's feed rail drew Allow/Deny buttons on its cards, while the Feed answered the same decisions through `ask` blocks. Some decisions (bare feed items) could only be answered on Home.
- **Memory.** It had a page that listed remembered facts and everything borrowed, each borrowed item marked with the agent it came from. Skills carried a "Borrowed" badge and a "from Claude Code" line.

## Research: how proactive agents take initiative (December 2026)

- **Grok Bot (xAI).** Sources: docs.grok.com "When your Bot takes initiative" and "Approvals, security, and privacy".
  - *Offers first.* The primary Bot notices work it can take off the user's plate and offers it; it never sets up a routine on its own. On desktop the offer is a **Suggested routine** card with Add/Dismiss. A yes runs the work like any task.
  - *Flags and follows up.* It reports broken connections (an app signed out) with an offer to reconnect, and it follows up on conversations.
  - *One silent move.* The only change it makes without a yes is moving its own report-only routine onto an event trigger. It says so afterwards, and does not move a routine back once the user reverted it.
  - *Approvals are cards:* Allow once / Always allow (saves a rule) / Deny, plus **Ask first** rules that always stop matching actions. Cards raised by background work expire after 30 minutes, and a new message closes open cards.
  - *Memory.* The Bot decides what to remember. The user asks it to show, fix or forget something in chat; there is no memory page to tend.
- **Muse (Meta).** Sources: ai.meta.com/muse and press coverage.
  - *Goals become plans.* Given a goal, it builds an action plan, tracks progress, and "proactively takes tasks off your plate". It comes back with ideas "ready to act on under your direction", and keeps working in the background after the app closes (monitoring, reminders).
  - *Asks before acting:* it asks before sending, buying or sharing (allow once / always / deny, with per-connection defaults), and a separate safety agent approves anything going online.
  - *Extends itself through Skills and Connectors,* and builds a tool when one is missing.
  - *Memory is ambient.* Its profile of the user updates on its own; the user can inspect it through a file browser, not a primary surface.

The common pattern: the agent proposes, the user disposes. Offers and approvals are first-class cards with one-tap answers. Memory works in the background, and what the agent can use is grouped as skills and connectors.

## Decision

1. **Orb offers first and never acts on an offer by itself.** Once onboarding is done, orbd scans the user's other agents in the background. For each agent with something Orb does not have yet, it posts one idea to the Feed: "Bring over your Claude Code setup?" The post gives a one-line why, lists the connectors, skills and instructions by name, and asks **Bring it over** / **Not now** (topic `inherit:{agent}`, so a rescan updates it). Bring it over takes those items over. Not now remembers them and offers only what appears later. Onboarding no longer has a Borrow step.
2. **Inherited configuration is Orb's own.** After it is taken over, nothing shows where it came from: no badge, no origin line, no agent mark. Connectors are Orb's connectors, skills are Orb's skills, and instructions join Orb's hidden instructions.
3. **Every approval is answered in the Feed.** Every decision, whether a permission, a suggestion or an offer, is a Feed post with an `ask` block. orbd adds the block deterministically for each feed item with actions, and answering it carries the action out.
4. **Home only holds the conversation and the messages Orb pushes.** Its rail's cards tell (headline, why, where it came up) and open the Feed; they carry no action buttons. Orb may still mention an offer in conversation, but the answer is given in the Feed.
5. **Plugins page.** The Plugins page (`/plugins`, ⌘4) has two tabs:
   - **Skills:** learn a website or an app; the list of skills.
   - **Connectors:** MCP servers, each shown by its own icon following MCP's icon protocol (`serverInfo.icons`), local or remote, with what they run; remove on hover. orbd fetches and checks every icon as the spec's security rules require: https or `data:` only, same origin as a remote server, no credentials, no redirects to another origin, a size cap, magic-byte type checks against an allowlist, and SVG without script. It hands the desktop only `data:` URIs. The desktop checks again before it renders and falls back to a plug.
6. **Memory has no page.** The Memory page and the memory-library setting are gone. What Orb remembers stays Orb's; the user asks Orb about it, corrects it or makes it forget in conversation.
7. **Sidebar:** Orb, Feed, Goals, then Plugins, Triggers and Settings (⌘1–⌘6).

## Consequences

- First run is shorter, and Orb's first proactive act is a useful, safe offer the user answers with one tap.
- There is one place to answer anything, the Feed. Home never asks the user to decide.
- With no page for facts, a wrong memory is fixed by telling Orb, not by deleting a row.
- `domain.Borrowable` stays as orbd's scan result. The desktop no longer lists borrowables anywhere.

## Alternatives considered

- **Keep the Borrow step in onboarding.** Rejected: it asks for setup before the user has seen Orb do anything, and it duplicates what the offer does better.
- **Ask about inheritance in the conversation and answer by voice.** Rejected as the only path: approvals need a durable, reviewable card. Orb may say it in conversation, but the answer lives in the Feed.
- **Keep a read-only memory page.** Rejected for now. Grok Bot and Muse both keep memory out of the primary UI, and a page invites curating instead of talking.

## References

- [`011-feed-and-goals-as-separate-sections.md`](011-feed-and-goals-as-separate-sections.md)
- [`004-operational-feed-and-attention-policy.md`](004-operational-feed-and-attention-policy.md)
- [`../frontend/ui-patterns.md`](../frontend/ui-patterns.md)
