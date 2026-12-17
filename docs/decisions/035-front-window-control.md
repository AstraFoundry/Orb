# 035. Review computer input on the Mac

## Status

Proposed for macOS validation.

## Context

People may switch between asking where a control is, asking Orb to use it and changing their mind while Orb is speaking. The app holding the microphone and macOS grants can tell when the user takes over. The model cannot reliably infer this from an earlier screen.

## Decision

Keep the session in Orb.app. Only the user starts it. Reuse the drag guide independently for each permission, the Sunbeam panel and Orb's existing voice pipeline. Give the realtime model one `computer_step` tool for current user turns. The daemon attaches a single-use observation token and strips it from model responses. An action cancellation travels over the same ordered connection as the request. A pending decision runs separately from microphone work.

For local voice, attach the active response ID to speech onset. The optional `InterruptResponse` method cancels just that response even if recognition has already started a new completion. Give the speech arbiter the recognized words before the stop event when no partial transcript arrived. A superseded decision disappears without recording a refusal or changing keyboard focus.

Read the front window through macOS Accessibility. Bound the walk and omit protected controls. Live mode keeps the latest local sample. [Active window pictures](036-window-ink.md) require a second session-specific opt-in and an image-capable provider. An in-flight frame is discarded if sharing changes during capture. Recheck window, control tree and focus before dispatch. Resolve item IDs to coordinates on the host and invoke [AUV](https://github.com/moeru-ai/auv) locally with a temporary run directory. Highlighting can proceed without a click. Only scrolling can be preapproved in Settings. Other inputs and each local screenshot or three-second window recording need a fresh decision. The host chooses the filename under Downloads. Field edits require a readback. Declining closes the turn to further steps except stop.

### Voice questions about the window

With the same separate live sharing switch on, the cascade may request one foreground JPEG per successful observation. The final model adapter checks the selected DeepSeek Flash model and official endpoint before asking the host for an image. Bind the request to the response, tool call, local frame and sharing generation. Check the current window before capture and recheck the issued controls, focus and permissions afterward. Reject windows extending off the primary display and detected protected controls. A missing image leaves the ordinary accessibility result available. The tool history never contains the JPEG.

For a direct identification question, keep the question and image together and omit the synthetic observation from that model request. Limit extra desktop searches to two. Explicit requests to point or act retain the controls. After an image, check the proposed label against the item's ID before dispatch. Revalidate the complete tree before input. An annotation can tolerate a change outside the issued items if the window, focus and projected controls still match.

## Consequences

No model-supplied executable, input coordinates or permission switch crosses the boundary. Per-step review costs time. An opaque canvas, slow UI, secure field or change of focus may prevent progress. Cancellation cannot undo a delivered action. Accessible text can reach the model provider. With image sharing enabled, screenshots can expose content outside the accessibility tree. A bounded walk cannot guarantee redaction. AUV arguments may be visible to local process inspectors. The main display may contain other apps. Temporary screenshot files are removed after reading. Explicitly saved captures remain in Downloads. Avoid sensitive data.

## Alternatives considered

Arbitrary screenshot coordinates make it harder to bind a decision to a named target. A persistent AUV daemon adds a second session and retention lifecycle. Both would require additional controls before adoption.

## References

[Skydive evidence](../research/skydive.md) · [Voice protection](032-local-voice-protection.md) · [Manual validation](../quality/testing.md#front-window-control-on-macos)

## Follow-up on live steering

The [steering study](../research/skydive-steering.md) records the reference evidence and the Linux comparison. The host now advertises `host.input-gate`. The daemon requires it for computer steps. After review the host asks to dispatch over the existing ordered connection. A speech hold can require revalidation, and an interrupted turn cancels the request. This additional check matters because a tool can be awaiting local review before the microphone detects speech. The live sharing opt-in also allows a current accessible view before a cascade completion. Earlier views expire as steps consume them. Automatic observations do not renew the session.

## Local speech and guidance

Use the existing speech.cpp engine and Orb turn rules. The local worker may start during a pause at 128 ms. A private result channel per attempt separates recognition from authority to submit a turn. A resumed foreground voice discards the candidate and can rejoin the utterance even while a final decode is pending. The stream drains frames already queued at receipt first. A failed final decode abandons the turn. Cloud recognition never sends an early candidate.

A request explicitly limited to guidance, or a simple location question, restricts the desktop handler to observation, annotations and stop for that turn. The cascade removes unavailable operations from its schema. The handler checks the restriction independently. This English and Chinese heuristic can miss paraphrases or reject a valid navigation request. Its only effect on authority is to remove capabilities. Local approvals still apply. Multiple tasks in a single instruction can need another turn.

Draw highlights on the same local layer as other marks. The Mac can honor color and reset and avoid a separate AUV process for each outline. Physical actions still go through AUV. When a single desktop step loses access, reaches the invalid step limit, detects takeover or lacks proof of delivery, return a short local result. The model cannot diagnose a missing permission from an invalid argument.

See the [worker comparison and release gaps](../quality/duplex/steering/local-asr.md).

## Multi-step requests and verified edits

The [workflow trials](../quality/duplex/workflows/README.md) exposed two distinct failures. Orb ended a compound request after drawing a mark. A spoken answer also claimed two edits after a single field receipt. Keep the quick local cue for a final mark on a simple request. After input or on a compound request, leave the remaining work to the model. A punctuated correction like “No, just point” counts as a single request. These language heuristics never authorize input.

Submit one desktop action at a time. A batch would let the second operation use a fresh view the model had never seen. Skip the batch and request a new decision. A stop in a batch takes priority. A desktop turn is limited to 24 rounds plus the optional initial observation. At the limit, ask the user to check the result. Do not dispatch the excess action.

An unfocused edit request can receive the existing view for a separately reviewed focus click. After typing, require a matching role, label, rectangle, focus and complete value in the same application window. Ordinals change under a filtered search. Readback allows a one-pixel change of size only if the opposite edge stays fixed. Larger changes require manual verification. Identical controls swapped at the same location are still indistinguishable. Suppress some short claims of entry in protected fields and claims that a transaction or message went through. No general semantic verification is available.

## Spoken result and file capture

The [playback tests](../quality/duplex/playback/README.md) found that narration during a desktop turn could exhaust the stage's speech allowance. Reserve the caption and speech allowance for the final answer. A first observation with introductory words may use one temporary localized acknowledgment. Replace that caption in place, keep it out of dialogue history and discard proposed actions spoken in the same completion as a tool call. Do the same for subsequent non-desktop tools in this turn. Wait for the bounded completion in desktop-enabled turns so a late call cannot leave an unsupported claim on the speaker. This can delay the first reply. Measure the final reply separately.

A screenshot saves a file. The model once proposed one while trying to verify a legend change. Limit capture choices using only the current typed or transcribed user words, independently in the cascade schema and the tool handler. A matching request for a still does not enable a clip. Guidance restrictions and the normal local review remain in force. English and Chinese phrase matching can miss a request, including a short continuation, or misread a quotation. It never substitutes for local approval.

## Paired DeepSeek speech

Reuse the [existing speech registry and production adapters](016-unified-models-and-qwen3-tts.md) for the DeepSeek path. A daemon launched with `ORB_SPEECH_PROVIDER=deepseek` uses the cascade and both DeepSeek speech tools even when a local recognizer is resident. The selection lives in the process. A paired route reports missing credentials and synthesis failures instead of switching to another voice. Existing unpaired TTS configurations retain their provider fallback.

Silero still determines speech activity locally. Cloud previews and complete turns send audio to DeepSeek. Keep the normal silence threshold for the final upload. Reuse the endpoint cancellation path to process renewed speech while an HTTP response is pending. Discard a superseded transcript. A partial transcript never submits an edit. Benchmark the end of generation separately from the end of queued playback. See the [Linux DeepSeek results](../quality/duplex/deepseek/README.md).

Selecting the second DeepSeek speech adapter activates the cascade. A later explicit realtime selection is respected unless the daemon process is pinned.

## Ownership during overlap

With backchannel protection enabled, the runtime owns the decision to continue or cancel a reply, including the period after generation while the speaker drains. The cascade offers the final transcript and starts inference only after acceptance. Bind microphone frames to the current stream before feeding outside the conversation loop. Discard a pending final on manual stop or input suspension.

On speech onset, lower the volume and hold input. On DeepSeek, count at least 384 ms of voice spanning 576 ms, bridging internal gaps of at most 160 ms. Sustained activity can end playback before the first words arrive. A short unresolved utterance gets up to three seconds under the default policy. A failed final or expiry cancels the prior work. Recognized acknowledgments restore volume. They give no approval. An input held during review must still pass revalidation. A long acknowledgment can be mistaken for an interruption.

A standalone stop command goes to the computer host before fetching another view. Confirm only its stop receipt. A correction containing further instructions follows the normal route. The voice microphone has a separate lifetime. [Evidence and limits](../quality/duplex/turns/README.md).

## Repeated actions and review evidence

Track the current app, local window identity and a SHA-256 digest of the projected controls for the current request. For clicks, drags and scrolls remember the source, operation, target, destination and resulting view. A return to the same view can carry one reminder about the last route tried there. Expire the reminder with the controls. The digest stays in the daemon. A changed projection can evade the comparison, and a change outside the projection can be missed.

Block another attempt after an explicit unchanged receipt or two identical transitions. A different choice still needs its original frame, host checks and approval. A second blocked attempt ends this request. Keep the separate dialog guard, the check for an ineffective click across filtered views and the overall round limit. Keyboard and text operations do not participate in cycle detection.

After a non-edit input on a fast tree, sample after 45 ms. If the same window changed and a second sample 45 ms later agrees, return that view. Otherwise take the ordinary read at 180 ms or when the earlier read finishes. Skip early sampling for an edit or a revalidation that took at least 25 ms. An animation may pause briefly. The next dispatch still needs exact full-window equality before and after review.

Block edits on read-only fields or ambiguous focus in the full view. The Mac reader uses the enabled state and an explicit negative AX value writability result. A control that accepts keystrokes despite a non-settable value can be blocked. The Linux test bridge treats a rich-text paragraph as insertion-only. Selecting all could overwrite the enclosing message. With the same focused field, exact approved text and fixed top and width, a previously empty paragraph may wrap to two or three whole lines on readback.

Include a selected row in a button or Return review when available, using the full local view even after a filtered search. Other columns can share a selection. The first column may be a poor label. An ellipsis indicates more rows. This hint is local and grants no authority. Approval still applies to the specific action. If the last delivered input had no visible effect, give the short unverified result on a final model answer. A further search alone cannot establish success. This can suppress useful partial progress. A later request can inspect the result independently.

[Real picker, draft, takeover and latency measurements](../quality/duplex/progress/README.md).

## Navigation when the accessibility tree stays still

A host can compare controls while the foreground app redraws a custom view. Preserve the receipt and the approval boundary. For a single delivered navigation key on the same window, compare the two consecutive JPEG digests in the response. Each picture must have been independently authorized and actually requested by the compatible provider. Retain neither the image nor the digest in dialogue history. A missing frame, unmatched call, batch or intervening search removes this evidence.

If the pixels changed, present the current window after its key receipt in a transient image message with the original request and the number of consecutive deliveries of that key. This ordering is local to the provider. The real user turn still determines tool permissions. Each subsequent physical action needs its own fresh review. A count is a hint and grants no authority to loop. The model can still stop early.

For this case alone allow a short visual label through the unchanged-controls guard. Keep protected-field and external-effect checks active. A caret blink can change the JPEG and a model can misread the label. The text filters are heuristic. No visual label provides a transaction receipt. The unchanged-click guard still applies to Save and no edit is verified by image comparison.

An explicit keyboard-only request narrows both the offered schema and the runtime handler to observation, named keys and stop. Reset the restriction and cached controls between requests. Ctrl+Left and Ctrl+Right are fixed chords and may switch Spaces on macOS. Validate them on the signed target before release.

For pointer loops, block an immediate fourth reversal on an exact A → B → A → B sequence with matching input identities. A different intervening view or key breaks that sequence. Repeated searches receive an advisory after two returns to previously inspected controls. These checks do not impose a new cap on consecutive keyboard presses.

[Linux evidence and limitations](../quality/duplex/navigation/README.md)

### Transient views

For either changed or unchanged controls in the original window, keep the latest navigation picture after the corresponding receipt. Returning a visual label despite unchanged controls still requires a changed picture. A preview mismatch always discards the image. If a fresh read of the same non-protected window and title disagrees during capture, extend the settling delay on directional navigation to 650 ms for up to 45 seconds on that window and sharing generation. A stop, cancellation, foreground change or revoked sharing still prevents reuse. The added delay is an experimental tradeoff against another inference and observation. It can penalize an ordinary navigation after a transient update. [Live Chromium results](../quality/duplex/live-keys/README.md).

## Recording and changing windows

Keep capture on the host. Reuse the same complete observed controls for both recording and physical input preflight. Dropping static controls during recording was tested and removed after repairing the Linux tree traversal. Compare the AX document title locally alongside app identity, window number, focus and layout. A title change can invalidate consent. It alone cannot verify an edit. The title is excluded from the structured tool result. It can still be visible in an approved image.

A private staging directory under Downloads holds encoder output. Recheck foreground identity every 125 ms while the command runs. On Mac the check includes permissions, the escape latch and the input generation observed at approval. Stop and reap the encoder on cancellation or focus loss. Require a nonempty regular file and a fresh matching window before linking it into Downloads without replacement, readable only by the owner. Filesystems that disallow hard links can reject publication. A transient change between polls can be missed. An abnormal process exit can leave staging files. This mechanism cannot guarantee that every rendered frame is safe.

A successful file receipt can contribute only the generated basename to a spoken correction. Validate the operation and extension against the responding tool call. Keep the name with the interrupted request in memory. The next call needs current user authority, a new observation and a new review. No approval, file bytes, controls or pictures transfer with the correction. A later image in the same request is placed after its tool result on the DeepSeek wire. Only the current instruction is repeated beside it. This does not create a durable dialogue turn.

After a button click with no visible control change, the computer handler allows only observation and stop for the remainder of that request. A new user request can resume after a fresh observation. This trades progress on opaque controls for avoiding additional attempts such as pressing Return after Save. The spoken result filter withholds broad claims of task completion following individual receipts. The [Linux study](../quality/duplex/capture/README.md) records both a false positive and the high abstention rate. Neither rule verifies work outside the current view.

For a multi-step request with a successful initial live observation, reuse the normal observation path after a verified capture or a reviewed application switch that invalidated the view. A failed refresh ends automatic refreshes for that turn. Other clicks cannot trigger this transition. On a slow shared accessibility tree, a selection can appear before the detail pane updates. Sample once more on the same unprotected surface while the sharing generation still matches. All later inputs still need fresh validation and review.

The host identifies a button with no visible change. If the same turn already has a verified capture or text edit, give a short local account of that progress and mark the final step unconfirmed. Use only paired tool calls and receipts. Exclude screen labels and filenames from the spoken cue. This follows the distinction between action observations and [independent final-state evaluation](../research/skydive-steering.md#crossing-applications-after-recording). Only the offline grader can read the test mailbox.

## Crowded windows and icon buttons

Use the same view of up to 64 controls for observation, local review and execution. In a large tree, keep focus and selection, nearby results below an editor, a few dropdowns and unnamed buttons in the working set. Search still uses the full captured tree. Every projection uses fresh local IDs. Compute wheel distance from the smallest enclosing scroll pane or long text area. Request three quarters of the visible height, capped at 480 logical pixels, in AUV's [scroll units](https://github.com/moeru-ai/auv/blob/v0.0.44/crates/auv-driver-common/src/scroll_motion.rs). The X11 experiment approximates this with one to four wheel ticks. Neither measurement predicts the exact movement in a given app.

[Set-of-Mark](https://arxiv.org/abs/2310.11441) motivated pairing a control with its image. The host takes up to 16 crops from the already authorized foreground JPEG and appends a lettered strip below the window. This leaves the original controls visible. A letter has meaning only inside that observation. Never accept a screen coordinate from the model. An unnamed button needs a current crop with contrast and a matching item ID. Check the destination too for a drag. Consume this authorization with the frame and recheck the sharing generation after review. Do not transmit standalone crops or retain an image in session state.

The host still checks the full control tree before physical input. Contrast cannot prove a button is unobscured, identify its function or catch a glyph change with identical accessibility metadata. After two successive preflight failures on a changing view, restrict the rest of the request to observation and stop. A new request starts with a fresh view. This avoids sending a late input when an animation happens to settle. It can also interrupt legitimate navigation.

An editable numeric leaf accepts only whole-field decimal replacement under the normal focus and approval rules. Compare the numeric value exactly on readback, including when an accessibility API drops a trailing zero. Never infer a scaling factor. The [editor trial](../quality/duplex/editing/README.md) shows a real disagreement between displayed and accessible units. The Linux bridge exposes such editors. A Mac Accessibility incrementor has no implied keyboard editing permission.

## Partial speech after a desktop action

Streaming can fail after the first audio buffer. A clause now carries its own delivery status through the existing speech router. The DeepSeek adapter reports a read error, an unmatched half-sample or an empty response before closing the stream. The cascade suppresses caching and marks that response as failed. Normal playback also withholds spoken-text credit for a failed clause. Do not replay a partial sentence or reissue an action when speech breaks. A clean, aligned but semantically incomplete response remains undetectable at this layer.

During a [workflow repeat](../quality/duplex/editing/README.md#browser-regression), a 532 ms input was reused. For generated test prompts of five or more space-separated words, the harness now allows one new synthesis before playback if trimmed duration is under 90 ms per word. Record the original duration on every episode using the replacement. This is a test input diagnostic. It cannot change the score, retry a task or reject live speech.

## Corrections in a short document

[Skydive's shipped metadata](../research/skydive-steering.md) separates review, steering and task revisions. This supports testing corrections during review. The following range editing and Undo design is specific to Orb.

Accept a one-line replacement inside a multiline editor only when the host exposes a complete, focused, writable text area with range selection. Require a unique literal match including overlapping occurrences. Limit each line to 120 characters before and after the edit. The planner gets the available line length when a proposal would overflow. The host validates the entire document independently. Show the changed line in the review and check the complete field on readback. Never send a document newline as a key or select the whole document as fallback.

The [running shader trial](../quality/duplex/shader/README.md) needed edits within a longer document. Allow up to 1,024 UTF-16 units only in a fully visible multiline text area with unique focus during live sharing. Exclude protected windows, insert-only fields, truncated values and selections over 120 UTF-16 units. Withhold the larger text and selection outside this scope. Require the same sharing generation on the issued view and after review. The Mac checks the editor bounds and AX visible character range. The Linux bridge checks the visible bounds of each non-space glyph and an unchanged value. A wrapped line may require additional Down keys before horizontal movement. Recheck the exact Unicode offset before selecting. A missing capability or clipped document can prevent an edit.

[AUV 0.0.44](https://github.com/moeru-ai/auv/tree/v0.0.44/crates/auv-driver-macos) supplies typed input. Its selection support does not provide the checked substring operation needed here. The Mac host checks the foreground window, editor bounds, value and focus, sets the UTF-16 AX selection and verifies its range and selected text before invoking AUV with the replacement alone. Selection and typing are separate operations. Input can still race a change between checks. On Linux, GTK in the [document trials](../quality/duplex/corrections/README.md) refused direct range selection. Use normal cursor keys and verify the caret and exact selection through AT-SPI. An unexpected cursor offset stops typing.

A verified edit leaves a line number, byte bounds and an in-memory SHA-256 of the original document for one minute. The line number can accompany the current visible field only while window, field, value and sharing generation still match. Session stop discards it. No past view, digest, bounds or approval is sent with a follow-up. The host checks the original digest after each reviewed Undo. Only removal of an exact suffix of the insertion with all other bytes intact permits a partial progress receipt. Unexpected results stop the turn. A verified restoration blocks another Undo in that turn until a new verified edit. Restoration of a buffer cannot establish disk state.

Save requires separate review. After a verified edit, reject a Save shortcut or identified Save control before review unless the current user request asks for saving. Reset that intent at a turn boundary or interruption. A refused Save after an edit gets a short local response based on paired receipts. When speech interrupts a pending Save shortcut, the next request must renew that shortcut or explicitly continue before the cascade can propose it again. These bilingual checks can miss paraphrases, unrelated uses of the word Save, unlabeled controls and other shortcuts. They cannot stop application autosave or recall input already handed to the OS.

When the planner finishes with a recognized action claim immediately after Save, use the paired receipt to describe dispatch or the disappearance of the change marker. Apply this to the final text and speech, leaving further tool calls available. This does not check the file on disk. A differently phrased statement or an intervening observation can still escape the check.

## Proposing edits in a visible document

The [single-request trials](../quality/duplex/line-edits/README.md) exposed two problems with extra line identifiers. The planner could address the wrong row by number or mix a new prefix field with existing control references. Keep the original literal replacement operation. Present unique complete lines from the focused editable value as candidate old strings. Preserve indentation and omit ambiguous lines. This list adds no selection authority. It expires with the originating control list. Skip the extra projection for dialogs, constrained turns, more than 64 lines and read-only or incomplete fields. Existing substring edits still work independently.

After consecutive verified replacements of the same line in one window and turn, give the planner a count and a reminder to check the rest of the document. The hint neither authorizes nor prevents an edit. Keep no earlier text for the count. The native test runner records rejected proposal categories before dispatch without retaining rejected arguments. Its existing local review trace still contains synthetic document text.

The Linux test bridge waits for a stable vertical caret offset before computing horizontal travel. It adds delay for non-ASCII XTest typing after a lost character in a real editor. Exact range and full-field readback checks still apply. Never retry uncertain typing. Neither change affects the macOS input driver.

## Reviewing a text selection

The [REA evidence](../research/skydive-steering.md) identifies pending review and steering revisions. The [Writer test](../quality/duplex/formatting/README.md) checks the observable consequence of changing a request during review. It does not establish Skydive's implementation.

Reuse the checked AX text range described above. A selection-only operation ends before AUV keyboard dispatch. A paragraph can permit selection while still forbidding replacement. After selection, give nearby toolbar switches space in the bounded view. The local review names the switch and selected text. Recheck the complete window after review, including selections outside a filtered view. A changed switch and the same selection provide evidence of a local change. A delivered Save shortcut cannot establish persistence.

The Linux bridge invokes the primary AT-SPI action on a uniquely identified checkable control. This avoids a stale coordinate observed in Writer. The Mac still uses AUV for pointer input. Check both the clicked target and the document independently on macOS. A failed readback stops further actions and cannot undo unintended input.

## Reading long documents

The [Linux document trials](../quality/duplex/documents/README.md) exposed two problems. A scrollbar may include the viewport in its reported upper limit. A toolbar can report focus at the same time as the editor. Compare independent observations before using either as evidence of progress.

Reuse [AUV 0.0.44](https://github.com/moeru-ai/auv/blob/v0.0.44/crates/auv-driver-macos/src/session.rs) for a single reviewed wheel action. The default increment is three quarters of the smallest relevant viewport, capped at 480 logical pixels. The optional multiplier is visible during review and limited to four. A distant jump can skip content. Use a single increment when reading consecutive sections. Prefer document boundary keys only with one focused text area in both the visible projection and full observation. The Mac uses Command with Up or Down. The Linux test drivers use Control with Home or End.

Use available scroll and text attributes for feedback. Linux reports raw GTK adjustment values. The Mac reads the AX vertical scrollbar and a uniform selected range's face name and underline state when available. After a toolbar click, ignore a second focus flag only for the uniquely matched switch whose value changed, and only during that selection check. Keep the original focus flags for subsequent inputs. A changed style cannot prove that Save completed.

## Confirming a local setting

The [settings trial](../quality/duplex/switches/README.md) exposed a loss of information. An earlier view expires to prevent reuse of stale control IDs. After clicking an unchecked box, the model could see the checked box but could no longer establish whether it had already been on. Preserve a small fact about that transition in the host receipt. Compare the unique switch in both unfiltered observations using role, label, rectangle, surface and explicit binary values. The user still reviews each input.

A single direct request naming that switch can end with a localized state acknowledgment based on a matching receipt and current readback. The initial live observation can also establish that the requested state already holds. The shortcut never proposes or executes input and never reads a control label aloud. Conflicting, mixed and expired observations cannot provide a direct confirmation. Leave compound requests, partial labels and translated names to the ordinary reasoning path. Keep selected-range formatting, disk persistence and external effects outside this receipt.

## Field hints and final Save

A focused field, an applied change and a persisted document require different evidence. In the [Writer trials](../quality/duplex/fields/README.md), both values appeared in the properties dialog every time. Only half of the files initially had the requested metadata.

Keep empty-field and neighboring-caption hints in the outgoing observation. Use the existing rendered geometry, including compact text areas in AT-SPI. Omit ambiguous captions. Never change the label, ordinal, physical proposal or full-frame preflight. After a failed focus check, echo a field only when the model already supplied its matching ID and label. Expire that hint with its frame. A terminal target mismatch ends with a local explanation instead of asking the model to diagnose an expired session.

For an explicitly final Save, use a paired host receipt to acknowledge dispatch. The host supplies the prior control role and label. Only a reviewed Save button or the save shortcut on a same-window delivery path can provide that cue. The cue cannot verify persistence. An instruction with work remaining after Save still needs planning. The fourth Writer trial shows an open risk when a shortcut reaches a modal dialog. The host needs better evidence of the active document before treating it as the shortcut destination.

Reuse the existing selection check for Chromium. Verify a single bounded selection by walking the rendered text fragments and comparing their combined text and computed formatting. A partial, mixed or out-of-host selection cannot supply a uniform style change. Browser observations and the ODF scorer have separate responsibilities. Neither task identifiers nor expected output values enter the desktop tool.

## Dialog focus and field names

The [native trials](../quality/duplex/dialogs/README.md) show that the document shortcut can land in a modal dialog. Include dialog state in the desktop host's comparison before approval, after approval and during live preview. A sheet can preserve the window identity and title. Use the window's Accessibility role, subrole, modal flag and attached sheets on macOS. The Linux trial uses AT-SPI window roles and the modal state. No window title or app name grants keyboard authority.

Reject a document save shortcut in a dialog. Keep visible controls available for a reviewed action, including a format confirmation. An opened dialog prevents the direct save acknowledgment. A transition out of a dialog does not establish acceptance or persistence. The daemon drops the previous dialog flag when its controls expire. The desktop host rechecks independently.

For an otherwise unnamed text field, use a native title relationship only when it resolves to short visible static text in the same bounded walk. This follows the platform accessibility model, using AXTitleUIElement on macOS and LABELLED_BY on Linux. Do not fetch the value of an arbitrary related element. A nearby caption without a native relationship remains an observation hint. Neither hint nor native title can replace current control IDs, frame checks or local review.

## Unnamed selectors

Reuse the existing [Set-of-Mark appendix](#crowded-windows-and-icon-buttons) for a fully contained, enabled popup with no accessible label. Give a wide selector more horizontal space within the same preview budget. Treat one nearby caption or switch as context in the view and the approval. The selector keeps its own ID, rectangle and label. An ambiguous neighbor provides no hint. A missing or blank crop, expired sharing lease or changed window prevents delivery.

In the Linux bridge, an unnamed combo must be a visible, focusable, noneditable leaf with an action interface. A context menu can be the only child filling an active popup even when it lacks the expanded state. Walk only showing rows in that case. Keep nested menus subject to the normal expansion checks.

The [Impress trials](../quality/duplex/choices/README.md) exposed an embedded editor that could retain a shortcut. Prefer the document toolbar when the embedded object owns focus. Expire the hint with the view. When Save ends the request, a reviewed Save opening a dialog and the immediately following click closing it can end the turn with a dispatch acknowledgment. Verify the paired tool IDs, host statuses and the original command before doing so. Never infer a disk write from either receipt. Any additional requested work still needs planning.

## Preview scheduling and input timing

Give an eligible one-shot preview priority over the background poll. A sampler holding the driver lane can otherwise lose a requested picture immediately. Skip the poll only while an unconsumed, unprotected frame has its current odd sharing lease and remains within 750 ms of the observation. Do not block on the lane while holding the session lock. The capture still checks the foreground, controls, focus and lease. The two checks around physical input still use fresh observations. The [instrumented trials](../quality/duplex/phases/README.md) separate review waiting from dispatch and readback.

Keep the Linux click settling delay in the cancellable host readback. For an AT-SPI root pane with inconsistent screen coordinates, use its parent only when the window-relative rectangle fills that parent exactly. Validate each translated child against its own window-relative coordinates. Preserve a child already aligned with the frame or X11 client. Withhold a conflicting subtree and its preview. No application name or pixel offset determines the correction.

Allow a reviewed Save menu item to provide the same dispatch evidence as a Save button. A final clause separated by a comma can receive the short acknowledgment. An immediately preceding verified text edit can be acknowledged too. These checks run after delivery and cannot authorize a command, confirm persistence or finish a request with further steps.

## Choosing text within a focused grid

The [calendar trials](../quality/duplex/calendar/README.md) exposed two independent problems. A whole control ID can land on the wrong cell. A month change can leave every accessible property unchanged. The [REA study](../research/skydive-steering.md) found names for pending review and fresh pictures in the shipped client. This design tests an observable consequence. It makes no claim about how that client resolves targets.

Prefer an exposed cell ID. For a focused grid with no child at the requested position, a single click can also carry one short visible word or number in the existing text field. The model must supply the grid ID, its current label and the cell text. A whole-grid click or double-click cannot stand in for a cell. The host keeps a digest of the original shared JPEG samples for that frame. It requires a matching current image for local recognition. The word must occur once among the recognized tokens inside the grid, have confidence of at least 0.85 and avoid overlapping exposed children. OCR can still misread a word. Repeated form buttons can carry a visible caption from the same row in observation and review. Their identity stays unchanged.

Follow the accurate recognition mode and upper-left conversion in [AUV's Vision implementation](https://github.com/moeru-ai/auv/blob/v0.0.44/crates/auv-driver-macos/native/swift/Sources/AuvMacosNative/Ocr.swift). Use Vision on the same in-memory JPEG for word bounds, disabling language correction and vocabulary hints. A line box could span multiple cells. The isolated Linux bridge uses Tesseract on stdin and the X11 client area for image mapping. Neither path accepts a position from the model.

A focused grid can appear next to a list on the main screen. When editing an existing entry, suggest opening its text row before navigating to a destination. The [observed detour](../quality/duplex/observations/README.md) illustrates how navigation can hide the intended entry. A modal picker keeps the shorter choice hint.

The operator sees the grid and token. After approval recheck the protected-control state, picture digest, full window, sharing generation and input gate. A renewed gate check repeats validation. Resolve the single reviewed click locally and use the existing driver for delivery. An unchanged accessibility tree cannot prove the selection or persistence. The next shared picture can reveal selection. The file check belongs to evaluation.

## Retrying a visible target

Keep the identity check on a pictured control. When its proposed ID and label disagree, send back the same usable items under the argument names `target` and `target_label`. Preserve position and role so the caller can distinguish duplicate names. The caller must choose again. A drag requires a separate destination match. The retry supplies no new frame or permission. The existing expiration, refusal limit, fresh observation and review rules still apply.

The [workflow study](../quality/duplex/targets/README.md) also checks a risk in adapting [WebArena's repeated-action test](../research/skydive-steering.md). A return to previously visited controls can be part of a successful task. Keep outcome grading independent of the route, the transcript and the presence of a retry. A click on Forward cannot establish delivery. Apply the existing external action claim check to forwarding even when a later clause expresses uncertainty.

## Verifying local editor transitions

After a verified range replacement, remember whether the editor acquired a change indicator. Prefer the native [AXEdited attribute](https://github.com/phracker/MacOSX-SDKs/blob/master/MacOSX11.3.sdk/System/Library/Frameworks/ApplicationServices.framework/Versions/A/Frameworks/HIServices.framework/Versions/A/Headers/AXAttributeConstants.h#L1028) on the window or its close button. Missing values are unknown. The Linux study exposed a separate bullet next to a stable document caption. Require its appearance during the edit, the same caption above the text area and its disappearance after a reviewed Save. With either source, require the same complete verified text, focus, window and sharing generation. Report only the indicator change. The [application study](../quality/duplex/restore/README.md) verifies stored files independently.

Undo can restore text while selecting the original span. Allow that selection for final verification only when the complete original digest and the selected range's text match. A partial Undo must remove a suffix of the replacement with the remainder of the document unchanged. For an explicit request to undo the last edit, a matching partial receipt can propose another reviewed Undo within the desktop turn limit. A request for one key press cannot trigger this shortcut. Revalidate the unfinished replacement, sharing lease, focus and current frame at the host. Every key still requires local approval and a fresh interruption check.

## Limiting replacement text

[AUV's keyboard driver](https://github.com/moeru-ai/auv/blob/v0.0.44/crates/auv-driver-macos/native/swift/Sources/AuvMacosNative/Keyboard.swift#L115) sends individual characters. An editor can collect those events into separate Undo records. For an already valid range replacement, omit unchanged ends only when the resulting original span is unique in the full field and the resulting document matches the approved text exactly. Retain context for repeated numbers. Use the existing go-text Unicode segmenter on both complete documents to avoid cutting a grapheme. Keep the original range if no narrower one qualifies.

The review shows the complete changed line. The selection, driver and subsequent Undo checks use the actual dispatched span. Preserve the existing preflight, local approvals and full readback. Typing into a populated selection still requires an explicit replacement proposal. Return the current controls for a corrected proposal before attempting input.

For the [tabbed editor trials](../quality/duplex/ranges/README.md), omit a duplicate document caption from change marker detection only if a same-named tab fully contains it. A constraint in a separate clause can accompany an explicit final Save. Only a completed marker transition can shorten feedback in this case. The rule for authorizing a new proposal after an interrupted Save remains unchanged.

## Planning several replacements

The [client state observed with REA](../research/skydive-steering.md) includes pending review, steering revisions and interruption checks. It provides no evidence about the planner's implementation. Orb reuses its reviewed Undo continuation and AUV input path for a separate design tested in [real editors](../quality/duplex/plans/README.md).

For a current complete focused editor, the cascade can offer a plan of two to six distinct whole-line replacements. This was the original bound. Subsequent tests below replace it with the available lines and remaining action budget. Check the entire sequence against the current line choices and the host's document limits before the first proposal. One invalid plan can receive a diagnostic and be proposed again. The model cannot include a key press, Save or another call in a plan. Stop takes priority.

Only individual replacement proposals reach the host. Each consumes its own frame, goes through the user review and input gate, and requires an exact readback. Match the paired call, app, focused editor, last edited line and digest of the entire intermediate document before offering another step. A change of focus, mismatched readback, refusal or interruption discards the rest. Already accepted input can remain in the editor. A plan has no rollback guarantee. A requested Save still needs a separate decision. The host's earlier range reduction remains in effect.

## Checking the proposed document

[Real document trials](../quality/duplex/drafts/README.md) exposed two problems. A fixed six-line bound split a reasonable change across planning rounds. A structurally valid sequence removed dependencies before a model could see the resulting document.

Bound the plan by eligible lines and remaining action rounds. For a rewrite the cascade offers draft keys derived from the current visible line numbers. Each key can change one unique line. The host only receives ordinary replacements against literal text. A rejected plan can be repaired once per document digest in a turn. Isolate the attempt to the model's preceding proposal and validation feedback. Remove other tools and the preview. A fresh observation cannot reset that digest. Only a checked replacement plan or Stop can proceed from this inference.

For draft proposals, give the same configured model the current user request, original text and proposed final text in a separate read-only call. It receives no images, previous dialogue, action authority or permission to rewrite. Reject incomplete or unrelated proposals, invalid responses, cancellation and timeouts. A 15-second cap bounds the additional wait. Explicit old and new line pairs still use structural validation alone. Approval, exact readback and a separate Save decision are unchanged.

Allowing the second call to amend drafts caused unnecessary proposed revisions to correct documents. The final version can only return a judgment. Its assessment adds a provider request and may still withhold a working draft. It cannot attest to the final result. Verification in the application remains necessary.

## Pointing to rendered text

A visible caption may have no accessibility ID. The [native transfer trials](../quality/duplex/unseen/README.md) found a file pane exposing only its container. Reuse the local picture digest and [AUV Vision approach](#choosing-text-within-a-focused-grid) for a separate ink-only operation. Bind a short exact caption to the current shared window. Require the original image digest before recognition and again before drawing. Reject ambiguous, disconnected, weak or out-of-frame words. Keep the recognition boxes out of observations, history, future references and physical actions. Only a highlight, circle or arrow can use this path. A picture cannot grant permission to send input.

For ink, a blinking caret can cause a digest mismatch. Allow one new preflight and one more local capture per check, within the same deadline, only after a valid but different image. The digest must match exactly. Revalidate the sharing generation, active surface, protected fields and input gate. The reviewed grid-click path keeps its stricter confidence threshold, original samples and immediate rejection on any change. Keep the image appendix outside recognition.

On the isolated Linux display, enlarge the luminance image for annotation OCR. A branch with conflicting coordinates supplies no targets. Allow a preview only if that branch can be completely verified as inert layout in a bounded walk. An unexpected interface, unknown role, focus, editable state, defunct node or incomplete walk keeps the picture blocked. A separate picture block elsewhere in the tree always wins. Use rounded ends for a wide ring on both platforms to keep the outer letters legible.

A focused cell may have a formatting toolbar. Reuse the selection priority for nearby switches in a crowded observation. Preserve the raw tree for preflight and use only the new view's IDs for dispatch. Give an active cell its own selection guidance. Restrict advice to open another entry to the case where the requested entry is in a separate list.

## Retaining manual takeover through a queued observation

The input counter belongs to the serialized desktop session. Sample it before reading the foreground controls and install the baseline only when issuing an observation. Discard a background snapshot if manual input intervened. A request waiting for the lane must have no effect on a pending driver command. An explicit local approval records the counter at the decision event. Automatic scrolling retains the observation's original counter.

During a host pacing interval poll the counter at the same 20 ms cadence as AUV. Recheck after the input gate. A manual event cancels the pending physical step even when every visible control stayed unchanged. The [Linux takeover tests](../quality/duplex/takeover/README.md) exercise those two boundaries separately. Navigation in the X11 test bridge now uses the host's existing readback delay once. The unchanged accessibility and review checks still apply.

A floating mark belongs to one window. A bundle identifier alone cannot distinguish two documents in the same program. Recheck the foreground application's frontmost normal window, ID and bounds at draw time. Keep the window's reported title and geometry local and invalidate the marks when the window changes. The existing Mac hover timer uses the window server to avoid an Accessibility walk on the main queue. In the Linux test bridge keep checking the foreground window while a slow read is in progress and flush panel removal immediately.
