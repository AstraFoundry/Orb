# 039. Resolve visual intent before acquiring a picture

## Status

Proposed. Implemented for Cascade sessions with a connected desktop host and visual tools. Native realtime providers select tools directly.

## Context

A literal name lookup cannot locate a landmark in a photograph without a caption. A window observation also depends on which app has focus. Earlier routing could choose both the target and the tool before inference, drop a completed mark from the next turn, or discard a new request made in the same breath as a complaint.

The [Skydive field evidence](../research/orb-intent-audit.md) supports separating command history, pictures and display or window targets. The Qwen Live Harness visual path scopes a view to one request. Orb adapts these boundaries to its existing host permissions and receipt channel. The selection protocol below is specific to Orb.

## Decision

1. Ask the conversation model for one [context proposal](../../apps/orbd/infrastructure/realtime/cascade/context.go) using the final request and at most ten previous dialogue messages, each shortened to 600 characters. Separate the current request from reference data. Exclude raw tool calls, tool results, page state, control IDs and pictures from this step. Publish completed history before the completion event.
2. Validate the mode and subject, restrict the available tools, then check the actual call before dispatch. Unknown or malformed proposals grant no tools. Conversational replies and objections have no tools. A direct stop remains available without inference. Final words, explicit refusals, scope, local review and host permissions remain independent requirements.
3. For a display question obtain a fresh main-screen description. For a window request keep the observation within the window. Prime only the selected window path. Keep literal captions and named windows on the local path in [ADR 038](038-display-targets.md). A sketch uses [ADR 037](037-display-ink.md) without a picture.
4. For an object, request a single private display frame. A separate [visual request](../../packages/core/perception/locate.go) receives the current picture and resolved subject without tools or conversation history. Accept one bounded rectangle, missing or ambiguous. Never substitute text search for a missing object.
5. The [display board](../../apps/desktop/infrastructure/computer/display_region.go) verifies a single-use frame, the input gate, display identity and local pixel tiles covering the proposed area before rendering. The model has no frame token. An expired, changed, interrupted or unverified request cannot draw a ring. The mark grants no mouse or keyboard capability. Only a confirmed host receipt earns a pointing cue.

## Consequences

Screen-enabled Cascade conversations add a small model request even on ordinary turns. Provider latency, cost and selection errors remain possible. A pictured object sends a full primary-display image to the configured image model when screen access is enabled. The host verifies freshness and placement bounds. Semantic identity still depends on the model. A moving subject can fail the freshness check. A repeated request needs a new observation.

## Alternatives considered

Adding more noun lists cannot resolve pronouns or distinguish a caption from a pictured object. Sending an unconditional view on every turn would disclose unrelated content. Giving image coordinates to the control tool would bypass local control identity checks. The passive overlay uses a separate operation.
