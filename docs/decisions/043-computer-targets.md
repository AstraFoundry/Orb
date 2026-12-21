# 043. Separate Orb page state from desktop evidence and application launch

## Status

Proposed for signed macOS acceptance. Refines [ADR 013](013-open-page-as-orb-tools.md), [ADR 035](035-front-window-control.md) and [ADR 039](039-model-visual-context.md).

## Context

The selected Orb route remains available when the dashboard is hidden. App activation also survives closing or minimizing the last window. Neither observation proves what is visible. Opening an app can require no existing window.

## Decision

With Cascade context selection enabled, only the Orb page mode exposes page content and page tools to the model. [ADR 047](047-setup-navigation.md) permits a local navigation-only exchange after a confirmed control prerequisite. The current page version counts as seen only when that summary is requested or the page is read. Resolve references before constructing a display question. For the screen answer retain the base instructions, current request and fresh tool exchange. Earlier page data, injected updates and old answers cannot serve as substitute observations. Other providers retain their page channels with explicit visibility limits.

For a standalone application launch, require the proposed name in the current request. Bind it outside provider arguments and use the existing computer session, review and input gate. The Mac resolves a unique app locally, displays the name and path, rechecks the target and foreground owner and requests one activation through NSWorkspace. Report a foreground change only after checking the bundle identifier and path. No executable, URL, document or arguments are accepted from the model. A failed activation never grants another step.

## Consequences

A desktop question can still show Orb if its window is genuinely visible. Window-only reads cannot promote themselves to whole-screen captures. A named launch needs a local decision. Apps outside standard application folders, ambiguous names and an unconfirmed foreground change may require user intervention.

## Alternatives considered

Always including the dashboard mixed unrelated evidence. Automatically switching to the last active app could expose the wrong document. Inferring occlusion from the foreground PID gave incorrect guidance. Arion's IME uses NSWorkspace for app activation. Orb reuses that approach with its own review and verification checks. See the [comparison and trial evidence](../research/computer-use-harness.md).
