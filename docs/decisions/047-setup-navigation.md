# 047. Open the relevant Orb settings group for blocked requests

## Status

Proposed for signed macOS acceptance. Extends [013](013-open-page-as-orb-tools.md), [043](043-computer-targets.md) and [044](044-computer-continuation.md).

## Context

A request to launch an application can fail before input when computer control is off. The user may be speaking while Orb is hidden. A verbal request to enable control leaves them to find a switch or an outstanding macOS grant.

## Decision

Use the existing AG-UI tools and page version checks. A successful `go_to` brings Orb forward. The Settings page scrolls once to the requested group even if it was already open. It leaves controls unchanged.

In page conversations, ask the agent to navigate to the advertised destination when a requested action needs the user's setup. Advice, quoted text, refusals and unknown failures do not request navigation.

In Cascade, a structured `off` receipt for launch or the initial observation has a narrower path. If the turn permits both page tools, request `look_at_page` with `navigation_only`. This returns only the read-only `go_to` declaration and limits subsequent use to that tool until the normal page is read again. Request `computer_use` only if advertised. Neither the page contents nor the navigation exchange enters the desktop model's inputs. A positive response allows a location-specific cue. Only resumable requests offer continuation.

[ADR 048](048-desktop-task-approval.md) extends this path to disabled screen viewing, missing Screen Recording access and known unavailable agents.

## Consequences

The user retains control over permissions and switches. A missing or changed page, an older client without the destination, or an unavailable host leaves the ordinary setup cue intact. Navigation alone cannot resume a task.

## Alternatives considered

Matching localized output would allow a quotation to trigger navigation. Giving the desktop model all page tools could mix private page data into desktop reasoning. A separate unversioned route would lose the existing stale-page check.

## References

[Computer permissions](../project/product.md#computer-permissions-on-macos) and [headless UI tests](../quality/testing.md#2-headless-ui-tests-and-snapshots-uitester).
