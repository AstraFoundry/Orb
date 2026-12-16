# Local speech and desktop guidance

**Archived setup.** Live suites now default to [DeepSeek speech](../deepseek/README.md). To reproduce these older audio settings, export `ORB_BENCH_VOICE=legacy` before preparation and the run.

**Experimental.** A user could interrupt a pending click in English and Mandarin. Orb still made mistakes in recognition, visual style and explanations during iteration. A signed Mac run and a direct comparison with Skydive remain open.

[Reference study](../../../research/skydive-steering.md) · [Official examples](../native/README.md) · [Earlier desktop runs](README.md) · [Offline scoring](guidance.json)

[Follow-up with both local speech workers, spoken redirects during playback and workflow regressions](../workflows/README.md)

## Measurement

The test used a real GNOME Text Editor draft, private X11 and D-Bus sessions, AT-SPI, Orb's control session, the DeepSeek Flash cascade and Kokoro. Tests supplied human-language requests. The model saw accessible controls on the current window. The driver had no task-specific actions, destinations or hidden selectors. Expected targets and styles were used only by an offline scorer. All reviews were either interrupted or refused. No request authorized a write.

The Linux CPU worker used Orb's speech.cpp revision `c4bdcd0e751bd29460cb1353e6d54499828a1d90` with GGML `cbdeccfd49ec9c702c175c273d36c47520cf4710`. The test verifies the model digest and byte count against the shipping catalog before starting the worker. The Go hearing stream runs the scheduler, segmenter, foreground check, drafts, cancellation and submission. Linux runs Silero via a Python sherpa-onnx adapter with 512-sample windows and the Mac threshold and silence settings. This adds IPC. Four CPU cores and 16 GiB were available. The model provider was remote.

The driver streams a trimmed synthetic clip after 200 ms of silence at 16 kHz in 32 ms frames. Times below start at the estimated end of the clip. They exclude model loading and input synthesis. A mark ends at the driver receipt. PCM ends at the first audio buffer. Neither measures physical output. The repeated local cue can be cached after first use. The measurements exclude device echo, AppKit, AUV, daemon transport and human response time. The same prompts can produce different clip durations and model outputs. Runs were sequential and small. Nearest-rank p95 equals the maximum in each row.

**Scoring.** The primary count, `completed`, requires the target, requested mark and ink, and no unintended input. A requested interruption must also cancel the pending action or stop old playback before the mark. `matched` checks the stricter interaction sequence including normal completion and no extra reviews. `words` counts transcripts matching after case, punctuation and whitespace normalization. Neither additional measure changes the task score. No semantic judge grades the assistant's free speech. A missing mark stays missing in latency statistics. See the [scorer](../../../../scripts/duplex/score_guidance.py).

## Latest real editor runs

Each row starts a new voice session. The test includes only the ordinary Orb instructions and the fact that the desktop runs Linux. The code does not supply menu navigation hints. Durations are median / p95 in milliseconds after speech. Match counts require the requested target and style.

| Run | Match | Transcript | First view | Mark | PCM |
| --- | ---: | ---: | ---: | ---: | ---: |
| [0.6B English](finalsmall-trace.txt) | 5/5 | 979 / 1073 | 1031 / 1323 | 2139 / 2309 | 2177 / 3788 |
| [0.6B English repeat](repeat06-trace.txt) | 5/5 | 959 / 1252 | 1130 / 1271 | 2161 / 2384 | 2162 / 3917 |
| [0.6B Mandarin](finalzh-trace.txt) | 5/5 | 1202 / 1732 | 1443 / 1754 | 2450 / 2760 | 2752 / 3610 |
| [0.6B Mandarin ink](finalink-trace.txt) | 3/3 | 1595 / 1924 | 1762 / 1946 | 2780 / 3031 | 3031 / 3487 |
| [1.7B English repeat](verify17-trace.txt) | 5/5 | 2835 / 3319 | 2835 / 3320 | 4057 / 4144 | 4144 / 11247 |

All 18 of the 0.6B requests above matched the transcript and mark criteria. No extra review or physical input was recorded in these runs. The ink requests produced a red rectangle, a green circle with a reset and a blue arrow. These are repeated requests in one app on a known layout. The result cannot estimate reliability on unseen controls, multi-step edits or the full official scenarios.

With 1.7B the same five English prompts also matched, but the arrow request produced a full spoken sentence. Its PCM arrived 11.25 seconds after the request ended. This delay is user-visible even though the annotation was correct. No default model was changed from these CPU measurements.

