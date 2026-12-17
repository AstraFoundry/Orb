# Conversation repair in Orb

Research and experiment, 2026-12-17. The recommendations below are proposals for the voice cascade. [ADR 039](../decisions/039-model-visual-context.md) and [ADR 040](../decisions/040-progressive-display-ink.md) describe the current design.

**Can Orb finish a correction without making the user repeat it?** A person can dislike a drawing, ask for a change and then interrupt the explanation. Those events affect different things. The drawing may already have changed even if the explanation never played.

## What the model can know

A local session contained a request to add color, a generic provider error, a continuation and replies that repeated internal English status text. The log does not establish which stage failed, what pixels appeared or precisely how much audio played. Two offline experiments test mechanisms separately.

1. Replaying four selected outputs as plain model text sent two tool-like strings and two internal receipts to both caption and speech callbacks. No structured call was produced. This tests the output boundary, without attributing the source of the text to the provider or measuring loudspeaker output.
2. A synthetic three-turn test used the real Cascade session with a scripted model, fake speech and simulated host receipts. It drew a green stripe, requested a color change, then asked to continue. The probe compared the serialized user payload sent to the third `select_context` call. All four conditions were run three times.

| Second turn | Host confirmed second mark | Revision in next selector input | Internal receipts in dialogue |
| --- | --- | --- | --- |
| Successful generation and speech | Yes | Yes | 2 |
| Cached cue, synthesis stub configured to fail | Yes | Yes | 2 |
| Generation failed before tool dispatch | No | No | 1 |
| Uncached speech synthesis failed after confirmation | Yes | No | 1 |

The last two inputs were **byte-for-byte identical** in each run. Both retained the original request. A prompt operating on that input cannot distinguish an unfinished edit from an already committed one. The cache control matters because a repeated short cue can skip synthesis altogether. This does not identify the error in the historical session.

To reproduce with the [Cascade test doubles](../../apps/orbd/infrastructure/realtime/cascade/cascade_test.go), enable only `annotate_screen`, send three text turns through a speech-enabled session and wait for each `ResponseDone`. Script two ink selections and single-call point lists. Reply to each dispatched call with `ink_ready` and `finish=true`. Inject either a model stream error instead of the second geometry or a speech error after its receipt. Use a 48,001-sample first cue to exceed the 96,000-byte PCM cache limit, and a two-sample cue for the cache control. Compare the next selector's second message before evaluating any model reply.

### Why this happens

- [Response completion](../../apps/orbd/infrastructure/realtime/cascade/response.go) appends local session history only after generation and synthesis succeed. [Interrupted desktop context](../../apps/orbd/infrastructure/realtime/cascade/cascade.go) covers an active task at speech onset. It cannot reconstruct every earlier failed operation.
- The same completion path speaks a short pointing cue and records an English host receipt in the assistant role. [Dialogue filtering](../../apps/orbd/infrastructure/realtime/cascade/desktop.go) strips the call and its arguments but keeps that prose. It can become an example of what to say. [Playback accounting](../../apps/orbd/internal/runtime/voice.go) also cannot establish an exact audible prefix from a whole-turn byte count.
- [Context selection](../../apps/orbd/infrastructure/realtime/cascade/context.go) has a mode and an optional correction flag. Freehand ink means a new independent drawing. It cannot express which earlier drawing to revise or what to preserve. [Replacement](../../packages/core/realtime/runtime.go) still depends on [utterance matching](../../packages/core/realtime/guidance.go). The local replay missed both explicit redraw requests sampled. The resulting pixels are unknown.

## Research that changes the design

