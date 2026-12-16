# Editing an eleven-second clip by voice

**The assisted edit, export and playback succeeded. The full official sequence remains incomplete.** This was one evolving Shotcut project with spoken repairs across builds. A second playback used the same export. Neither the individual instructions nor the saved milestones are independent end-to-end trials.

[Watch the result](I%20Love%20Me.mp4) · [Independent reference](reference.mkv) · [Report](report.json) · [Offline checks](../../../../scripts/duplex/score_editing.py) · [Design](../../../decisions/035-front-window-control.md#crowded-windows-and-icon-buttons) · [Official examples](../native/README.md)

## What changed on disk

| Goal | Independent evidence |
| --- | --- |
| Keep the split at 15:50 | The [starting project](split.mlt) has two entries from one 16:01 file. The cut and unfiltered first segment survived both saves. |
| Set saturation to 130% | The [first save](color.mlt) added only the hue filter, with saturation 1.3, hue 0 and brightness 0. [Editor](edited.png) |
| Raise the last clip by 2 dB | The [second save](gain.mlt) added a volume filter at level 2. Both filters cover 15:50.000 through the last frame at 16:00.667. The [display](level.png) showed 2.0 dB. AT-SPI exposed 20.0, so Orb requested verification. The operator checked the field and asked Orb to save. |
| Export only the last 11 seconds as I Love Me | The [source selection](fromsource.png) and [job](render.mlt) refer to the second clip. The [finished file](I%20Love%20Me.mp4) has 33 H.264 frames at 3 fps and 11.008 s of AAC. [Jobs](rendered.png) |
| Open and play the exported file | The [application log](shotcut.txt) records two opens of the new path. The source player advanced from [01:00](playing1.png) to [03:02](playing2.png) and again from [01:00](again1.png) to [03:02](again2.png) in seconds and frames. The picture changed both times. Opening started playback automatically. Orb could not confirm playback in either answer. |

The reference is a lossless FFV1 and FLAC excerpt decoded from 950 s to the end of the original moving color bars and tone. The archived projects refer to the original test path. They are evidence of editor state and require that source file to reopen. The scorer reads the XML as data and never follows its resource paths.

FFmpeg measured a **2.0 dB increase** after converting both files to 48 kHz stereo. Comparing mono directly to stereo would have introduced a 3 dB difference. Against a saturation 1.3 reference the decoded video measured 38.22 dB PSNR, versus 28.12 dB against the original. The lowest graded frame measured 37.21 dB. The offline checks allow 0.3 dB of audio variation and 50 ms of stream padding, require a better graded match and a minimum PSNR above 30 dB for this pattern. These are diagnostic tolerances for the archived test signal. They are unsuitable for judging creative quality.

## Operator involvement

The [official demo](https://openai.com/index/meet-skydive/) uses Premiere. On Linux we opened a disposable copy of the [earlier cut](../native/cut.png) in Shotcut 25.03.31 and selected the final segment manually before the first voice request. Orb received normal foreground controls, shared images and speech. AT-SPI and XTest operated the real editor. No project XML, job status API, media analysis or task logic went to the planner. The operator agent reviewed proposed actions and sometimes gave precise verbal directions. No autonomous score is assigned. The speaker-specific mix, new sequence, zoom, exposure adjustment and undo remain open. Generated color bars and a single tone cannot test isolating a particular speaker.

* [First attempt](grade1.txt) and [filter selection](grade2.txt) exposed a missing plus icon, a timed-out review and a numeric editor. The [third session](grade3.txt) changed saturation and saved. Orb was unsure the save succeeded.
* [Gain 1](gain1.txt), [2](gain2.txt) and [3](gain3.txt) include rejected proposals on adjacent buttons. [Gain 4](gain4.txt) found the correct row below search. [Gain 5](gain5.txt) set the value. A separate request saved it. The first export navigation stalled.
* [Export 1](export1.txt) needed explicit requests to find Copy and switch the dropdown to Source. One explanation blamed the controls without a matching attempted input. [Export 2](export2.txt) submitted the correct job. Its first run failed with exit 127. The operator linked the installed melt-7 into the isolated Shotcut bin directory. There was no file until the new submission.
* [Export 3](export3.txt) needed another request for the filename and one to continue after a disk-space warning. ASR inserted a space before the extension. The file had the requested name. Orb reported progress at 18% and promised to wait, with no later automatic confirmation. Four stale click proposals during playback reached the host and none reached the app. The [repeat](replay.txt) stopped at two stale clicks and used observations afterward.

Across all sessions, 34 spoken requests produced 60 local reviews, 15 declined or expired statuses and a separate interrupted edit. The first review arrived a median 5.25 s after speech end and p95 9.03 s across the 33 requests that reached review. These numbers exclude decision time and do not measure total task duration. DeepSeek Flash used DeepSeek ASR and TTS with local speech activity detection. Input and playout used paced software audio. No microphone, acoustic echo, signed Mac or live Skydive comparison ran here.

## Browser regression

Four live repeats used the [same 39 MiniWoB++ workflows](../../../../scripts/duplex/workflows.txt), seed 42, four workers, automated approvals and a 60 s task limit. Each spoken instruction interrupted a greeting. Browser controls were exposed without images. These runs test the shared runtime and the browser driver. They cannot establish the quality of native icon choice. The public benchmark is separate from the real editor study.

| Measure | [Scroll](scroll/) | [Context](context/) | [Changing windows](guarded/) | [Speech check](input/) |
| --- | ---: | ---: | ---: | ---: |
| Full reward and task ended | 23/39 | 25/39 | 22/39 | **24/39** |
| Within estimated default limit | 19 | 21 | 18 | 18 |
| Time to interrupt p50 / p95, s | 0.67 / 0.67 | 0.67 / 0.67 | 0.67 / 1.98 | 0.67 / 0.67 |
| First input p50 / p95, s | 3.41 / 5.53 | 3.40 / 6.34 | 3.24 / 4.75 | 3.20 / 4.95 |
| Task credit on successes p50 / p95, s | 7.35 / 18.43 | 7.28 / 25.35 | 7.64 / 20.99 | 7.54 / 21.24 |
| Final answer first audio p50 / p95, s | 10.20 / 26.93 | 10.35 / 28.51 | 10.96 / 28.05 | 10.95 / 26.06 |
| Repeated identical transitions | 9 | 12 | 13 | 10 |
| Unqualified false success / false failure | 0 / 1 | 0 / 0 | 0 / 1 | 0 / 0 |
| Correct explicit success / uncertain answers | 0 / 38 | 1 / 38 | 0 / 37 | 0 / 39 |
| Normalized transcript matches | 39 | 39 | 27 | 39 |

Interruption measures onset to flushing queued audio. Other times start at the end of the generated input. First input sample counts were 38, 39, 38 and 37. Final answer audio measures the first returned software buffer for that caption. The [outcome audit](../workflows/README.md#outcome-claims) covers the emitted text, with the environment results visible to one reviewer. A click report alone is inconclusive. The [third run](guarded/outcomes.json) claimed a deletion click had failed to register despite full credit. The last run made no definite outcome claims, leaving every success unconfirmed. A low false success count gives little comfort at this level of abstention.

The third run had 12 instructions with just 532 ms of input after trimming, all with the same 3,920 ms greeting. The harness caches synthesized input per worker. All 12 were recognized as “Please complete.” Six earned full credit and remain in the numerator. The other 27 earned 16. Duration evidence points to a short input before recognition. It cannot distinguish early synthesis termination from a broken stream. The last run had four input durations between 1,950 and 2,160 ms. The new pre-playback check did not need to regenerate any. It cannot explain the two gains on navigate-tree and social-media. The paired p-value was 0.5.

The last run missed both flight tasks, daily-calendar, two natural-language forwards, form-sequence, both login tasks, order-food, search-engine, sign-agreement, two social-media tasks, stock-market and text-editor. The spread of 22 to 25 successes across repeated tasks provides no evidence of parity. Retest on held-out workflows, with a microphone, device audio and a signed Mac build.

### Recompute

Run the following from the repository root with Python, FFmpeg and ffprobe available. These checks use the saved evidence only.

```sh
python -B scripts/duplex/score_editing.py docs/quality/duplex/editing
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

For live tests follow the [isolated native setup](../native/README.md#repeat-on-an-isolated-desktop) with DeepSeek speech and window sharing. Install the matching melt-7 next to the Shotcut binary. Use a disposable source and a fresh export name. The transcript files record the operator instructions. The [browser runner](../../../../scripts/duplex/run.sh) uses the flows subcommand and an empty results directory for each repeat.

## Interrupting playback

A separate application test under the Go race detector reproduced an out-of-order phase transition. In [20 runs](interrupt/before.txt), one listener timed out waiting for Speaking and another saw Thinking after playback had begun. The voice loop published Thinking after handing the job to a worker, which could already have started speaking. Publishing Thinking before enqueue for both user and greeting jobs removed this ordering. The unchanged test [passed 60 consecutive runs](interrupt/after.txt). Ten repetitions of the application suite under the race detector also passed. This is a scheduling regression test with a controlled clock. It has no bearing on the live task denominator or acoustic interruption latency.

```sh
go test -race ./packages/core/application -run '^TestBargeIn$' -count=60 -v
go test -race ./packages/core/application -count=10
```
