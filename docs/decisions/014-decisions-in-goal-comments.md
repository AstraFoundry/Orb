# ADR 014: Decisions live where the work lives: Orb triages, then asks in the goal's comments

## Title

When a branch of a goal needs a permission, Orb decides first under the user's approval policy. What still needs the user becomes a decision comment from Orb on that goal: plain words, the literal command, and the agent's options. The goal page pins the oldest pending decision above its composer. The user taps an option or answers in words in its thread, and the comment keeps the answer. The agents at work show as moons around the Orb.

## Status

Accepted

- Amends [ADR 012](012-proactive-offers-feed-approvals-plugins.md) §3 ("every approval is answered in the Feed").
- Amends the design-system rule that moons are goals and carry no agent mark.

## Context

- **No place to approve.** In a real session a goal showed two branches as "等你处理" (needs you) with a raw shell line (`echo … && claude --version …`) as their activity. There was nowhere to approve:
  - the permission was not a Feed post;
  - the goal page had no ask;
  - only voice could answer.
- **Nothing to approve.** The request was a read-only version check that the user's approval policy (`allow-reads`) already allows.
- **The comments went unused.** They are the goal's conversation with Orb, yet held nothing.
- **No sign of who was working.** Several agents were working, but nothing beside the Orb showed it.

## Decision

1. **Orb triages first.** Under `allow-reads`, Orb allows read-only requests itself (reads, searches, version and listing commands; no writes, pipes into shells or `sudo`) and leaves a one-line note on the goal. Under `ask`, nothing is auto-allowed.
2. **The rest is a comment with an ask.**
   - **The comment:** Orb, attributed to the branch, says what the branch wants and why in one or two sentences, in the user's language.
   - **The ask** (`FeedComment.Ask`): it carries the literal command or path as code and the agent's options: Allow once, Always for this goal, Don't.
   - **The branch row:** it shows the plain question, never a raw shell line.
3. **One place to act, no jump.**
   - **On the goal page:** the oldest pending decision is pinned above the composer with its options and a Reply link, so it is always in view.
   - **In the comment list:** the comment itself shows only where the decision stands (waiting, the answer, or no longer needed).
   - **Answers from anywhere settle the same request:** a tap, a reply in words in its thread (Orb reads it as the answer when it clearly is one), or a spoken answer. Orb confirms in the thread.
4. **Feed and Home.** Home pushes a message that opens the goal. The Feed carries no copy of a goal's decision. A decision that belongs to no goal (an offer, an idea) stays a Feed post with an ask, as in ADR 012.
5. **Hands at work.**
   - **Agent moons:** around the Orb, one moon per agent with a branch running or waiting, wearing the agent's LobeHub mark. A turning ring means working and a warning dot means waiting.
   - **Hover and click:** hovering names the agent, the goal and the branch; clicking opens the goal.
   - **Finished goals:** goals that finished unread keep a plain moon.
   - **What the user talks to:** the user still talks only to Orb. The marks show who is working; they are not counterparts.

## Consequences

- No "needs you" without a way to answer it, on the page where the need shows.
- Fewer questions: routine reads never reach the user.
- The comment thread records every decision on a goal and who made it.

## Alternatives considered

- **Keep goal decisions in the Feed (ADR 012).** Rejected: the user is on the goal page when they see "needs you", and a Feed copy is a second place for the same decision.
- **An inline ask in the branch row.** Rejected: the row is too narrow for the command and a reply, and the comments are where the user already talks to Orb about the goal.
- **Scroll to the comment from the branch row.** Rejected: an in-place jump (ADR 011). The pinned strip needs none.
