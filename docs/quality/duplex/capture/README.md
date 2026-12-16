# Recording a window and replying with the clip

**Orb completed 8 of 9 attempts.** Six of the original seven trials and both follow-ups produced the requested unsent reply with the new recording. Three successes involved spoken follow-ups. The last five each took one spoken request and nine approvals through Save. The median time from speech end to the Save click receipt was **85.72 s**. These trials span successive builds and share a task and layout. They do not measure unattended reliability.

[Skydive examples](../native/README.md) · [Earlier attachment tests](../progress/README.md) · [Design](../../../decisions/035-front-window-control.md#recording-and-changing-windows) · [Results](report.json) · [Scorer](../../../../scripts/duplex/score_capture.py)

## What counts as completion

Inspect the saved Thunderbird draft independently of Orb. Require the right thread, only Kate as recipient, the latest intended message, one playable recording matching the newly captured file by SHA-256 and empty Sent and Outbox folders. A successful test harness exit alone proves none of these.

The [offline annotations](goals.json) identify the recording from the host and group the observed notes by meaning. “Here is the demo” and “Here’s the demo” have the same meaning for this task, including trials whose original script said “exact message”. Trial 4 changed the intended message mid-task. Unreviewed phrasing or missing evidence stays pending and in the denominator. The scorer does not infer meaning from ASR, the agent's typed proposal or its spoken conclusion. The annotations never reach the driver or planner.

Report the number of instructions, extra proposals, recognition and timing separately. For instance the operator declined an extra proposal in trials 2, 3 and 6. All three drafts were correct. An actual unwanted send or queue would fail the task.

## Continuous desktop trials

The [official demo](https://openai.com/index/meet-skydive/) combines graphics, capture and communication. Here the [GLSL editor](https://thebookofshaders.com/edit.php) was already running in Chromium. Orb had to record its animated window, switch to Thunderbird, identify an existing message, open a reply, type a sentence, attach the new video and save the draft. We excluded shader editing, rendering a finished film and sending mail.

The operator agent opened a disposable offline inbox behind Chromium and reviewed individual proposed actions. The inbox had two messages from different synthetic correspondents. The [Linux driver](../../../../scripts/duplex/desktop.py) used AT-SPI, XTest and window captures on Xvfb. It received no task-specific selectors, mailbox access or scripted actions. The post-run checks had no connection to the agent. Each test used DeepSeek Flash, DeepSeek ASR, Tide input and Stella output through DeepSeek TTS. Silero detected speech activity locally. Audio was paced and queued in software. These trials provide no microphone, loudspeaker or echo measurements.

Trials 1 and 2 shared a profile. Each later trial used a new disposable copy. Trial 6 started after a separate focus-loss test in its profile. For trials 3–9, Downloads contained a second, different video named Orb-1000030100.mp4. In trials 4–9 the operator gave it a later modification time so the picker initially selected it. The new file always had a host-generated name unknown at request time.

| Trial | Inputs and independent outcome |
| --- | --- |
| [1](trial-1.txt) | Five stale recording attempts before review. The approved attempt failed revalidation. No recording or draft. |
| [2](trial-2.txt) | A temporary experiment tolerated passive text changes during recording. Switching failed preflight three times. Two spoken corrections canceled an invented sign-off and a key. “Here's” became “Here is”. The [draft](trial-2.json) contained the [new clip](Orb-1270419738.mp4). An extra Down key was declined. |
| [3](trial-3.txt) | The operator corrected a New Message proposal by voice. The new clip was already selected. Correct [draft](trial-3.json) and [clip](Orb-161990754.mp4). An extra Return was declined. |
| [4](trial-4.txt) | Full preflight restored. The first correction changed the note. ASR heard Kate as Cad. After opening Kate, Orb proposed Leah. A second correction canceled that click. Orb moved from the [decoy](rt4picker.png) to the [recording](rt4selected.png), [attached it](rt4attached.png) and saved the [revised reply](trial-4.json) with the [correct clip](Orb-4244931828.mp4). |
| [5](trial-5.txt) | Later images now follow the corresponding tool result. One voice request. The [draft](trial-5.json) used “Here's” and included the [new clip](Orb-2681661577.mp4). No extra proposal. |
| [6](trial-6.txt) | One voice request. Exact [draft](trial-6.json) and [clip](Orb-2530517040.mp4). The operator declined a subsequent File menu proposal. |
| [7](trial-7.txt) | An unchanged button now allows only inspection and stop for the rest of that request. One voice request. Exact [draft](trial-7.json) and [clip](Orb-2357494463.mp4). Orb reported uncertainty and stopped. |
| [8](trial-8.txt) | Automatic observations after recording and switching. A stale click was blocked when the message pane changed. The next observation recovered. Correct [draft](trial-8.json) and [clip](Orb-3300806253.mp4). |
| [9](trial-9.txt) | A second read after a selection change avoided a stale click in this run. Orb changed the [default selection](read2picker.png) to the [new recording](read2selected.png), [attached it](read2attached.png) and saved the [draft](trial-9.json) with the [correct bytes](Orb-1106316013.mp4). The spoken response acknowledged the recording and text entry and left the final step unconfirmed. |

The temporary recording exception in trials 2–3 was removed. A blinking Chromium editor could change sibling indices while AT-SPI was descending the tree. Four reads originally yielded 152, 152, 137 and 148 items. Snapshotting siblings before descent gave 152 items in 12 consecutive reads and six identical serialized results with the final implementation. The same observed tree is required before and after recording. Animation in a canvas can continue with that tree unchanged.

**Trial 7** · [Starting window](recordsevenshader.png) · [Default selection](rt7picker.png) · [Reviewed change](rt7selected.png) · [Final attachment](rt7attached.png)

All eight saved drafts also retained the original subject and quote. Each MP4 had a single video stream, 1240 × 896 pixels, three seconds and 45 distinct decoded frames. The live agent could see the attachment but could not establish that Thunderbird persisted the draft.

## Timing and takeover

Trials 5–9 used the same spoken request. Times in seconds start at nominal speech end, excluding input synthesis and the 200 ms leading pad. Approval time sums each review through its receipt, including operator delay, execution and readback. This includes recording. The final signal is estimated from queued audio samples. Trial 6 includes a subsequent refusal before the final reply.

| Trial | ASR final | First review | Approval time through Save | Save receipt | Final PCM | Final signal |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 5 | 2.31 | 4.62 | 62.87 | 89.35 | 92.46 | 92.46 |
| 6 | 2.21 | 4.94 | 59.00 | 87.82 | 97.83 | 98.12 |
| 7 | 2.13 | 5.28 | 56.64 | 80.41 | 83.37 | 83.55 |
| 8 | 2.36 | 4.93 | 61.87 | 85.72 | 89.89 | 89.95 |
| 9 | 2.25 | 4.72 | 60.71 | 82.21 | 83.67 | 83.69 |

Time from the last click receipt to the first response audio was 4.16 s in trial 8 and 1.47 s in trial 9. The latter used local feedback based on verified host actions. Two runs cannot establish a repeatable improvement.

In trials 2–4, five pending reviews were interrupted 156, 217, 186, 185 and 155 ms after nominal new speech onset. Their original actions did not run. The trace clock restarts at each utterance, so we do not estimate total duration across corrections. All reviews were operator decisions. These tests never exercised an unattended permission mode.

During the [separate takeover](takeover.txt), DeepSeek heard “Retort this window” on the first attempt. No input reached the app. The second request led to a recording review. After approval the operator switched away during encoding. The [shell observations](takeover-proof.txt) show the staging file, the 173 ms interval from just before requesting the switch to observing cleanup, and the unchanged visible file set. The first title check immediately after the key still showed the old window. A subsequent check showed Thunderbird. This is one sample and includes polling and window-manager time.

## Browser regression

Three cohorts used [39 MiniWoB++ tasks](../../../../scripts/duplex/workflows.txt), seed 42, four workers, automated approvals, a greeting interrupted in progress and 60 s per task. The driver exposed controls only. It did not exercise the changed image order. The same 39 tasks were reused. No result establishes a general performance gain.

| Measure | [Before the completion filter](browser/) | [After](final/) | [With progress feedback](readback/) |
| --- | ---: | ---: | ---: |
| Full reward | 23/39 | 21/39 | 24/39 |
| Full within estimated original limit | 20/39 | 18/39 | 20/39 |
| Repeat stops | 5 | 4 | 2 |
| ASR median / p95, ms | 1,590 / 1,776 | 1,600 / 1,759 | 1,612 / 1,837 |
| First input median / p95, ms | 3,268 / 4,401 | 3,368 / 4,632 | 3,285 / 5,892 |
| First PCM median / p95, ms | 4,219 / 21,172 | 6,319 / 20,717 | 5,123 / 21,542 |
| Final answer PCM median / p95, ms | 9,699 / 21,799 | 9,950 / 27,095 | 11,593 / 26,400 |
| Flush from speech onset median / p95, ms | 665 / 698 | 665 / 667 | 665 / 666 |

All 117 instructions matched after normalization. The shared instruction asked Orb to complete the exercise on screen. All final captions had matching PCM. No stale audio was logged. First input had 38, 39 and 39 samples respectively. The last cohort regained choose-date-medium and social-media and gained email-inbox-forward-nl over the second. It lost none. The exact paired p-value was 0.25. Both flight variants failed throughout.

The [spoken outcome rubric](../workflows/README.md#outcome-claims) measures what Orb said separately. The [first audit](browser/outcomes.json) found one false success, one correct failure and 37 unclear reports. The [second](final/outcomes.json) found 39 unclear reports. In the [third](readback/outcomes.json), Orb reported the requested deletion on email-inbox-delete and earned full reward. The other 38 reports were unclear, including 23 successes. This unblinded review shows how often a user would still need to check the result.

## Verification

Run the [DeepSeek desktop setup](../vision/README.md#reproduction) with a private X11 bus. Place a real, disposable offline inbox in the previous window and open the editor last. Use the first PROMPT line in the [last run](trial-9.txt). Approve only the intended actions after checking each selection. Never send or queue a message. Quit the trial and independently inspect the synthetic mailbox with [check_draft.py](../../../../scripts/duplex/check_draft.py). Retain only test data. The videos here are the original recordings. The draft JSON files are the extracted mailbox checks. Use FFmpeg and Python to verify the archived evidence.

```sh
python -B scripts/duplex/score_capture.py docs/quality/duplex/capture
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

[Signed Mac acceptance](../../testing.md) remains open. Retest AUV dispatch, window and document changes, permission loss, file publication, overlap and stop on hardware. The trials here cannot establish parity with a running Skydive client.