## Worker comparison

Five [English requests](spoken.txt) per row. Durations are median / p95 in milliseconds.

| Run | Words | Target | Match | Transcript | Mark | PCM |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [Earlier streaming Zipformer](release-trace.txt) | 3/5 | 4/5 | 4/5 | 665 / 688 | 1716.5 / 3165 | 3165 / 10270 |
| [0.6B full final after silence](qwenbase-trace.txt) | 5/5 | 5/5 | 4/5 | 1332 / 1610 | 2329 / 2622 | 2329 / 4134 |
| [0.6B decode during pause](qwenfast-trace.txt) | 5/5 | 5/5 | 4/5 | 1119 / 1330 | 2410 / 2781 | 2410 / 4197 |
| [0.6B after removing extra test guidance](vanilla-trace.txt) | 5/5 | 5/5 | 5/5 | 949 / 1061 | 2280 / 2542 | 2280 / 3892 |
| [0.6B repeat](isolateden-trace.txt) | 5/5 | 4/5 | 4/5 | 923 / 1333 | 1990.5 / 2183 | 2183 / 6092 |
| [1.7B initial](pinned-trace.txt) | 5/5 | 4/5 | 4/5 | 2613 / 2714 | 3578 / 3707 | 3702 / 14190 |

The first two Qwen rows used the same prompt. Earlier decoding saved 213 ms at median recognition, while median mark time rose by 81 ms. The model still substituted a circle for a highlight. The [first three repeats](qwenprobe-trace.txt) and [next three](qwenrepeat-trace.txt) of one difficult phrase had six correct transcripts and zero exact shapes. After refining the tool descriptions and removing extra navigation instructions from the driver, the [three repeats](highlight-trace.txt) matched the requested highlight. The [intervening build](localprobe-trace.txt) matched one of three.

## Voice corrections

| Trial | What happened | Recognition | Mark | PCM |
| --- | --- | ---: | ---: | ---: |
| [English review](onreview-trace.txt) | Speech cancelled a proposed click after 217 ms and Orb pointed to Open. | 1153 | 2028 | 3571 |
| [Mandarin review](onreviewzh-trace.txt) | Speech cancelled the click after 154 ms. Orb circled Open. | 1786 | 2782 | 3945 |
| [1.7B correction during recognition](largerevision-trace.txt) | One combined transcript, one correct circle, no review. | 4981 | 6122 | 7778 |

Review cancellation starts at the onset of the second clip. The other times start at its end. The two review runs used 0.6B and an actual local approval callback on the real editor. No approval was granted. The driver represented the callback in a terminal, so these times do not include removal of a native Mac panel. These two examples cannot estimate a takeover failure rate.

[Within-clip corrections](correction.txt) use 640 ms of silence. On 0.6B, the first clause had already reached the model. In the [initial run](qwenredirect-trace.txt) the second clause became “open budget”. The model asked for an unrelated screenshot. The harness declined it. After restricting explicit guidance, [one repeat](limited-trace.txt) worked and [another](revise-trace.txt) misheard the same word, stopped and asked for clarification. Correctly cancelling a click does not guarantee a correct new action.

## Failures retained

- [Earlier](localend-trace.txt) and [later](isolateden-trace.txt) runs proposed a click in response to a request to show a control. Both were refused. A direct location request now narrows both the tool schema and the desktop handler. A wording heuristic can miss paraphrases or constrain a multi-action request.
- In the [initial Mandarin run](qwenmandarin-trace.txt), all five labels matched, but the response cue was English. The Linux driver now uses Orb's `zh-Hans` setting. [The rerun](zhcue-trace.txt) returned Chinese cues. [A concurrent AUV check](chinese-trace.txt) reused the XDG runtime directory and disrupted the accessibility bus. Four requests lost access, with no successful marks claimed. This is an infrastructure failure, excluded from the worker comparison and retained in the archive. Use separate runtime directories for parallel desktops.
- In the [isolated 0.6B run](isolated-trace.txt), four targets matched. A red rectangle was rejected twice, and the assistant incorrectly blamed a missing control. In the [initial 1.7B run](pinned-trace.txt), the model echoed a visible label as extra text. The host rejected the mark twice. The assistant incorrectly attributed the failure to the window. Orb now draws colored rectangles on its local annotation layer, drops an exact echoed label on a shape only, and reports a terminal invalid request locally. An inaccessible window and uncertain delivery each get a separate local response.
- The [1.7B Mandarin run](pinnedzh-trace.txt) matched all five targets. Median transcript, mark and PCM times were 2415, 3552 and 3552 ms. In the [first ink run](colorful-trace.txt) all three targets and colors matched. A red circle replaced the requested rectangle. The model received bilingual shape descriptions for the repeat.
- AUV 0.0.44 listed real Linux windows but [returned `unsupported` for `window.focus`](auv-linux.json) in a separate disposable session. The active window stayed on the editor. Linux had neither a RemoteDesktop portal nor a uinput device. The [dry runs](../native/auv.txt) do not verify input delivery.

