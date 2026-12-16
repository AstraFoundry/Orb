# DeepSeek speech on Linux

**Still experimental.** The repeat solved 21/39 workflows. Final answer audio started earlier on 35 workflows than in the [previous local run](../playback/README.md). The first physical input and interruption flush took longer. One corrected slide edit succeeded after seven separate approvals. This is insufficient evidence of Skydive parity.

## Routes

All live suites default to DeepSeek. The browser and desktop runs used Tide to synthesize test microphone clips and Stella for replies. Both used DeepSeek TTS with 24 kHz mono PCM. Orb resampled the clips to 16 kHz, trimmed their edges and sent 32 ms frames in real time. Silero detected speech on the local machine. DeepSeek ASR received WAV segments, including previews. DeepSeek Flash received the transcript and visible control data. No local recognizer or synthesizer supplied results in these runs. The common instruction and greeting were generated once per browser worker and reused. Their preparation time is excluded from the turn clock.

For the daemon, set `ORB_SPEECH_PROVIDER=deepseek` in the environment of the launched **orbd** process to pin both adapters and the cascade for that process. It reads existing DeepSeek credentials from Keychain, including a shared key when a capability has no profile. The switch contains no key and preserves saved settings. A missing key or provider error must not silently select a local model in this mode. The speech service still supports the other saved routes outside it. The test key was supplied on standard input only. No Mac preference was changed.

## Real desktop

Tests used LibreOffice Impress and GNOME Text Editor on an isolated Linux X11 desktop with AT-SPI, XTest and disposable data. Orb selected targets through the same computer tool. An operator agent reviewed each proposed input. The driver had no script for the chart or editor. The model did not see the evidence images or the offline grader. Speech input was synthetic. Hardware, echo, human approval times, signed macOS execution and AUV delivery remain unmeasured.

### Chart correction

[Before](dsstart.png) · [After](dsfinish.png) · [Trace](chartds-trace.txt) · [Saved slide](VoiceCloud.pptx) · [File checks](chart.json)

“Change the pie chart to a horizontal bar chart and put the legend at the bottom.” While Chart Type was awaiting approval, the operator said “Actually, put the legend on the right instead.” Both transcripts matched. The old click was canceled 186 ms after nominal onset. Orb observed the window again and retained the bar chart request. One invalid scroll was blocked and Orb recovered through observation.

No extra instruction was needed. The operator approved seven inputs and saved the file independently after the interaction. The saved chart was horizontal with the legend on the right. Values 10, 25, 17 and categories June, July, August matched the [source](../playback/Sales.pptx). The spoken result agreed. The final OK receipt came 45.66 s after the correction ended, including operator time. Audio began 3.32 s after OK. The previous two runs each needed a further instruction. The Position tab was already visible in this repeat, which limits comparisons.

### Correction during speech

In the [English](dscorrect-trace.txt) and [Chinese](dscorrectzh-trace.txt) trials, the user first requested a click, paused 640 ms, then forbade clicking and requested guidance. Both final transcripts matched after removing punctuation and case. Both circled New Tab. No click or review was recorded. The Chinese preview contained a recognition error before the final transcript arrived. The speech stream now continues consuming microphone frames while the final DeepSeek request is pending. A resumed utterance invalidates the pending result. The final request still waits for the ordinary silence rule.

### Interrupting a spoken description

| Metric from the end of speech, ms | [Trial A](ds2-trace.txt) | [Trial B](ds3-trace.txt) |
| --- | ---: | ---: |
| Transcript | 1,660 | 1,683 |
| Mark | 2,893 | 2,800 |
| First reply PCM | 3,934 | 3,933 |
| Estimated signal | 4,126 | 4,073 |
| Estimated playback end | 4,694 | 4,655 |
| Duck from onset | 153 | 153 |
| Flush from onset | 1,255 | 1,254 |

