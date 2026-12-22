# 049. Bind corrections and answers to a desktop request

## Status

Proposed for signed macOS acceptance. Extends [043](043-computer-targets.md), [044](044-computer-continuation.md) and [048](048-desktop-task-approval.md).

## Context

A desktop request can have a browser, destination and pending question. Requiring the user to name the app again on every turn caused a correct confirmation to end before the first observation. A malformed keyboard proposal could also lose the field evidence before the planner could repair it.

## Decision

Cascade selects the relationship of the current utterance to the previous request before offering any tools. The selector receives bounded, untrusted references and only the decisions available in that state.

- Only the dedicated `activate_app` field can name an application to activate. It must come from the current user request. A visual `subject` cannot trigger an application launch. A proposed app absent from that request gets one non-executing selection retry. A failed repair has no desktop tools.
- A verified app can supply a reference for an explicit revision. The selector must cite the new operation or target from the current user text. A clarification takes a tool-free turn. Only a pending question enables confirmation. Even a short response during playback can reach the selector. This grants no approval.
- A fresh window can reveal another required choice. An eligible control turn with a current view can propose a local clarification. A failed guidance mark can request a target distinction while keeping the same input restrictions. It must be the only proposal. A separate tool-free reply asks the question. No step is sent to the host.
- The daemon takes one candidate at the next user turn across voice and typed sessions. It retains the original user request, bounded updates, verified app, progress category and latest question in memory for up to three minutes. Revisions keep the original deadline. A generation check discards late publications. An unrelated turn, refusal, loss of binding or uncertain delivery retires the candidate. A blocked prerequisite has its own one-use resume decision.
- Continuation issues a new observation restricted to the verified app. Never replay an old operation, frame, identifier, input or approval. The runtime rechecks the selected tool family and local constraints. A previous search term alone cannot qualify for automatic review in the current turn.
- A typed replacement cancels local tools and takes the previous reference atomically in Cascade. Explicit stop still discards the active response. No pending approval transfers.
- For literal searches, bind the proposed value to the current user's words. A value copied from history gets one isolated extraction attempt without prior dialogue or executable operations. A pending question must include its selected literal before publication. Check focused search fields against the confirmed value and veto mismatched Return. An edit-only task ends after verification.
- The selector can identify a terminal Save or restoration. Shortening a report or continuing a partial Undo also requires the matching host receipt. The planner sees switch results and decides whether the task has more steps.
- Validate a keyboard proposal before consuming the current browser frame. Give the planner a bounded chance to repair bad parameters. A delivered search Return requires a new observation of the same browser even when the view changed immediately. Verify a possibly delivered operation without resubmitting.

## Consequences

A bad selection can cost another model request. Ordinary use no longer depends on a browser-name list, a continuation phrase list or a fixed app question. The model can still misunderstand a correction. A missing binding prevents automatic continuation. Desktop authorization, explicit negative limits, speech arbitration, output protection and adapters without the selector remain independent.

## Alternatives considered

Searching all prior messages for an application could switch to an unrelated window. Reusing a previous approval would authorize input without checking the new request. Replaying typed text after a lost response could submit twice.

## References

- [Qwen Live Harness clarification and task scope](https://github.com/QwenLM/Qwen-Live-Harness/blob/b2d17b8706b226ff7792683ecd8f050f18f9752e/packages/qwen-live-harness/src/realtime/instructions.ts#L47-L55) and [Qwen Audio Agent task updates](https://github.com/QwenAudio/qwen-audio-agent/blob/4e367b9865f7bea08bb79d97b894b54ad4663cf1/config/frontend-agent/PROMPT.md#L34-L66). Orb keeps desktop references local.
- [LiveKit candidate-bound confirmation](https://github.com/livekit/agents/blob/4d39fd3fb996246eaa21d0ca7d4f0500b59dad38/livekit-agents/livekit/agents/beta/workflows/email_address.py#L110-L155) and [argument validation](https://github.com/livekit/agents/blob/4d39fd3fb996246eaa21d0ca7d4f0500b59dad38/livekit-agents/livekit/agents/llm/utils.py#L684-L723). Orb adapts these patterns to the existing Go selector and receipt loop.
- [Verification methods](../quality/testing.md#desktop-dialogue-and-browser-navigation).
