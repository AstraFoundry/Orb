# Voice rest, wake, and a short home stage

## Status

Accepted

## Context

Orb's home stage renders the live conversation. A long spoken answer became a wall of text on that stage, while the Feed is where writing belongs. Orb also stayed listening after an exchange was finished, and a resting Orb never opened a session for a reminder or timer that needed to be said aloud.

The voice prompt already asks for one or two sentences. The stage still stored every response chunk in full. Proactive speech only queued while an audio session was already open.

## Decision

The fixed voice prompt names three more core tools:

- `rest` — Orb has nothing further to hear or say. The host applies it when the current reply goes idle, so the closing sentence is not cut off. If no session is open, it applies at once. User speech before that idle cancels it.
- `wake` — Orb needs to listen and speak, for example because a timer or result needs to be said. Same deferral while a session is open. If no session is open, the microphone opens at once.
- `post_note` — `say` is the one or two sentences for the stage and for speech. `body` is the full note, posted as a quiet brief.

The daemon also shortens any assistant turn that runs past two sentences or 180 characters. The stage and the saved turn keep the short line. The full text is posted to the Feed, coalesced by a hash of the body so a tool call and the length cap do not create two posts. User turns are unchanged.

While proactivity is not Quiet and quiet hours are not in effect, a resting Orb opens the microphone when the scheduler has an unspoken notice or an unheard trigger result. The next tick then queues that notice. `result:` feed rows are not queued as a second announcement; opening the session lets the task watcher speak them.

## Consequences

- The home stage stays short even when the model ignores `post_note`.
- A timer can be heard without someone opening the microphone first.
- Rest waits until the reply finishes, so a tool call does not cancel the session before its result returns.
- Quiet mode and quiet hours still do not speak unprompted. `wake` from the model still opens the microphone when Orb itself decides to talk.

## Alternatives considered

- Editing the home view to hide long turns. The UI would still be storing and speaking the wall. The daemon is the owner of what a turn contains.
- Applying `rest` inside the tool call. That cancels the session before the tool result is delivered.
- Making `post_note` an optional tool. Optional tools stay out of the fixed prompt, so the model would not know to call it.

## References

- [Product](../project/product.md)
- [Architecture](../project/architecture.md)
- [ADR 004](004-operational-feed-and-attention-policy.md)
- [ADR 007](007-voice-first-superagent-harness.md)