Both marked New Tab. B transcribed “new tab” as “new chat”. Both reply streams had zero estimated starvation. See the [signal model](../playback/README.md#overlapping-speech-in-gnome-text-editor). A used the first cloud revision and B used asynchronous final decoding. These two samples cannot establish a distribution.

An [initial attempt](ds1-trace.txt) ended too early. DeepSeek finished generating the first response while several seconds of audio were still queued. The Linux runner acknowledged completion immediately and quit before the redirect. It now logs GENERATED separately, waits for the estimated playback deadline and cancels the timer on flush. The production runtime already waits for a device receipt. The initial attempt is excluded from the two measurements.

## Interrupted browser workflows

Public MiniWoB++ exercises in offline Chromium with automatic approvals are separate from the official desktop examples. Each cohort used seed 42, four lanes and the [same 39 tasks](../../../../scripts/duplex/workflows.txt) with the same 60 s exercise budget. No page reward or expected result entered the prompt. Timing is median / nearest-rank p95 in seconds from nominal end of speech unless otherwise labeled.

| Measure | [Previous local](../playback/final/) | [DeepSeek A](run1/) | [DeepSeek B](run2/) |
| --- | ---: | ---: | ---: |
| Full credit | 22 | 23 | 21 |
| Observed within original time limit | 20 | 20 | 19 |
| Final caption sent to synthesis with PCM | 39 | 39 | 39 |
| Flush from onset | 0.63 / 0.73 | 1.32 / 1.32 | 1.32 / 1.32 |
| First input | 2.08 / 2.76 (35) | 3.16 / 5.19 (37) | 2.98 / 4.38 (39) |
| Time to full credit | 5.59 / 10.42 | 7.71 / 15.16 | 6.65 / 10.57 |
| First reply PCM | 10.30 / 30.13 | 3.73 / 24.44 | 5.31 / 25.69 |
| First PCM of final caption | 13.94 / 30.12 | 10.01 / 27.85 | 10.49 / 26.03 |
| Last action receipt to final PCM | 6.62 / 15.48 | 1.90 / 2.59 | 1.95 / 3.01 |
| Automatic reviews | 262 | 232 | 245 |

The common instruction was recognized in all 78 cloud trials. No stale audio was logged after a flush. The first benchmark process passed and wrote 39 validated records, but editing the shell runner during the run caused an EOF error on exit. The repeat used a fixed runner, an interruptible final ASR request and a fresh output directory. It exited successfully. Some desktop trials ran concurrently. B lost navigate-tree against the local run and gained no tasks. The median paired change in final PCM was −3.83 s and the p95 change was +5.92 s. These repeated, related tasks and live API timings do not establish a general reliability gain.

The [outcome review](outcomes.json) used the [earlier rules](../workflows/README.md). One positive reply matched a win, one negative reply matched a miss and 37 were unclear. The claim that navigate-tree ended before Orb could act was inaccurate because a click was attempted. Zero explicit false completions with only one positive report gives little assurance. A logged synthesis call does not guarantee accurate audible words.

## Speech readback

The [direct probe](readback.jsonl) used six fixed utterances and two voices. Ten of twelve transcripts matched after removing punctuation and case. Stella's “Here.” returned “Hier.” and Tide's “我无法确认结果” returned “我无法确认见过”. Both voices retained the negative instructions in these probes. The first TTS packet took 1.19 s at the median. Median full synthesis took 1.39 s and direct ASR took 1.01 s. This excludes turn detection, the model, desktop and playback.

## Reproduce

Offline verification uses the Python standard library.

```sh
python -B scripts/duplex/score_deepseek.py docs/quality/duplex/deepseek
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

New runs use paid DeepSeek services. Only use disposable content. Set up Chromium and the [Linux tools](../README.md#reproduce). The runner asks for a key at the terminal.

```sh
export ORB_BENCH_VOICE=deepseek
bash scripts/duplex/run.sh prepare
ORB_RESULTS="$(mktemp -d)" bash scripts/duplex/run.sh flows
ORB_RESULTS="$(mktemp -d)" bash scripts/duplex/run.sh readback
```

For the editor, use an isolated X11 display with accessibility enabled. Open a test document. Do not use a personal desktop.

```sh
export ORB_TEST_DISPLAY="$DISPLAY" ORB_LIVE=1 ORB_SPEECH=1 ORB_BENCH_SIGNAL=1 ORB_NATIVE_SPEAKER=en
python -B scripts/duplex/measure_native.py docs/quality/duplex/steering/on-overlap.txt
python -B scripts/duplex/measure_native.py docs/quality/duplex/deepseek/correction.txt
ORB_NATIVE_SPEAKER=zh python -B scripts/duplex/measure_native.py docs/quality/duplex/deepseek/correction-zh.txt
```

For Impress, follow the [review protocol](../playback/README.md#reproduce) with the DeepSeek settings above and the prompts in the slide trace. The operator recorded times using a monotonic wrapper around the interactive runner. Verify the saved copy using `scripts/duplex/grade_chart.py`. See the [full official case matrix](../native/README.md) and [remaining Mac checks](../../testing.md#front-window-control-on-macos).
