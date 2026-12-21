# 044. Resume a request blocked before desktop access

## Status

Proposed for signed macOS acceptance. Extends [ADR 043](043-computer-targets.md).

## Context

The launch selector requires the app name to occur in the current request. After Orb asks for computer control the user often replies with a short acknowledgment or a continuation. That reply has no application name. Separately, the System Settings sidebar can select a row before the detail pane changes. A user-facing response alone cannot identify the decision, observed controls or input that produced it.

## Decision

Retain one original request in daemon memory for at most three minutes. Only a verified control-off receipt on launch or an initial observation can qualify. An immediate continuation can use that request even when switching between text and speech. Consume it on the next user turn. A newer request, refusal, lost receipt or successful input grants no continuation. Keep the original deadline if access is still off. Exclude file capture, Save, keyboard-only and overlay-only operations from window resumption. The request grants no review, image sharing, control ID or previous frame. Recheck access and local approval as usual.

Cascade requests fresh controls when a window task has no successful automatic observation. The host searches labels with or without hyphens while retaining the original ID and label checks. System Settings navigation adapts Orca's VisibleRowSelection and RowSelectionClick to the foreground review policy. Use a single native selection write when supported. Require the same sidebar, focus, selection, geometry and actual hit-tested row before a native write. A changing detail panel can otherwise invalidate every review. Physical clicks retain the ordinary full comparison. Wait for the selected row and pane title to agree. An uncertain result stops the step. Selection alone cannot establish a switch value.

Passive reads stop before opening the System Settings accessibility tree, including during reviews and live frame validation. A foreground check precedes cache reuse. Starting an interactive walk from the window preserves ancestor scroll-area clips even when a nested list has focus. Adapt Orca’s visible-row filtering but omit its all-rows fallback for virtualized Settings lists. Expanding offscreen descendants can expose text without an actionable row. Prefer a visible sidebar row. For Wi-Fi, Bluetooth, Network and VPN outside the sidebar viewport, expose a unique enabled command only from the native View menu. Recheck the menu and foreground window after approval, perform a single native press and verify both selection and title. Never supply a coordinate fallback for a menu command.

When two actions are blocked by changing views without intervening progress, Cascade stops before another input proposal. A delivered step resets this count. See [ADR 046](046-desktop-recovery.md). A change in scroll position alone does not establish physical input.

Adapt Arion's filtered event queue and bounded local storage for diagnostics. The daemon records a routing decision, the host's control projection and target, preview availability and receipt metadata. Use closed vocabularies and never store an arbitrary command, control label, tool result or screen capture. See [local diagnostics](../operations/local-dev.md#desktop-diagnostics).

## Consequences

A continuation after an unrelated instruction or a daemon restart requires a new request. Applications with inaccessible or unrecognized controls can still need manual intervention. A withheld image cannot be reconstructed from diagnostics. The trace distinguishes a host observation from a verified outcome. It cannot establish how the model interpreted a picture.

## Alternatives considered

Replaying an old tool call could repeat delivered input on a different surface. Unrestricted history could turn an unrelated mention into a new task. Recording screenshots by default would retain personal content and secrets.
