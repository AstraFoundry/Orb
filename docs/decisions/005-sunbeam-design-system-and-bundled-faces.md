# ADR 005: Sunbeam design system and bundled faces

## Title

Adopt AstraFoundry's Sunbeam design system (`github.com/AstraFoundry/design/packages/mygo/sunbeam`) with bundled Fraunces, IBM Plex Sans, and JetBrains Mono fonts.

## Status

Accepted

## Context

Orb is part of AstraFoundry's desktop product family alongside Arion. The UI needs a coherent visual language across light and dark appearances, clear hierarchy without decorative chrome, predictable typography independent of installed user fonts, and calm motion that never distracts during voice use.

## Decision

1. **Sunbeam tokens and materials.** Resolve all colors from `sunbeam.Light()` / `sunbeam.Dark()` in `apps/desktop/ui/shared/theme` (adding only `Warning` orange). Keep chrome flat (`kit.Card`, `FlatFace`) and use raised `sunbeam.Panel` / `sunbeam.Dialog` strictly for floating layers (such as unanswered permission requests and the new-task dialog).
2. **One yellow per screen.** Reserve `yellow-500` (`Accent` / `OrbLit`) for the awake Orb on the home screen or the single primary action on other screens.
3. **Bundled OFL faces.** Embed `Fraunces-Display.ttf`, `IBMPlexSans-{Regular,Medium,SemiBold}.ttf`, and `JetBrainsMono-Regular.ttf` in `apps/desktop/ui/shared/typography/fonts/` via `go:embed` and register them once at startup (`typography.Register()`). Simplified Chinese falls back to system faces.
4. **Nothing moves without input.** Animate only in response to real audio levels, real waiting (working sessions, thinking phase, learning skill), or discrete user transitions, honoring `ReduceMotion`.

## Consequences

- Visual consistency with AstraFoundry's web and desktop products out of the box.
- Deterministic headless snapshot rendering (`make snapshots`) because fonts are embedded in the binary.
- Modest binary size increase from embedded TTF files (OFL-licensed, notices kept alongside fonts).

## Alternatives considered

- **System SF Pro only:** Rejected. Loses Sunbeam's Fraunces display voice and IBM Plex Sans / JetBrains Mono typographic identity, and causes font differences across machines.
- **Custom dark-only glassmorphic voice UI:** Rejected. Conflicts with Sunbeam's warm ink light/dark system and forbids `backdrop-filter` glass and glows.

## References

- [`../frontend/design-system.md`](../frontend/design-system.md)
- [`../frontend/ui-patterns.md`](../frontend/ui-patterns.md)
