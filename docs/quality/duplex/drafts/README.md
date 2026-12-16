# Checking a proposed document before input

The final build saved a new bar chart correctly and stopped before editing a moving sphere grid. Across ten new attempts at that grid, **none completed the requested save**. Planning across several lines helped on regular documents. Draft checks sometimes withheld working content.

[Artifact checks, timings and decisions](report.json) · [Operator assessments](reviews.json) · [Design](../../../decisions/035-front-window-control.md#checking-the-proposed-document) · [Previous attempts](../plans/README.md)

## Live application results

The operator agent opened disposable files in GNOME Text Editor on Linux X11 and reviewed each input. Orb used generic AT-SPI and XTest, live foreground previews, DeepSeek ASR, Flash and DeepSeek TTS for both paced speech input and replies. The operator read the saved files separately and rendered the SVG results in Inkscape 1.4 after each successful Save. Only Orb's editor actions count toward completion. No expected artifacts or task-specific controls were supplied to the agent.

Times run from the end of synthetic speech to the first reply PCM. The final column subtracts review wait time. A review includes accepted input that the host subsequently blocked.

| Attempt | Result | Reviews | Reply, s | Outside reviews, s |
| --- | --- | ---: | ---: | ---: |
| [Workshops](workshops.txt) | [Saved](workshops.disk) all eight longer workshops, preserving all three [breaks](Workshops.txt) | 9 | 73.75 | 30.22 |
| [Traffic light](lights.txt) | First circle changed in the [editor](lights.json). Revalidation stopped the second input. [Disk unchanged](lights.disk) | 2 | 26.23 | 11.26 |
| [Traffic light repeat](signals.txt) | [Saved](signals.disk) equal circles vertically aligned in red, yellow and green | 4 | 33.50 | 18.75 |
| [Bar chart](bars.txt) | [Saved](bars.disk) heights of 80, 160 and 120 with all bottoms at 220 and the tallest bar orange | 4 | 36.47 | 19.69 |

[Original traffic light](original.png) · [Original bar chart](bars-before.png)

![Inkscape rendering of the repeated traffic light task](signals.png)
![Inkscape rendering of the bar chart](bars.png)

Workshops used the expanded plan capacity before draft checks. The traffic light attempts used the experimental checker that could propose corrections. The second used a fresh editor session and a different window arrangement. It is unclear what changed at the first review. The bar chart and final grid attempt used the same build with the read-only check. The requests and evidence are development samples. No paired Skydive runs, physical audio or signed macOS/AUV tests are included.

## Where the grid failed

Each request started from the same [single sphere](../plans/base.disk) in a fresh conversation. The request was unchanged. All ten files stayed at the original bytes. The only attempt that changed the buffer was the seventh. There was no spoken success claim on these failed requests. No recovery is included.

| Trace | Evidence |
| --- | --- |
| [Original bound](diagnose.txt) | The plan count fell outside two to six. The next attempt supplied an invalid first replacement. |
| [Available lines](fit.txt) | Change eight contained six lines. The retry put 241 characters on one line. |
| [Complete draft](whole.txt) | Drafts contained 15 and 19 lines for 14 available positions. |
| [Rejection feedback](repair.txt) | A repeated observation reset the retry allowance. Three invalid drafts. |
| [Line keys](keyed.txt) | Two drafts referred to absent lines. |
| [Restricted retry](focused.txt) | A source line could not be matched on either proposal. |
| [Editable positions](slots.txt) | The first proposal used three unknown keys. Two subsequent plans each changed seven lines. After 14 reviews and 137.89 seconds to reply, the [buffer](slots.json) still lacked a final color output. |
| [Experimental check](preflight.txt) | Invalid input proposals followed by an empty plan and an overlong line. No semantic check ran. |
| [Experimental repeat](again.txt) | The checker withheld the proposal. The trace does not identify the reason. |
| [Read-only check](lastgrid.txt) | Stopped before the first edit. The trace shows a check and pause, without the model verdict. |

A temporary Go build overlay added PLAN_REJECT and PLAN_LENGTH diagnostics in the response loop, printing the existing validator reason on rejection and the number of proposed lines on success. These diagnostics do not change the model request or desktop operation. Earlier syntax experiments were removed. The current [test harness](../../../../apps/orbd/internal/runtime/native_bench_test.go) logs planner availability and draft checks. A test runner PASS only reports a clean exit.

## Independent review of recorded drafts

This check does not control the desktop. It replays the original voice prompt and the recorded editor values through the same Flash model. It tests withholding decisions separately from task outcomes. Each pass contains the same six records. The second pass reverses their order. The [first](trial.txt) and [next two](amendments.txt) experimental passes used a checker allowed to propose amendments. It proposed changes to the correct tea list twice. The amendments were never typed. That path was removed.

The [final three passes](judgments.txt) used a read-only checker. Median request time was 0.87 seconds. These are repeated judgments of six records, with no independent holdout.

| Recorded document | Evidence | Passed through |
| --- | --- | ---: |
| [Grid missing color output](slots.json) | Incomplete | 0/3 |
| [Grid missing entry point](../plans/group.json) | Incomplete | 0/3 |
| [Moving grid](../plans/feedback.json) | Rendered after a [separate Save](../plans/saved1.png). Similar palettes make visual distinctness debatable. | 2/3 |
| [Traffic light](signals.json), [schedule](workshops.json), [tea](../plans/tea.json) | Requested facts verified | 9/9 |

The last pass labeled the working grid unrelated. This is a potential false rejection. A successful render alone cannot settle the visual requirement. Neither the decision nor the transcript controls the live task score.

## Reproduction

Run the [offline checks](../../../../scripts/duplex/score_drafts.py) from the project root. The optional [recording test](../../../../apps/orbd/infrastructure/realtime/cascade/draft_bench_test.go) uses a paid DeepSeek credential and sends the six synthetic document pairs to the provider. It never executes a desktop action. Run in Bash with the local Go environment configured.

```bash
d=docs/quality/duplex/drafts
python -B scripts/duplex/score_drafts.py "$d"
(
  set -eu
  set +x
  temporary=$(mktemp -d)
  trap 'rm -f "$temporary/check.test" && rmdir "$temporary"' EXIT
  go test -tags orbbench -c -o "$temporary/check.test" ./apps/orbd/infrastructure/realtime/cascade
  read -rs -p 'DeepSeek key ' key
  { printf '%s\n' "$key"; python -B scripts/duplex/score_drafts.py "$d" --inputs; } |
    ORB_REVIEW_RECORDINGS=1 "$temporary/check.test" -test.v -test.run '^TestReviewRecordedDraft$'
)
```
