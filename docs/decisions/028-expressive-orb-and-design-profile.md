# ADR 028: An expressive Orb with a design profile Orb can change

## Title

The Orb gets a face, materials, colors and gestures. They come from one design profile (`Settings.Orb`) that the user sets in Settings and that Orb changes itself through a voice tool. Orb also shows feelings for a moment through a second tool.

## Status

Accepted

- Amends the Orb figure in [design-system.md](../frontend/design-system.md): "nothing moves without input" becomes "life moves in beats, and nothing is drawn between them".

## Context

- **The ball said little.** It showed only awake or asleep, sound, and a thinking sweep. Users read companions like xAI's Grok bot through their eyes: attention, mood, reaction.
- **References.** The research covered these open recreations and libraries:
  - jeremy-prt/bloub (MIT, Vue SVG): one body plus two eye shapes morphed through presets, a clock-free `sample(t)` engine, and a timeline editor.
  - iduu/grokbot-animation: a state, text and rotate timeline DSL.
  - ngocdevv/grok-bot-emoji (Skia).
  - FluxGarage RoboEyes: moods, one-shot animations and an auto-blinker.
  - esp32-eyes: weighted emotions, with eye presets for height, slope, radius and offset.
  - The grokbotexplained catalog: 16 expressions, 15 states and 6 working moods.
- **What they share.** They are flat 2D shapes, the vocabulary is hard-coded into components, and they animate every frame.
- **What Orb needs.** It is a lit 3D sphere and draws on the GPU. It must stay cheap at rest and honor reduced motion. The user also asked that Orb be able to change its own look.

## Decision

1. **The contract** (`packages/core/orbstyle`).
   - `Style` holds material, color (`#RRGGBB`), eye style, resting mood, liveliness and reactivity. The zero value is Orb's own look.
   - The vocabulary is data: `Materials`, `EyeStyles`, `Expressions` (18), `Gestures` (10) and curated `Swatches`.
   - `Patch` and `Apply` check every value, so a bad value is refused and the style stays as it was.
   - `RampOf` derives the terminator and core tones from one color.
   - The profile persists as JSON in `settings.orb_style` (migration 007).
2. **Presence** (`domain.Presence` in `State`). This is what Orb chose for the moment, in one of two forms:
   - an expression with an intensity, held until `Until`, plus a gesture;
   - a sequence of up to 8 beats (each a face, a gesture and a length), played in order from `Started`. This takes the timeline idea from iduu/grokbot-animation and bloub's editor.

   A counter grows with every gesture or sequence, so the same one asked twice plays twice. Presence lives in orbd's memory, not in the store.
3. **Two voice tools** (`apps/orbd/internal/runtime/appearance.go`). Their enums come from the contract, so a new expression reaches the model with no change to the tools.
   - `express`: an expression, a gesture, or both, for 1–20 s; or a `sequence` of beats for a small performance. It is meant to go alongside speech, not replace it.
   - `set_appearance`: patches the profile through `UpdateSettings`. It is used when the user asks for a new look or invites Orb to choose one. The user undoes it under Settings → Appearance (Reset).
4. **The renderer** (`apps/desktop/ui/widgets/orb`).
   - **Face.** One parametric eye (size, roundness, top-lid slope, lid, lower-lid arch, heart). An expression is a table entry for both eyes plus gaze, roll, squash, blush, glow and bob. Faces blend, and a slightly under-damped spring morphs between them, so changes land with weight. bloub uses exponential ease-outs instead.
   - **On the sphere.** The eyes are painted in the plane that touches the ball where Orb looks, so glances, tilts and a full spin wrap round it. They are inlaid under the glaze: deep in the body's own color on opaque materials, lit from within on glass.
   - **Precedence.** The face follows the voice phase first: asleep eyes are shut while the microphone is closed, then attentive, thinking and speaking. Then comes the resting mood, then Orb's chosen expression.
   - **Life.** Blinks (sometimes double) and glances are pure functions of time, an idea taken from bloub's `sample(t)`. Between them the figure asks for no frames (`Painter.After`). The eyes follow the pointer, and now and then glance at a waiting moon.
   - **Gestures** are one-shot motion curves with squash and stretch.
   - **Materials** are shader weights, not branches, so a new material is one row.
   - **Reduced motion** drops life, gestures and springs.
5. **Settings → Appearance.**
   - A live Orb preview; clicking it plays the next gesture.
   - Color swatches.
   - Material, eyes and mood dropdowns.
   - Liveliness as Calm, Natural or Lively.
   - Reset.
   - The Settings page context reports the resolved look to Orb.

## Consequences

- An idle Orb at rest stays free: it draws a few hundred milliseconds per beat and nothing between beats. Speaking and gestures run at the display's rate, as sound did before.
- The CPU shader fallback used by headless tests costs more per frame, because the canvas is larger to leave room for stretch and the shader does more work. Material and face work is skipped by branches when unused.
- Swatch discs and a profile color are user data drawn as such. Every other color still comes from tokens; the blush uses `Danger`.
- A new expression, gesture or material needs three things: its contract entry, its table row in the widget, and its copy keys. Tests fail when any of them is missing.
