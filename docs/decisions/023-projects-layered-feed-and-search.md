# ADR 023: Projects, a layered Feed with one queue, live cards, and search

## Title

Orb's superagent files goals into projects it names itself. A project is something the user cares about, not a repository. Goals also carry a few topic tags. The Feed has three layers: a queue of everything that waits on the user, Orb's briefs, and activity. A goal keeps one live card in the Feed. Both sections are searchable with facets. Settled goals archive themselves.

## Status

Accepted

- Amends [ADR 011](011-feed-and-goals-as-separate-sections.md): the Feed's filter chips become a view menu (Inbox, Activity, Archived) plus saved searches. The Goals list groups by project.
- Amends [ADR 012](012-proactive-offers-feed-approvals-plugins.md) §2: Home pushes only blocking and worth-a-look cards; quiet ones stay in Activity.
- Amends [ADR 014](014-decisions-in-goal-comments.md) §4: the Feed lists every question asked in a goal's comments, in its "Needs you" queue. The goal still pins and answers it in place. The queue is the one list of what waits on the user; the goal is where that question lives.

## Context

A review of the Feed and the Goals (2026-12-10, the "Goal·Feed" deck) found these problems:

- **Goals were not grouped.** They had no grouping or project marks. With a dozen goals the list read as one undifferentiated stack.
- **There was no search.** Filter chips only.
- **The Feed mixed three kinds of things.** It carried items with different costs to the user in one list behind one badge: what waits on them, what Orb reports, and what merely happened. Every task result became a post of its own, so one goal could fill the Feed.
- **Approvals hid in goal comments.** Since ADR 014, a question lived only in its goal's comments, so finding every open approval meant opening every goal.
- **There were no tags.**
- **Goals that were done stayed in the list forever.**

The user also set two rules:

- **A project is not a repository.** A product spans several repositories. A trip or a move has none.
- **The superagent finds names and icons itself.** No hard-coded rules should pick them; a rule table that matched well-known icon paths and manifest names was rejected.

The design follows what comparable products converged on:

| Pattern | Products |
| --- | --- |
| Project as the main axis | Codex app, Claude Code desktop, Linear |
| Layered urgency | Bloomberg First Word, PagerDuty severity |
| One action inbox that empties | Linear Triage, GitHub notifications, Superhuman |
| One updating record per subject | PagerDuty incidents, Linear's inbox per issue |
| Faceted search with saved views | Datadog, Linear, GitHub |

## Decision

1. **Projects and tags** (`packages/core/project`, `domain.Project`, orbd `projects.json`).
   - **What a project is.** A registry holds the projects, each goal's filing (project, tags, the folder its work runs in) and the tag vocabulary. A project has a name, an icon (an image file path) and zero or more sources (folders or repositories).
   - **The superagent decides.** The Main Agent gets `file_goal` (project, tags, source, icon), `merge_tags`, and `open_goal`'s `project`/`tags`. It also gets read-only `look_in_folder` and `read_text_file`, served by `infrastructure/folders`. That adapter reads only inside the home folder, never `~/Library` or secrets, and caps what it returns. Its context lists the `projects`, the `tags` in use and the `unfiled_goals` with their folders. orbd only checks what it is handed: an icon must be an existing image of at most 1 MB in the home folder; a source must be an existing folder there.
   - **The only automatic step.** A goal whose session runs in a folder that a project already counts as a source joins that project. A linked worktree resolves to its main working tree. This repeats the superagent's earlier choice; it is not a guess. A filing the superagent made by hand is never moved by it.
   - **Tags.** Tags are normalized (`area:voice`). At most 20 may be in use and 4 per goal. Past the cap, a new tag is refused with the list to reuse. Merged spellings keep resolving to the tag that stays.
   - **To the window.** `GET /surface/projects` serves the registry, with icons as data URLs.
