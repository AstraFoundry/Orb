# ADR 011: Feed and Goals are separate sections; every control does one visible thing

## Title

The Feed (posts Orb wrote for the user) and the Goals (outcomes Orb works toward) are two top-level sections of the window, each with its own page. No list appears twice, no control navigates to the page already shown, and nothing the user needs hides in a tooltip or a fold.

## Status

Accepted

- Amends [ADR 010](010-superagent-owned-goals.md) §5, desktop bullet: the sidebar no longer lists goals or unfolds their branches.
- Amends [ADR 009](009-microfrontend-surfaces-and-goals.md): goals are no longer a mode of the feed page.

## Context

After ADR 010 the window showed goals in three places at once. The sidebar listed them, and clicking one unfolded its branches. The feed page had a Posts/Goals switch whose Goals mode listed them again. The goal page listed the branches a third time. Several controls led nowhere new:

- A branch row in the sidebar opened the goal page that was already showing, so clicking it changed nothing.
- On a goal's page, an evidence pill opened that same goal.
- The fold state of a sidebar goal depended on how many times it had been clicked, and nothing showed that state until the next click.
- The files a piece of work touched appeared only in a tooltip, and the pill's `#entries` span counted transcript entries of a session the user never sees.
- A goal row said "Needs you" in its status line and again in front of its "now" line. "2 of 4 done" appeared both in the page meta and on the Branches header.

## Decision

1. **Two sections.** The sidebar has one row each for Orb, **Feed** (`/feed`, `/feed/{post}`, ⌘2) and **Goals** (`/goals`, `/goals/{goal}`, ⌘3), then Skills, Triggers, Memory and Settings (⌘4–⌘7; since [ADR 012](012-proactive-offers-feed-approvals-plugins.md): Plugins, Triggers and Settings, ⌘4–⌘6). The Feed and Goals rows each count what waits on the user beside a warning dot. The sidebar never folds and never lists goals.
2. **One web view, two pages.** Both pages show the same embedded shell. The window tells the shell which section to show through `feed:focus`: kind `post` for the Feed and kind `goal` for the Goals, with an empty ID when the path names only the section. The shell has no section switch of its own, and it remembers each section's selection. Moving between the two sections fades the old page out instead of sliding, so only one page holds the web view at a time.
3. **Every control does something visible.**
   - A link to a goal (a post's goal pill, or an evidence pill on a post) opens it in the Goals section and carries an ↗ mark.
   - On a goal's own page, an evidence pill is a plain label.
   - Links to `/session/{id}` resolve to `/goals/{goal}`.
4. **Nothing hides.**
   - Evidence pills show the branch and the files it touched in plain text: the first path, then "+N more". The `#entries` span is gone.
   - Tooltips carry only what a label already says, or a full timestamp.
   - Branch rows do not carry git branches.
5. **No repetition.**
   - A goal row's status line gives the status.
   - Its "now" line (`goal.Now`) names the branch that needs the user, failed or runs, along with what that branch is doing. Otherwise the line is empty.
   - The row's footer gives progress and the git branch.
   - On the goal page, progress heads the Branches list and appears nowhere else.

## Consequences

- Each concept has one home: posts in the Feed, goals and their branches in the Goals section. The sidebar is pure navigation.
- With 6+ goals the sidebar no longer grows. The Goals list scrolls in its own page.
- A post that serves a goal still names that goal, as a link to the other section.

## Alternatives considered

- **Keep goals in the sidebar and drop the Goals page.** Rejected: the sidebar is too narrow for a goal's status, now line and progress, and a goal still needs a page for its document and comments.
- **Keep goals in the sidebar and in the feed's Goals mode.** Rejected: the same list in two places, with different state.
- **Scroll to and flash the branch when its evidence pill is clicked on the goal's own page.** Rejected: the branch list is on the same screen, so a pill that jumps in place adds an interaction without adding information.

## References

- [`010-superagent-owned-goals.md`](010-superagent-owned-goals.md)
- [`009-microfrontend-surfaces-and-goals.md`](009-microfrontend-surfaces-and-goals.md)
- [`../frontend/ui-patterns.md`](../frontend/ui-patterns.md)
