# ADR 024: Superagent-owned subscriptions, project glyphs, folding projects, and one send key

## Title

The superagent subscribes itself to schedules and events, such as a daily digest, and cancels them itself. A project with no image wears a glyph from a fixed icon library, in a color the superagent picks. Project groups in the Goals list fold. Rows that change place spring to their new spot. The comment composer has one send key; the Ask review pill is gone.

## Status

Accepted

- Amends [ADR 022](022-comments-answered-in-thread.md) §1: there is no Ask review control. A review is asked for in words.
- Amends [ADR 023](023-projects-layered-feed-and-search.md): it settles the "morning digest" left undone there. Project marks may be glyphs, and group heads fold.

## Context

The user's review of the Goal·Feed work (2026-12-10) asked for five changes:

- **Commenting.** Commenting should not read as "Ask review". One send key, an icon, is enough.
- **The daily digest.** The superagent should run the daily digest on its own initiative. It decides when something deserves a subscription, and it cancels the subscription itself.
- **Project marks.** When a project has no icon, the agent should pick one from the contract's icon library and choose its color.
- **Folding.** Projects should fold.
- **Motion.** A card that changes place, for example when the user pins it, should move with a non-linear animation.

## Decision

1. **Subscriptions** (`packages/core/proactive/subscribe.go`, `packages/core/agent/subscriptions.go`).
   - **What they are.** A subscription is a trigger the Main Agent arms for itself (`Rule.Subscription`, `ByOrb`). It reuses the scheduler, its persistence in `proactive.json` and its firing path: a fired subscription comes back to the agent as a task whose objective is the subscription's instruction.
   - **What the agent can do.** The Main Agent gets `subscribe` (kind, spec, name, instruction) and `unsubscribe` (id), and its context lists its `subscriptions` with when they last fired and how. It may subscribe to a schedule (five-field cron), a session event, a path or a URL. Screen and audio monitors stay the user's to set. It holds at most eight subscriptions at once.
   - **Unsubscribing.** `Unsubscribe` removes only a subscription. A trigger the user set is never the agent's to remove. The Triggers page lists subscriptions as "Set up by Orb", and the user may remove them there.
   - **The agent's rules.** Its instructions say:
     - subscribe to a daily digest when several goals run across days;
     - subscribe to a session or path event when a goal depends on it;
     - unsubscribe when the reason is gone: the goals finished, the user asked, or two firings in a row had nothing to say;
     - when a subscription fires, report only what changed and what needs the user.
   - **Wiring.** orbd builds the Main Agent before the scheduler, so `subscriptionPort` (`internal/runtime/surface.go`) binds the scheduler once it exists. Until then a call answers "not ready".
2. **Project glyphs** (`project.Glyphs`, `domain.Project.Glyph/Color`).
   - **The library.** It holds 30 Lucide icons (ISC), ported from the `lucide-react` copy Arion pins (1.57.0). They are vendored as SVGs in `ui/shared/icons/svg` and as strings in the shell's `icons.js`. A test keeps the three lists in step.
   - **How the agent sets one.** `file_goal` takes `glyph` (an enum of the library) and `color` (`#RRGGBB`) when no image marks the project. The registry refuses a glyph outside the library or a malformed color.
   - **How it draws.** The glyph sits white on the project's color, or in ink on a light color. An image icon, when there is one, still wins. The color is data the superagent chose, so it is not a theme token.
3. **Folding project groups** (shell `app.js`).
   - **The control.** A project's group head is a button with a chevron, `aria-expanded` and a tooltip. Folded, it still shows the project's mark, name and "N need you · N in progress".
   - **Effect on the list.** Folded goals leave keyboard navigation (`visible`).
   - **Persistence.** Folds are kept per viewer in the web view's storage (`orb.goals.collapsed`).
4. **Rows spring to their new place** (shell `measure`/`settle`).
   - **When.** Whenever the list redraws: a pin, a new rank, a fold.
   - **How.** Each row and group head starts where it was and moves to where it is now (FLIP). The move uses an overshooting ease (`cubic-bezier(0.34, 1.32, 0.64, 1)`, 460 ms), and the fold chevron turns on the same curve.
   - **Reduced motion.** Under `prefers-reduced-motion` nothing moves.
5. **One send key.**
   - **The control.** The composer is the field with an arrow-up icon key inside it. The key rests, disabled, until there is text.
   - **Asking for a review.** The Ask review pill and its copy are gone, in the shell and on the native page. A review is asked for in words: a plain comment's objective tells the Main Agent to have the deliverables reviewed when the user asks, choosing the reviewer, read-only, at depth 1. The voice page tool `ask_review` stays.

## Consequences

- **A digest the agent can end.** A daily digest exists only while the agent sees a reason for it, and the user can always see and remove it on the Triggers page.
- **Every project has a mark.** Projects without an image are no longer a grey folder, and the glyph's color helps tell projects apart in long lists.
- **Not done:**
  - folding and the reorder spring on the native fallback page, which only tests and snapshots draw;
  - letting the user pick a project's glyph or color themselves.

## Alternatives considered

- **A fixed morning digest at a set hour.** Rejected by the user: the superagent decides whether a digest is worth having.
- **Letting the agent remove any trigger.** Rejected: the user's triggers stay the user's.
- **Free-form icons or emoji from the model.** They are unbounded and draw differently on each renderer. A fixed library draws the same in both windows.
- **Keeping Ask review next to the send key.** Rejected by the user: one key, and words say the rest.

## References

- [ADR 022](022-comments-answered-in-thread.md), [ADR 023](023-projects-layered-feed-and-search.md)
- `packages/core/proactive/subscribe.go`, `packages/core/agent/subscriptions.go`, `packages/core/project/glyphs.go`, `apps/orbd/internal/runtime/surface.go`, `apps/desktop/ui/shared/icons/icons.go`, `apps/desktop/ui/pages/feed/shell/app.js`
