# ADR 022: Comments are answered in their thread; follow-ups read as comments; internal links

## Title

Orb answers a comment in that comment's thread. What the user adds to a goal later reads as their comment, not as a separate "You asked" list. Orb names goals and posts with `orb://` links that the shell draws as pills.

## Status

Accepted

## Context

A review of the Goal page (2026-12-10) found four problems:

- **A blank composer still sent.** With the field empty, **Ask review** posted a canned "Please review this against its evidence." as the user's comment. Nothing stopped a blank comment on the server either.
- **"You asked" repeated the brief.** The first request is what opened the goal, so the brief already says it. Later requests were stored as the superagent's objective. For a comment, that was the runtime's English wrapper ("The user wrote on goal …. Reply as Orb. …"), not the user's words.
- **Replies went to the Feed.** A comment became a superagent task. The task's result was published as a new Feed post. It reached the comment's thread only when the task joined one already running. For example, a user asked in a goal's comments for a new goal. Orb opened it but never answered in the thread, and the thread showed nothing about it.
- **There was no way to link.** Orb could not point at the goal it had just opened.

## Decision

1. **Nothing blank is sent.** The composer's send button shows only when there is text, and Enter does nothing without it. Ask review sends the user's text, rests while the field is empty, and its tooltip says to write what to check first. The surface store refuses a blank comment with `ErrInvalid`.
2. **Every comment is answered in its thread.** `surfaceReplyHandler` watches the task each comment, answer or review request starts. When the task settles, it posts the result as Orb's reply under that comment; a joined task answers every comment that joined it. `taskNotice` makes no Feed post for a task whose conversation is `<kind>:<id>`, the conversation of a comment.
3. **Goals keep the user's words.** `task.SubmitOptions.Request` and `task.Task.Request` carry the comment's text. `open_goal` and `attach_goal` record it, falling back to the objective. `domain.GoalRequest.Conversation` records where the user asked.
4. **No "You asked" list.** `goal.FollowUps` takes the requests after the first and leaves out those made in this goal's own comments. They appear among the goal's comments by time, as the user's comment, tagged "Said to Orb" or "From a comment" (a pill to that post or goal), with no Reply. Requests stored before this change as the runtime's wrapper are skipped.
5. **Internal links.** `orb://goal/<id>` and `orb://post/<id>`, as a Markdown link, a bare address or a LiteXML `a`, render as a pill that opens the item in its own section. When the task opened or attached a goal other than the one it answers on, the reply's prompt asks Orb to name it as `[title](orb://goal/<id>)`. The runtime appends any such link the reply lacks.

## Consequences

- The thread is the conversation: a question and Orb's answer stay together. The Feed loses the replies that used to become posts.
- A follow-up said by voice is Orb's paraphrase of the request, not the user's exact words. Its tag says so ("Said to Orb").
- The native fallback page shows follow-ups. It leaves `orb://` links as text.

## Alternatives considered

- **Keep "You asked" without its first entry.** This keeps two places for the user's words about one goal.
- **Give the superagent a comment-reply tool.** This leaves answering to the model, so a reply can still be lost. Posting the settled result is deterministic.
- **Show Ask review always enabled with the canned text.** This is the behaviour the review reported as sending from an empty box.

## References

- [ADR 010](010-superagent-owned-goals.md), [ADR 014](014-decisions-in-goal-comments.md)
- `apps/orbd/internal/runtime/surface.go`, `apps/desktop/ui/entities/goal/goal.go`, `apps/desktop/ui/pages/feed/shell/render.js`
