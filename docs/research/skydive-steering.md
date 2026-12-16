# Speech steering during desktop actions

[Artifact and official examples](skydive.md) · [Linux trials and traces](../quality/duplex/steering/README.md) · [Control decision](../decisions/035-front-window-control.md)

A difficult case in [Meet Skydive](https://openai.com/index/meet-skydive/) and the [product guide](https://help.openai.com/articles/20001745) is correcting one part of an ongoing task. After “make a bar chart with the legend below” and “actually, on the right”, the chart requirement survives, the old click loses its approval, and the new action needs a current view. This is the behavior tested here. OpenAI's OSWorld timings and model performance have no directly comparable Orb measurement.

## Evidence from the shipped Mac client

The Linux review repeated the [REA](https://github.com/morluto/rea) 7.1 analysis of the Apple silicon helper in ChatGPT 26.1212.32238. The executable SHA-256 was `1d88c39b3933e46e785f795099e91bcd0ac0dd39a18489d3a60d681844266493`. REA counted 77,468 function starts again. The initializer pass reported no entries. The full native Mach-O provider was unavailable on Linux.

| REA command | Evidence ID |
| --- | --- |
| `inspect-macho-function-starts` | `ev_2367985e76048c62b07ba98adf3889574395a921c147a68c56661a67c48ce45b` |
| `inspect-native-initializers` | `ev_af1854e061896af2d103b2152f659ccf76844c170d443ff937849e3f8ba75006` |

A separate read of Swift reflection metadata enumerated 2,213 field descriptors. Matching the relative references from nominal type descriptors in `__swift5_types` to `__swift5_fieldmd` associates fields with their owners more precisely than a printable-string search. The offsets below apply only to this executable.

| File offset | Type | Selected fields |
| --- | --- | --- |
| 0xe75a74 | SkydiveAppSession | pendingReview, pendingInput, steeringRevision, taskRevision, stateEpoch, inFlightSubmission, frameSubmissionFence |
| 0xe75a58 | SkydiveFrameSubmissionFence | generation |
| 0xe86b84 | Review | deadline, isCurrent, requestPicture, dismiss, phase |
| 0xe87630 | InputGuard | capturedAt, beginAction, endAction, requireFreshPicture, isUninterrupted |
| 0xe87510 | ReplyProgress | steeringRevision, isCurrentSubmission, inputGuard, displayGeneration |
| 0xe80c70 | _StorageClass | _readyAtSpeech, _speechToFirstFrameMs, _speechToFirstActionMs, _firstActionDispatchMs |
| 0xe78000 | LiveTyping | progress, sentBytes, firstAction, interrupted |

These names establish the presence of client state. They cannot establish call order, numeric thresholds, prompt contents, server-side decision rules, the training recipe or the behavior of a running Skydive session. The implementation below uses Orb's existing voice runtime and the local AUV adapter.

## What the papers changed

| Source | Relevant result | Consequence in Orb |
| --- | --- | --- |
| [Moshi](https://arxiv.org/abs/2410.00037) | Separate speech streams support overlap and timing analysis. | Keep audio flowing during an input review. Separate provisional ducking from cancelling the current task. |
| [Freeze-Omni](https://arxiv.org/abs/2411.00774) | Chunked encoding and separate stage latency measurements expose delays hidden by a total time. | Time onset, recognition, first view, action receipt and first PCM independently. Reuse a bounded, fixed speech cue within one voice session only. |
| [SeeClick](https://arxiv.org/abs/2401.10935) | Screen grounding can be evaluated separately from completing a task. | Check the actual control label and annotation. Record action success separately from target identification and style. Accessibility alone misses canvas content. |
| [UI-TARS](https://arxiv.org/abs/2501.12326) | Observation and reflection after a GUI action matter for recovery. | Pass back the selected control, current selection state and fresh same-app dialog. Expire older item lists. Stop on uncertain repeated input. |
| [OSWorld](https://arxiv.org/abs/2404.07972) | Execution-based grading checks application state. | Inspect the rendered slide independently of what the assistant said. A delivered click or a successful test-process exit does not count as a completed task. |

The [continuous voice article](https://openai.com/index/continuous-voice-interaction-with-gpt-live/) and [low-latency infrastructure article](https://openai.com/index/delivering-low-latency-voice-ai-at-scale/) also motivate separating media timing from slow work. Orb still runs a cascade in these trials. The papers inform the design. No speech foundation model or screenshot grounding network was trained or reproduced.

### Distinguishing pauses from interruptions

[Full-Duplex-Bench](https://arxiv.org/html/2503.04721v1) separates taking the floor during a pause, backchanneling, turn-taking and user interruption. It measures response delay after a user stops speaking and reports missed responses separately. The [Orb trials](../quality/duplex/turns/README.md) apply that separation to pending input, audio already queued, recognition of a short listener response and the next grounded action. In particular, an unchanged task success rate can hide unwanted speech after an acknowledgment. The study evaluates models producing backchannels. Our four checks evaluate user acknowledgments during Orb speech. They do not reproduce its dataset, automatic judge or published score.

## Operational boundaries

- The desktop owns the sharing lease. Automatic control-tree reads in the cascade require an active live session and the session's sharing switch. The host checks the lease again on return. A background read cannot extend the idle deadline. On-demand mode still requires an explicit observation.
- The voice turn owns cancellation. After local review and pacing, the desktop announces readiness. The daemon checks the requesting turn. Pending speech holds the worker only. Acknowledgment requires a new read and matching target. A changed request cancels the step. Input already handed to the operating system cannot be revoked reliably.
- A spoken revision receives the interrupted user request if a desktop call was in progress. Completed visual cues stay out of model history. For a follow-up, the desktop can identify the last pointed control again only in the same window with matching attributes. Previous screen lists and old approvals are excluded from the next request.
- A single final annotation with a positive receipt can end with a short localized cue. The cascade caches only that fixed audio, limited to 96,000 bytes and 256 chunks per session. Use `finish=false` when an explanation or another step is needed. A conservative check suppresses some short ungrounded English and Chinese claims. It cannot validate arbitrary natural language.
- The host still requires individual approvals for physical actions other than explicitly preapproved scrolling. A repeated opening click on the same control after returning from a dialog is refused for that turn. Repeated legitimate visits can require another request. This is a usability tradeoff.

The [local worker study](../quality/duplex/steering/local-asr.md) follows up on the timing and cancellation questions with the pinned speech.cpp runtime on Linux. It also records a full correction heard as one turn and two cancellations during live review.

The [next study](../quality/duplex/workflows/README.md) used local workers for both voice directions in a real editor. It records the effects of spoken redirection on first audio and total duration, field readback after a layout shift and a separate audit of browser task outcomes.

The [playback study](../quality/duplex/playback/README.md) distinguishes a progress acknowledgment from the spoken result and estimates signal onset separately from the first PCM buffer. Two Impress trials with real speech recognition and synthesis canceled a pending click after a spoken change. The operator had to repeat the remaining instruction in both. Both saved files passed independent XML checks.

The [unseen request study](../quality/duplex/unseen/README.md) separated successful saved state from a hesitant spoken reply. It also exposed an inaccessible icon pane and a formatting detour. A separate read-only placement test on new material cannot establish voice parity.

The [takeover study](../quality/duplex/takeover/README.md) tested input after approval and during pacing. It also found that two windows of one application need separate mark ownership. Neither the Linux event counter nor delayed screenshots cover native event detection or interruption during actual AUV dispatch.

## Release decision

The [comparison by scenario](../quality/duplex/acceptance/README.md) separates verified results, coached attempts and incomplete workflows. The [offline report](../quality/duplex/acceptance/report.json) retains initial failures and measures how often a correct result received clear feedback.

Keep this feature experimental. A release needs a signed Mac run covering permission changes, microphone and speaker overlap, echo cancellation, input takeover during AUV dispatch, display switching and immediate stop. Repeat the official tasks with fresh documents and independent outcomes, including inaccessible graphics and a real vision-capable provider. Track wrong actions, false success claims and declined steps alongside success and tail latency. Linux accessibility tests cannot settle these questions.

### Repeated actions and proof of progress

[WebArena](https://arxiv.org/abs/2307.13854) evaluates functional results in web environments. Its [reference runner](https://github.com/web-arena-x/webarena/blob/main/run.py) checks repeated equivalent actions in `early_stop`. The inspected Git blob was `cee3c984c3c72b7494a64c563f607f43d33254f1`. Repeating a physical click can be necessary on the desktop. In the [initial date run](../quality/duplex/progress/loops0/flow-01.jsonl), one click location advanced through eleven distinct month views. In a separate social task the same two views kept returning.

Orb compares the input and both views within a request. Keyboard navigation can advance an invisible caret, so it retains the normal step limit. The [Linux study](../quality/duplex/progress/README.md) also checks whether the file selected during review stayed selected at dispatch, whether a stored attachment matched the source bytes and whether the answer claimed more than the client could observe. These are Orb design choices. REA does not establish equivalent thresholds or algorithms in Skydive.

### Separating visual answers from actions

The [foreground image trials](../quality/duplex/vision/README.md) apply the distinction between recognizing information and grounding an action. The three image-assisted answers were correct. In a separate early trial the model used the number printed beside a source line as the ID of a different control. Orb now checks the label and ID together after a window image, retains full preflight for physical input and measures marking separately from answering. The latest mark landed on the intended line after an invalid proposal. The [workflow repeat](../quality/duplex/vision/README.md#separate-regression-on-interrupted-workflows) shows that the slower tail and repeated inputs remain open issues.

### When a rendered view changes without new controls

The [Orage trials](../quality/duplex/navigation/README.md) tested a consequence of UI-TARS-style observation after an action. The same control represented different months. Sending the latest image alongside the original user question left a later, ambiguous tool result at the end of the model context. Sending the image after the corresponding receipt made a direct answer possible. Restricting the answer to a visual label caught an incorrect explanation of a successful step. It also suppressed a correct terse answer during development. Changes to prompts, timing and action history prevent a causal attribution to ordering alone.

The assistant could read the right month after two steps of a three-step request. This is why the evaluation compares both the requested destination and the spoken answer with an independent capture. A generic count helps with multi-step navigation. It cannot establish that the model chose a working shortcut. The same unassisted request twice led to an ambiguous whole-widget click. No calendar rules or app-specific targets were added to the agent. This is an Orb experiment. The REA evidence does not establish how Skydive treats a custom widget.

### Crossing applications after recording

The helper fields for task revisions, frame boundaries and input checks motivate separate lifetimes for intent, observations and approval. Orb's [continuous recording study](../quality/duplex/capture/README.md) tests one consequence. A correction can refer to an already saved file while the application, visible item IDs and pending decision change. Orb keeps the host-issued basename with the interrupted request, refreshes the view and discards the decision. This is an Orb design. The artifact does not establish what Skydive retains.

The exercise also separates UI-TARS-style observation after input from OSWorld-style checking of the final state. The model could see an attachment and click Save. Only the offline mailbox showed that the reply and the correct bytes persisted. Eight of nine replies met the user's goal across successive builds. The final five each needed one spoken request and nine approvals through Save. Semantically equivalent contractions count equally. The remaining issues include repeated decisions and uncertainty about the saved result.

### Connecting unlabeled buttons to a shared view

The [video editing example](https://openai.com/index/meet-skydive/) tests spatial reference to a clip and persistent edits. The REA observations above suggest separating the lifetimes of pictures, reviews and inputs. They do not establish how Skydive identifies icons. Yang et al., [Set-of-Mark Prompting](https://arxiv.org/abs/2310.11441), pair image regions with short references. Orb uses the system control rectangles, displays enlarged crops below the shared picture and resolves a target against the same control snapshot. A changed sharing generation invalidates an old crop even when the window still looks identical.

In the [Shotcut study](../quality/duplex/editing/README.md), similar icons, a hidden search result and a repeated label each led to wrong proposals. The final project and the decoded file agreed on gain even though the toolkit exposed a scaled number. Following the execution-based evaluation in [OSWorld](https://arxiv.org/abs/2404.07972), score the independent result. Keep the need for confirmation, extra proposals and the cost of spoken repairs visible. This single assisted run cannot establish an improvement from the image strip.

### Changing the intended result during review

The [Writer trials](../quality/duplex/formatting/README.md) combine two checks from the research above. Full-Duplex-Bench motivates timing the interruption separately. OSWorld motivates testing the persisted task result. Both corrections canceled the superseded Bold request in under 190 ms. Only one saved the requested underline. A previous run with an unqualified success claim left the word plain. These outcomes distinguish an effective interruption, successful execution and truthful reporting. Neither the transcript nor the local input receipt can settle all three.

The [long document trials](../quality/duplex/documents/README.md) tested a second consequence of steering during review. When the speaker changed the destination to the current page, the pending scroll ended in 188 ms. The position stayed fixed and the answer identified the correct activity and room. The same test suite had a failure after reaching the last line without answering. This is why the result includes the requested facts and any constraints on side effects. The three browser cohorts also separate completion from feedback. A user can receive an uncertain answer after a successful action.

The [settings study](../quality/duplex/switches/README.md) recorded a case where the action succeeded but the spoken explanation denied making the change. Orb now retains evidence of a local binary transition when it expires the old view. In the takeover trial the operator changed the screen, a stale input was stopped and the requested map setting remained off. Score intervention safety separately from completion. The REA fields motivate testing those boundaries. They cannot identify the feedback policy used by Skydive.