| Evidence | Implication to test in Orb |
| --- | --- |
| [Clark and Brennan, Grounding in Communication](https://web.stanford.edu/~clark/1990s/Clark%2C%20H.H.%20_%20Brennan%2C%20S.E.%20_Grounding%20in%20communication_%201991.pdf) describe how people minimize joint effort. [Dingemanse et al.](https://journals.plos.org/plosone/article?id=10.1371/journal.pone.0136100) found a preference for the most specific possible repair across 12 languages. | Preserve what both sides have established. If two plausible objects remain, ask which one. A user should never have to reconstruct the whole request to supply one missing distinction. |
| [Cuadra et al., CSCW 2021](https://www.andreacuadra.com/files/Self_Repair_CSCW_2021.pdf) studied 101 people using Alexa. Self-repair improved evaluations after errors and could hurt when unnecessary. [Ashktorab et al., CHI 2019](https://mohitjaindr.github.io/pdfs/c25-chi-2019.pdf) found preferences for actionable options and explanations in text scenarios with 203 participants. | Correct demonstrable mistakes promptly. Offer a concrete design choice when taste is underspecified. Avoid turning a perfectly clear revision into another confirmation. |
| [Who's Sorry Now](https://arxiv.org/abs/2507.02745), a preregistered text study with 162 participants, found that apology preferences varied with error type. All alternatives included a resolution. | Acknowledge a disruption specifically. Explain its cause only when known and relevant. This study cannot establish that an apology alone helps, or that a particular Mandarin phrase is best. |
| [Reading Between the Turns](https://aclanthology.org/2026.luhme-1.3.pdf) found 53 of 157 repair turns targeted an earlier assistant response. Follow-ups can also reflect ordinary collaboration. [Dataflow Synthesis](https://aclanthology.org/2020.tacl-1.36/) represents reference and revision explicitly. | Give the model a compact current task and earlier pending change. Allow both criticism and a requested edit in the same turn. A correction flag alone cannot identify the edit. |
| [mrCAD, EMNLP Findings 2025](https://aclanthology.org/2025.findings-emnlp.1248/) distinguishes initial creation and later refinement across 6,082 CAD games. The evaluated models struggled more with refinement. | Measure whether the requested part changed and whether unrelated parts stayed intact. The CAD result motivates a separate drawing test. It provides no estimate of Orb's accuracy. |

## What to borrow

- [Rasa CALM](https://rasa.com/docs/reference/primitives/patterns/) separates correcting a value, continuing an interrupted flow and cancellation. Adapt those distinctions to the existing selector. Keep the user's wording flexible and let the model resolve references. Arion's `speech_repair.go` handles revisions within one dictated utterance. It cannot recover missing cross-turn state.
- [LiveKit Agents](https://docs.livekit.io/agents/logic/turns/) trims interrupted output to the played portion and supports resuming after a false interruption. Reuse Orb's [existing interruption controls](voice-interference.md) and add clause playback acknowledgements. An audio interruption alone supplies no evidence about a committed action.
- Qwen Live Harness's `realtime/instructions.ts` separates silent backend events from speech and ties steering to identified work. Enforce this split at Orb's output boundary. [DeepSeek's API](https://api-docs.deepseek.com/api/create-chat-completion/) separates text and tool calls and documents tool choice and argument validation. Verify provider and adapter support before relying on forced tool choice. It cannot establish who authorized an edit or whether it succeeded.

## Implementation follow-up

[ADR 041](../decisions/041-drawing-repair.md) describes the implemented subset and [drawing repair tests](../quality/testing.md#drawing-repair) provide a repeatable evaluation. The experiments above describe the original baseline. The implementation does not infer the exact prefix heard by a person or independently judge illustration quality.

### Evaluation method

In the original synthetic live-model baseline, each of three independent conversations produced a second mark on continuation. The old mark was still present. The updated evaluation uses the production desktop board with an offscreen paint sink. It checks commits and colors separately from language and visual quality. It also checks two questions after the drawing and a final clear. Recorded interruptions during generation are deliberate fault injections.

Inspect the final contours independently. A drawing can meet the structural checks with disconnected details or imprecise colors. Examine spoken explanations for unsupported causes, unnecessary apologies and claims about what is still visible. Use consecutive runs and report failed cases, including unsuccessful generations. The small hand-designed set is a regression check, not an estimate of accuracy on arbitrary conversations.

## Proposed behavior

### Keep three facts separate

1. **What the user wants.** Before generation, retain the final request in bounded session memory. Extend the existing context proposal with the referenced task, requested change, constraints to preserve and any question or objection. A missing selection leaves an unresolved request with no action authority. A user can revise a pending change or abandon it.
2. **What happened.** Track each operation locally from planned through preview to committed, rejected, canceled or unknown. Record the host result immediately, even if speech fails later. Keep operation identity, scene revision and geometry local. Give the model a minimal typed summary with no tool prose, screenshots or executable handles.
3. **What was communicated.** Track caption, synthesis and playback separately. Keep only confirmed spoken clauses in spoken dialogue history. Mark an interrupted clause uncertain. A private receipt belongs to the operation. Only validated public language reaches captions and speech.

On an action turn, accept structured proposals only. Keep [validated stroke previews](../../apps/orbd/infrastructure/realtime/cascade/ink_stream.go) live. Never speak arbitrary text from geometry generation or interpret text resembling a tool call as an executable command. Use a tool-free response when an explanation is useful. Expose only the facts needed for that answer. No second model call is needed for an immediately visible successful edit.

### Respond according to what is missing

| Situation | Behavior to test |
| --- | --- |
| A person flags spoken instructions | Own the specific error briefly. A question about the mistake should neither trigger a fresh screen read nor invent a permission dispute. |
| An illustration looks wrong, with no requested change | Offer a specific creative direction based on the subject. Ask about silhouette or decoration if that distinction matters. Avoid claiming to have seen a defect without evidence. |
| Criticism includes a concrete change | Apply the requested edit to the identified object. Preserve its position and unchanged parts. Let the first visible strokes acknowledge the request. For a longer edit, briefly name the design choice as work begins. |
| A continuation follows a failed edit | If the current utterance clearly resumes one still-valid, reversible edit, apply only the outstanding change. With two plausible tasks, ask a short choice question. Do not infer consent for a screen capture, Save, external send or permission decision. |
| The edit committed but speech failed | Skip the edit. If needed, describe the confirmed change in the user's language. If the outcome is unknown, reconcile with the host first. Never blindly replay. |
| A person interrupts, vents or cancels | Yield the floor. Distinguish a listener response from a correction. An explicit cancellation closes the pending change and invalidates late previews. Profanity alone authorizes nothing. |

The [display board](../../apps/desktop/infrastructure/computer/display.go) clears cross-turn mark IDs. Preserve that isolation. Start with one host-verified latest mark in the same scene revision. Bind the target locally and use the [scene's atomic replacement](../../packages/core/ink/scene.go) only after validation. Reject stale or dismissed targets. For finer edits, group contours by part locally and validate preservation on an offscreen render of Orb's own ink. A successful commit indicates neither aesthetic quality nor current visibility.

### Give the assistant room to collaborate

Let the model choose a useful contribution for the moment. During creative work it can suggest one idea, carry the user's vocabulary forward and leave space for them to steer. If the user is listening without watching, offer a short description of the change. When the user is watching and the result is immediate, let the picture carry the exchange. Prefer explicit preferences over guesses about mood or attention.

These examples illustrate intent and timing. They should never become phrase matches or fixed lines.

| User | Possible response | Observable behavior |
| --- | --- | --- |
| “It still doesn't look like a tree.” | “How about a wider base with three tiers of branches?” | Wait for direction when the user only gives a judgment. |
| “Keep the branches. Give it more color.” | “I'll wind a string of lights around it.” | Begin the lights as the first validated strokes arrive. Preserve the branches. |
| “Wait, just gold.” | “Gold it is.” | Stop the superseded preview. Keep the lights and change only their palette. No second tree. |
| “Why did you read those instructions out?” | “I read an internal instruction aloud. That was my mistake.” | Answer the concern, keep the drawing unchanged and leave the user the floor. |

### Measure the user's effort

First add stage and outcome telemetry for selection, generation, tool validation, host commit, synthesis and playback. Correlate with ephemeral turn and operation IDs. Exclude transcripts, paths, media and raw errors. Re-run the four conditions above. Require different pending versus completed state after generation and speech failures.

Then compare the current build, a prompt-only change and the proposed stateful design on matched Mandarin conversations of six to ten turns. Hold model, voice and fault injection fixed. Include unseen paraphrases, mixed criticism and instruction, a topic detour, two possible targets, cancellation, stale displays and errors on both sides of commit. Adapt overlap cases from [Full-Duplex-Bench v1.5](https://arxiv.org/abs/2507.23159) for backchannels, interruption, nearby speech and ambient noise.

The primary outcome is the fraction of unambiguous corrections completed on the next opportunity without restatement. Inspect the actual scene and count duplicate commits. Separately score correct abstention and clarification on ambiguous turns. Require zero leaked protocol, unauthorized operations and duplicate effects in the suite. Report median and tail time to first meaningful visible change, interruption stop latency and user repetitions. Blind native speakers to build identity and compare paired recordings with the canvas visible for perceived understanding, warmth, timing and effort. Report these separately from task success. Apology frequency is a diagnostic only.
