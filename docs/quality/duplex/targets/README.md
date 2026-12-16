# Target selection and repeated navigation

**Orb completed 52 of 78 attempts with the reminder and 50 of 78 before it.** Of 39 workflows, 23 succeeded on both seeds, six on only one and ten on neither with the reminder. The change is too small to establish a reliable improvement. Inputs fell from 483 to 421. Median delay to first audio of the final answer rose from 12.42 to 13.42 seconds. P95 fell from 36.23 to 31.67 seconds.

[Results](report.json) · [Scorer](../../../../scripts/duplex/score_targets.py) · [Control policy](../../../decisions/035-front-window-control.md#retrying-a-visible-target) · [Native application trials](../native/README.md)

| Measure | [Earlier 42](../fields/recheck/) | [Retry 42](retry/) | [Reminder 42](advisory/) | [Retry 73](variants/) | [Reminder 73](advisory73/) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Completed | **21/39** | **23/39** | **24/39** | **27/39** | **28/39** |
| Within original budget | 16 | 18 | 17 | 21 | 23 |
| Target limit reached | 5 | 0 | 0 | 0 | 1 |
| Tasks with repeated input after returns | 1 | 4 | 1 | 5 | 3 |
| Dispatched inputs | 187 | 252 | 200 | 231 | 221 |
| First input, s | 2.95 / 4.42 (33) | 2.81 / 4.36 (38) | 2.89 / 5.23 (39) | 3.32 / 5.90 (38) | 2.92 / 4.31 (37) |
| Completion, s | 9.17 / 22.09 | 9.18 / 21.31 | 9.26 / 25.49 | 9.24 / 25.51 | 9.85 / 25.66 |
| Final answer, s | 11.46 / 25.18 | 12.09 / 36.23 | 12.97 / 31.67 | 14.79 / 45.08 | 14.13 / 34.68 |
| Playback flush, ms | 665 / 667 | 665 / 669 | 665 / 667 | 665 / 668 | 665 / 697 |

Completion latency covers successful attempts only. First input counts are in parentheses. All 39 episodes in each column have final audio and flush timings. All 156 new requests matched after transcript normalization. The environment still recorded 54 misses.

## Test

The [same 39 MiniWoB++ workflows](../../../../scripts/duplex/workflows.txt) ran in isolated Chromium on Linux with two seeds. One synthesized English instruction interrupted playback in each episode. Each page displayed its own objective. DeepSeek TTS supplied both voices. DeepSeek ASR and Flash handled recognition and planning. The driver shared visible items and optional images. It withheld passwords, images of password pages, hidden answers and rewards. Only these disposable pages had automatic approval. No actual order, booking or message could leave the fixture.

Each attempt earns one point for a terminal environment reward of 1 within the 60 s page budget. Failed, partial and unfinished tasks stay in the denominator. Both login tasks count. The [protocol](../README.md#how-to-read-the-numbers) explains the estimated original time limits. Times are median / nearest-rank p95 from speech end, except flush from nominal speech onset. First audio means a software buffer of the final answer. Four workers ran concurrently. Some timings overlap local build activity.

## Target selection

The [earlier build](../fields/recheck/) stopped five times after repeated target mismatches. The first revision repeats the visible items with matching argument names after a rejected selection. Two of those five tasks succeeded on the next seed-42 run. Neither new attempt had a label mismatch. Four other tasks did, of which two succeeded. There is no paired evidence for attributing those gains to a successful retry. Relative to the earlier run, four workflows improved and two regressed (exact paired p = 0.688). Seed 73 had different page data and no earlier baseline.

## Returning to a view

In 30 archived seed-42 cohorts with receipt identities, 669 of 1,170 attempts succeeded. In 40 attempts, three successive pointer actions returned to previously visited controls and a later input repeated the same action from the same view. Six of these tasks succeeded. This is a screening measure from logged identities. It does not establish if a warning was displayed or whether the repeated operation caused the success.

The second revision adds a reminder after three such returns. The model can still take a justified next step, including previously valid navigation. Existing safeguards against unchanged results and repeated identical transitions remain in force. A different page, a keyboard edit or an interruption breaks the sequence. The runtime never sees task names or scores.

On seed 42 the reminder build gained two workflows and lost one. On seed 73 it gained four and lost three (exact paired p = 1 for each comparison). Social-media improved on both seeds. Email-inbox-forward regressed on both. In the [seed-42 miss](advisory/flow-01.jsonl) the repeat limit fired before even three consecutive returns. Search-engine exhausted target verification on [seed 73](advisory73/flow-03.jsonl). The runs were sequential and use related tasks.

## Spoken feedback

On the reminder build, the window became unreadable after an input 61 times. Of these, 52 succeeded and nine failed. A delivery receipt alone cannot distinguish them. No unqualified false success or false failure was recorded. One reply correctly reported noncompletion and **77 of 78 replies left completion unclear**. The earlier [misleading forwarding statement](../fields/README.md#what-a-reply-tells-the-user) is covered by a separate speech and caption regression test. Neither the claim review nor target retries affect completion credit.

## Reproduction

From the repository root, run the offline check with the standard library.

```sh
python -B scripts/duplex/score_targets.py docs/quality/duplex/targets
```

After [preparation](../README.md#reproduce), use a fresh directory for each live run. Replace 73 with 42 for the original task data. Each run requires a paid test key. Review spoken outcomes separately using the [claim rubric](../workflows/README.md#outcome-claims). The archive has one reviewer with access to rewards.

```sh
ORB_RESULTS="$(mktemp -d)" ORB_BROWSER_VIEW=pixels ORB_FLOW_SEED=73 bash scripts/duplex/run.sh flows
```

The benchmark does not measure the official application scenarios, approval time, physical sound, echo, user takeover during AUV dispatch or a signed Mac build. Those still require separate evidence.