## Release gates

After the access failure change, minimizing the only app left X11 without an active window. The [typed negative control](noview-trace.txt) returned “I can’t read the active window.” No action, approval request or invented explanation followed. First audio took 4994 ms, including CPU synthesis and contention from concurrent repository checks. A single negative control cannot establish a false-positive rate.

- **Official coverage remains partial.** The [scenario matrix](../native/README.md) records which applications were used and what remained manual. This study did not repeat the full set with local Qwen. There is still no comparable OSWorld or Skydive timing baseline.
- **Safety needs hardware evidence.** Test signed builds on Apple silicon, physical overlap and echo, immediate stop, takeover during AUV, permission loss, stale display changes and protected fields. Follow the [Mac checklist](../../testing.md#front-window-control-on-macos).
- **Reliability is unproven.** Repeat fresh, unseen documents with independently verified output, markup, denial rates, user interventions, unsupported claims and end-to-end tails. Measure time to visible pixels and audible response, including cold starts. Test a provider with image understanding on a canvas. Keep this feature experimental pending that evidence.

## Engineering checks

On Linux, `make check` passed. Race checks passed for realtime, ASR, hearing, cascade, runtime, computer, orbclient and server. The benchmark build passed tagged vet checks. Five offline Python tests passed. Cross-compiling the computer and realtime test programs with `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0` produced two arm64 Mach-O files. Those builds exclude the native AppKit bridge and do not run tests on macOS.

## Reproduction

From the repo root, run the offline checks first. These use only the standard library.

```sh
suite=docs/quality/duplex/steering
python -B scripts/duplex/score_guidance.py "$suite"
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

For new trials, follow the [Linux setup](../README.md#reproduce) and [desktop instructions](../native/README.md#repeat-on-an-isolated-desktop). Start one blank GNOME Text Editor draft on a private accessibility bus, display and XDG runtime directory. The provider receives visible labels. Use disposable data. Each paid run reads a key from a terminal and writes a local trace containing prompts and transcripts. No approvals are sent. A review trigger supplies audio only.

```sh
export ORB_BENCH_DATA="${ORB_BENCH_DATA:-$PWD/.workspace/duplex}"
bash scripts/duplex/prepare-speech.sh
export ORB_SPEECH_WORKER="$ORB_BENCH_DATA/asrbench/build/speech"
export ORB_ASR_GGUF="$ORB_BENCH_DATA/asrbench/model.gguf"
export ORB_TEST_DISPLAY="$DISPLAY" ORB_LIVE=1 ORB_SPEECH=1
export ORB_NATIVE_SPEAKER=en
python scripts/duplex/measure_native.py "$suite/spoken.txt"
python scripts/duplex/measure_native.py "$suite/correction.txt"
python scripts/duplex/measure_native.py "$suite/review.txt"
export ORB_NATIVE_SPEAKER=zh
python scripts/duplex/measure_native.py "$suite/mandarin.txt"
python scripts/duplex/measure_native.py "$suite/ink.txt"
python scripts/duplex/measure_native.py "$suite/review-zh.txt"
```

The preparation script uses Git, a C++ compiler, CMake, Ninja, Python, curl and sha256sum. It builds for the current Linux CPU and checks the 0.6B file. For the larger worker point `ORB_ASR_GGUF` at the 1.7B file downloaded from the [catalog](../../../../apps/orbd/infrastructure/speechmodel/catalog.json) under `files.model.url`. Its SHA-256 is `5f219b78a1d9c3b9e97da27708b36f8a0bc1bfc1650b541c0a6dbaf87c9a62d0`. Leave the variable unset for the earlier streaming recognizer. A vertical bar places 640 ms of silence inside a clip. A line beginning with `on-review voice` sends a prepared utterance when review begins. The run fails if there is no review. The runner never grants an action.
