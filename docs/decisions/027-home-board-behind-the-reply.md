# ADR 027: Home's right rail is the board behind Orb's reply

## Title

Home's right rail stops listing the Feed. It shows the goals and posts Orb's latest reply talks about. When the reply talks about none, it shows the work running now. With neither, Home has no rail.

## Status

Accepted

- Amends [ADR 012](012-proactive-offers-feed-approvals-plugins.md) §2 (Home pushes Feed cards) and [ADR 023](023-projects-layered-feed-and-search.md) §3 (`PushedCards`).

## Context

- **The rail repeated the Feed.** It was a short copy of the Feed's inbox. What waited on the user showed three times on one screen: the sidebar badge, the "N need you" line under the Orb, and the rail.
- **The original design.** The superagent answers with the conclusion, and the full board sits beside it. On Home the reply was in the middle, while the rail showed things that had nothing to do with it.

## Decision

1. **What a reply talks about** (`domain.ActionReferenced`, Ref `goal:<id>` or `post:<id>`).
   - **Recording.** orbd records it on Orb's reply turn from two certain sources:
     - the task result the reply delivers: a `DeliveryChanged` for that response, whose task's request was filed under a goal;
     - the `orb://goal|post/<id>` links in the reply's text.
   - **Captions** draw no chip for these.
2. **The board** (`ui/widgets/board`).
   - **In this reply:** the referenced goals and posts, at most four.
   - **In progress:** with none, the goals with running branches, each branch with its activity and estimate.
   - **No rail:** with neither, the rail is gone.
   - **Questions.** A goal with a question waiting shows it as one row that opens the Feed's queue. Home still asks nothing.
   - **Orb sees it too.** Orb's page context reports the board (`board`, `board_items`) instead of pushed cards.
3. **The stage line.** "N need you" opens the Feed's queue, where those questions are answered.
4. **Removed.** `ui/widgets/feed` and `Store.PushedCards` are gone. `FeedCards` still counts the Feed's badge.

## Consequences

- **What is on Home.** It holds the conversation, the board behind it, and the work in progress. The Feed holds everything else.
- **A reply may name nothing.** A reply that delivers no task result and carries no link references nothing, so the board shows running work. Orb's replies name goals more often as the superagent links them (ADR 022).

## Alternatives considered

- **Keep the Feed rail, minus what waits on the user.** It still repeats the Feed and still has nothing to do with the reply.
- **Infer references from goal titles in the reply's text.** That matching is brittle. Deliveries and links are certain.
