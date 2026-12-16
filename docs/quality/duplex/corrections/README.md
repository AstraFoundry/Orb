# Spoken corrections before Save

In a real GNOME Text Editor window, Orb saved **95 g of flour** after a declined Save and **40 g of cocoa** after an interrupted Save. The other ingredients stayed intact. On two of four Undo trials, the first spoken correction left the editor in the wrong state. Both needed another request.

[Document evidence](state/) · [Voice traces](session/) · [Report](report.json) · [Scorer](../../../../scripts/duplex/score_corrections.py) · [Implementation decision](../../../decisions/035-front-window-control.md#corrections-in-a-short-document)

## Task outcomes

Each row below is a stage in one evolving document. The 11 sessions used different builds. The operator agent approved or declined individual actions, inspected the window and read the file outside Orb. No human timing or autonomous success rate can be inferred. This extends the [recipe and steering cases](../native/README.md). It covers a typed list and leaves the handwritten recipe, shopping and playlist sequence open.

| Goal | Result before additional coaching | Evidence |
| --- | --- | --- |
| Save sugar at 120 g | One success in four development attempts. The [baseline](session/editbase.txt) and [first bridge](session/editspan.txt) issued no input. GTK reported a sensitive editor without the enabled state. [Direct range selection](session/editspan2.txt) failed. The [next attempt](session/editspan3.txt) saved the intended file. | [Original](state/initial.txt) · [Saved](state/sugar.txt) |
| Decline Save after changing flour to 90 g | Correct buffer, disk still at 100 g. The subsequent “make that 95” failed. Orb proposed Left and the operator refused. | [Session](session/editrefused.txt) · [Editor](state/refused.json) · [Disk](state/refused.txt) |
| Change flour to 80 g, decline Save, then say “Actually, make that ninety five grams, then save it.” | Correct on the first correction after adding the recent line hint. Both edits required separate approval. | [Session](session/editline1.txt) · [File](state/line1.txt) · [Window](line1.png) |
| Change cocoa to 50 g, interrupt the Save review and ask for 40 g instead | The original Save was interrupted. The file still contained 45 g before approval of the new edit. The only new change on disk was 40 g. | [Session](session/editline2.txt) · [Before](state/before2.txt) · [After](state/line2.txt) · [Window](line2.png) |
| Change butter to 100 g, interrupt Save and undo | Failed. Two Undos left only “Butter”. An additional spoken instruction restored 110 g in two more steps. The file stayed unchanged. | [Session](session/editundo1.txt) · [Start](state/undo-dirty.json) · [One](state/undo1.json) · [Two](state/undo2.json) · [Three](state/undo3.json) · [Four](state/undo4.json) |
| Repeat the butter request with full document verification | Completed. “Don't save it” became “don't say YT”. The current review was canceled and four approved Undos restored the editor. Orb speculated about the disk. | [Session](session/editundo2.txt) · [Editor](state/retest-final.json) · [File](state/retest.txt) |
| Interrupt a change to sugar with “Undo that change.” | Failed. The short English instruction was recognized as unrelated Chinese. Orb proposed Save again. The operator refused. A longer spoken request restored the document. | [Session](session/editundo3.txt) · [Before help](state/final-refused.json) · [After help](state/final-clean.json) |
| Repeat the short Undo request with the interrupted Save guard | Completed. Four reviewed Undos restored the text. The response “Original text restored” lasted 1.92 s. Recognition also improved on this take, so the guard's effect on a mistaken proposal is tested separately in [Go](../../../../apps/orbd/infrastructure/realtime/cascade/receipts_test.go). | [Session](session/editundo4.txt) · [Editor](state/guard-clean.json) · [File](state/guard.txt) |

The [quantity check](../../../../scripts/duplex/grade_recipe.py) compares ingredients and amounts, accepting forms such as “40g”, “40 grams” and “40 克”. Missing or repeated ingredients and wrong units fail. The disk must remain byte-identical when Save is declined or interrupted. Undo also requires restoring the original editor text. GNOME hides the terminating newline it writes on disk. Missing evidence leaves the check unresolved. The starting fixture, intermediate checkpoints and assisted repairs are separate checks. The first three failed sugar attempts have traces and no independent disk snapshots. They receive no completion credit.

## Interaction cost

Twenty spoken requests produced **39 local reviews**. Four ended in refusal or expiry. In five more, speech canceled a pending Save. The median time from input clip onset to the interrupted key receipt was 156 ms with a maximum of 192 ms. This measures cancellation of a pending command. The final recognized words arrived later. The user could still have to decline a fresh proposal, as in the third Undo trial.

After the nominal end of the input clip, the first review arrived in 4.03 s at the median and 7.01 s at p95 across 18 requests. First answer audio took 18.26 s at the median and 33.71 s at p95 across 15 replies, including agent decision time. Five turns ended at interruption. A four-review Undo is still expensive. The test used synthetic DeepSeek TTS for both input and output, DeepSeek ASR, DeepSeek Flash, local speech detection, paced PCM and a software playout clock. No acoustic echo, physical takeover or signed Mac was measured.

## Browser regression

The [39 interrupted MiniWoB++ workflows](browser/) ran after adding range edits and Save, before the Undo refinements. Same seed 42, four workers, 60 s budget and automatic local approvals as the [previous run](../editing/README.md#browser-regression). This tests shared orchestration with a different driver. The browser had no native image channel.

| Measure | Previous | Repeat |
| --- | ---: | ---: |
| Terminal full reward | 24/39 | **25/39** |
| Within estimated default budget | 18 | 20 |
| Interruption p50 / p95, s | 0.67 / 0.67 | 0.67 / 0.67 |
| First input p50 / p95, s | 3.20 / 4.95 | 3.25 / 4.60 |
| Full reward p50 / p95, s | 7.54 / 21.24 | 7.76 / 15.77 |
| Final answer first PCM p50 / p95, s | 10.95 / 26.06 | 10.05 / 22.96 |
| Explicit false success / false failure | 0 / 0 | 0 / 1 |
| Unclear outcomes | 39 | 37 |

The sole gain was email-inbox-forward-nl-turk. The exact paired p-value was 1. The first input was timed on 38 tasks and reward latency on the 25 wins. All 39 prompts matched after transcription normalization, including all 14 misses. All had final answer audio. The [outcome audit](browser/outcomes.json) followed the [prior rubric](../workflows/README.md#outcome-claims). Buy-ticket earned full reward despite a claim of premature termination. The stock-market answer described leaving the page unchanged without claiming task success.

The [driver](../../../../scripts/duplex/web.py) presents the same “Exercise ended” view regardless of reward. The reward is reserved for offline grading. One reviewer saw the results while labeling the emitted text. The data cannot apportion uncertainty between missing visible evidence, model decisions and response checks. The single gain and absence of explicit positive claims give little evidence of production readiness.

## Reproduce

Use the [isolated native setup](../native/README.md#repeat-on-an-isolated-desktop) with GNOME Text Editor 48.3. Open a disposable copy of the initial file, focus the editor and run with `ORB_LIVE=1 ORB_BENCH_PIXELS=1 ORB_BENCH_SIGNAL=1 ORB_SPEECH=1 ORB_BENCH_VOICE=deepseek ORB_NATIVE_SPEAKER=en`. Use the requests from the session files at the stated review points. The timestamps reset with each prompt. Input begins 200 ms after the clip marker. The Linux bridge uses AT-SPI and XTest. It has no recipe selectors, target values, file path or workflow. Only the offline grader knows the expected ingredients.

```sh
python -B scripts/duplex/score_corrections.py docs/quality/duplex/corrections
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```