2. **One queue** (`runtime.Store.Decisions`). Every pending comment ask, on any goal or loaded post, is a row in the Feed's "Needs you", oldest first. Blocking posts follow; a blocking post whose goal already has a question in the queue reads as a brief instead.
   - **On the stage.** A question shows as the raised decision card: its project and source, the question, the literal command, then the choices with Orb's recommendation in yellow. ⌘↵ takes the recommendation and 1–9 the others.
   - **Undo.** An answer waits five seconds with Undo in the toast, then goes. It is flushed at once if the page hides. The queue then moves to the next question.
   - **Badge.** `FeedBadge` counts each waiting question once.
3. **Three layers** (`runtime.LayerOf`). Now is a blocking post. Activity is a quiet or muted post that is not pinned. Brief is the rest. The Inbox view shows Now then Briefs, and a brief carries an unread dot until opened. Activity and Archived are views in the menu. Home pushes only non-quiet cards (`Store.PushedCards`).
4. **Live cards.** The composer routes a task's result to the goal its request was filed under (`RouteTask`, topic `goal:<id>`). Each goal keeps one post, and later results add to it as comments. The row's second line is the latest update. On reopening, a "Since you last looked" line marks what is new. Last-seen times are kept per viewer in the web view's storage.
5. **Search** (`ui/features/search`, `FeedBridge.Search`).
   - **Syntax.** Free words match a post's or goal's document, comments, branches and requests. `project:`, `tag:`, `is:` (needs-you, blocked, running, done, failed, archived, pinned, muted, decision, now, brief, activity) and `kind:` narrow it. Quoted phrases keep their spaces.
   - **In the shell.** ⌘K or `/` focuses the field. A search looks across every view of the section, and the user can save it as a view in the view menu.
   - **For Orb.** Orb gets a `search` page tool and, in the Feed, a `view` tool, so a spoken "find last week's ACP approval" works.
6. **Lifecycle.** orbd archives a completed goal that stayed quiet for seven days (`Store.ArchiveSettled`, hourly). Archived goals stay searchable.
7. **The brief contract.** Layer 1 of the post writing spec says:
   - the headline states the conclusion;
   - at most three takeaways, each with a number, file or name;
   - an alert only when the user must act;
   - then evidence and the next step.

## Consequences

- **Grouping.** The Goals list groups by project, with the icon the superagent found, and goals in no project sit last. The Feed's top always says what waits on the user, across every goal.
- **Filing costs the model a turn.** A goal is unfiled until the superagent files it, which happens on its next run that sees `unfiled_goals`.
- **Not done:**
  - the morning digest (settled by [ADR 024](024-agent-subscriptions-glyphs-folding.md): the superagent subscribes to one itself);
  - focus-mode quieting;
  - using open and mute signals to tune pushes;
  - project icons, search and the queue on the native fallback page. It groups goals by project under a folder mark and keeps its own filter chips.

## Alternatives considered

- **Project = repository** (Codex, Claude Code). Rejected by the user: products span repositories, and consumer tasks have none.
- **A table of icon paths and manifest parsers.** Rejected by the user. The superagent looks for itself, and orbd only checks the file.
- **Moving decisions out of goals entirely.** Answering in context on the goal stays useful. The queue is the list; the goal is where the question lives.
- **Rewriting a live card's body on every result.** That needs a model call per event and loses history. Results are comments on the card, and the row and the "since you looked" line surface the newest.

## References

- [ADR 010](010-superagent-owned-goals.md), [ADR 011](011-feed-and-goals-as-separate-sections.md), [ADR 012](012-proactive-offers-feed-approvals-plugins.md), [ADR 013](013-open-page-as-orb-tools.md), [ADR 014](014-decisions-in-goal-comments.md), [ADR 022](022-comments-answered-in-thread.md)
- `packages/core/project`, `packages/core/agent/goals.go`, `apps/orbd/infrastructure/surface/projects.go`, `apps/orbd/infrastructure/folders`, `apps/desktop/ui/shared/runtime/decisions.go`, `apps/desktop/ui/features/search`, `apps/desktop/ui/pages/feed/shell/app.js`
