# ADR 010: Superagent-owned goals with branch tasks; the user never addresses sub-agents

## Title

Only Orb's superagent (the Main Agent) opens, aggregates and dispatches goals. A goal holds the user's requests it folded in and the branch tasks it split the work into. The user talks to Orb only: no UI path starts, prompts, mentions or opens a sub-agent.

## Status

Accepted (amended by 018)

- Amends [ADR 009](009-microfrontend-surfaces-and-goals.md) §1 (who creates a Goal and what it aggregates) and §2 (Human Reply = Steer no longer routes by `@Agent`).
- Extends [ADR 007](007-voice-first-superagent-harness.md).
- Amended by [ADR 018](018-live-timelines-for-branch-sessions.md) for read-only viewing of a branch session from the goal's workflow canvas. The user still never talks to a sub-agent.

## Context

ADR 009 made the Goal the primary user-facing unit, but the shipped M2 code still treated a goal as a bundle of sub-agent sessions the user drives directly:

- The sidebar showed one "new task" button per mounted agent (an agent picker dialog, ⌘N), sessions folded under each goal, and an "Other sessions" list for sessions no goal claimed.
- `/session/{id}` let the user read and prompt a sub-agent's session directly.
- Feed comments routed to whichever agent the user `@mentioned`; "Ask review" picked a reviewer agent on the client (`Store.ReviewRequest`).
- Nothing in `orbd` ever opened a goal or linked tasks to one (`SetGoalSessions` had no callers); the desktop derived "goals" from sessions sharing a worktree.

That is the "user hands work to a sub-agent" model. Orb is meant to be the superagent: the user states outcomes; Orb decides the plan and the hands.

## Decision

1. **The superagent owns goals.** The Main Agent (`packages/core/agent`) sees the owner's active goals with their branches before planning. For each objective it either attaches the request to an existing goal (when it serves the same outcome), opens a new goal, or merges duplicate goals. Brief Q&A without dispatch creates no goal.
2. **Goals have branch tasks.** `domain.Goal` carries `Requests []GoalRequest` (the user's requests folded in) and `Tasks []GoalTask` (branches; `ParentID` lets a branch branch again; `DependsOn` orders them). Every `dispatch_agent` call names its goal and branch; dispatching without a goal is rejected. A branch records its executor (`AgentID`, `SessionID`, `Branch`) as Orb's bookkeeping.
3. **Goal status derives from branches** (`domain.GoalStatusOf`): any branch waiting on the user, or a failed branch nothing retries, needs the user; any queued or running branch keeps it active; branches waiting only on CI, reviews or deploys leave it waiting externally; settled with one done completes it; all cancelled archives it.
4. **Wire contract.** `GET /surface/goals/{id}` carries `"tasks": {"tasks": [GoalTask], "requests": [GoalRequest]}` from server-owned `.state/tasks.json`; `sessions.json` stays in sync with the branches' sessions.
5. **The user never addresses a sub-agent.**
   - Desktop: goals and their branches live in their own Goals section ([ADR 011](011-feed-and-goals-as-separate-sections.md); this bullet first had the sidebar list goals and unfold their branches); there is no agent picker, no loose-session list. ⌘N focuses Orb's own composer. Links to a session resolve to the goal its branch serves. [ADR 018](018-live-timelines-for-branch-sessions.md) lets the user open a branch's session from that goal and watch it. The page is read-only: it does not prompt, steer, or answer the sub-agent.
   - Feed: replies, answers and review requests go to Orb; `@mentions` neither autocomplete nor route. Agent-authored comments and evidence pills are labelled as Orb and the branch they came from, never the agent.
   - `orbd`: every human comment, answer and review request on a goal or post becomes an unpinned superagent task with the goal's context; Orb chooses any reviewer (read-only, `depth=1` from ADR 009 still holds).
6. Choosing which agents Orb may use (onboarding and Settings → Hands) stays: that configures Orb's hands; it is not talking to them.

## Consequences

- One voice and one counterpart: the user follows goals, branches and outcomes, and steers by talking to Orb.
- The Main Agent's prompt grows by a bounded active-goals digest; goal bookkeeping becomes part of every dispatch.
- Dispatch is gated ([ADR 017](017-dispatch-gate-for-goal-branches.md)). The runtime, not the model, decides whether a branch starts, replays, attaches, or waits on its dependencies. A repeated assignment is not submitted twice, and a branch left `running` by a crashed receipt can be started again.
- The desktop no longer derives goals from sessions. Against an older `orbd` without branch tasks, each session of a goal stands in for one branch.
- Sessions no goal claims are not shown at all; anything worth the user's attention must reach them through a goal or a feed post.

## Alternatives considered

- **Keep the agent picker as a power-user escape hatch.** Rejected: it reintroduces two counterparts and bypasses goal aggregation.
- **Let the client keep choosing reviewers via `@mention`.** Rejected: routing is the superagent's decision and needs the goal's context, which only `orbd` has.
- **Derive goals from worktrees on the client.** Rejected: aggregation is a planning decision, not a filesystem coincidence.

## References

- [`009-microfrontend-surfaces-and-goals.md`](009-microfrontend-surfaces-and-goals.md)
- [`007-voice-first-superagent-harness.md`](007-voice-first-superagent-harness.md)
- [`../project/product.md`](../project/product.md)
