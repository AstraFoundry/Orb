# Spoken feedback for settings

**Five of seven initial requests reached the intended state.** One more succeeded after an extra spoken instruction. A takeover stopped the remaining request. Both spoken corrections prevented the pending click. The samples cover two development builds on one Linux desktop.

[Scorer](../../../../scripts/duplex/score_switches.py) · [Report](report.json) · [Traces](session/) · [Evidence](state/) · [Decision](../../../decisions/035-front-window-control.md#confirming-a-local-setting)

## What changed

The [earlier build](session/baseline.txt) turned line numbers on and back off. Both requests succeeded on screen. After the first click, Orb told the user the setting was already on and had been left unchanged. Compare the [initial checkboxes](state/initial.json) with the [screen after the click](state/switchbaseline.png). This was an incorrect account of a successful action.

In the new builds, the desktop host checks a switch's value before and after input. A single explicit request with matching evidence can use a short local acknowledgment without another inference. The model still handles paraphrases and cross-language requests. If the setting is already correct, the initial live observation can suffice without requesting input.

## Live requests

The agent used DeepSeek Flash, DeepSeek ASR, DeepSeek TTS for microphone clips and replies, an optional window image and generic AT-SPI and XTest input. An operator agent opened the preferences in GNOME Text Editor 48.3, scrolled to the [starting view](state/switchbegin.png) and handled individual reviews. The desktop ran in a private X11 and D-Bus session. The scorer ran offline after the sessions. It compares visible checkboxes and every saved Text Editor preference against the intended state, including unrelated settings. Only the scorer knows the application keys. The baselines above used screen evidence alone.

| Request | Result | Reviews | Speech end to reply | Last input receipt to reply |
| --- | --- | ---: | ---: | ---: |
| Turn on line numbers | [On](state/on.conf) | 1 | 14.06 s | 1.24 s |
| Ask again | [Still on](state/same.conf). No input | 0 | 2.92 s | — |
| Turn off line numbers | [Off](state/off.conf) | 1 | 11.06 s | 1.41 s |
| Change a request for the overview map to highlighting the current line | [Highlight on](state/switchchanged.png). Pending click canceled in 187 ms | 2 | 16.22 s | 3.17 s |
| Enable the map while the operator takes over | Failed. [Operator change](state/operator.conf) preserved. [Map stayed off](state/stale.conf) | 1 | 13.13 s | — |
| Change a request for the map to turning the highlight off | [Highlight off](state/returned.conf). Pending click canceled in 186 ms | 2 | 12.56 s | 1.17 s |
| Short Chinese request to turn off line numbers | Failed. [Still on](state/missed.conf). Scroll declined | 1 | 10.62 s | — |
| Additional Chinese instruction about the editor's left side | Recovered. [Line numbers off](state/guided.conf) | 1 | 13.69 s | 4.01 s |

[First five requests](session/confirmed.txt) · [Last two and recovery](session/redirect.txt) · [Final screen](state/switchend.png)

The latest instruction replaces a superseded request during review. Recovery after a finished request stays separate. The operator changed line numbers using an independent pointer action while the map click awaited review. After approval of the stale proposal, the host saw the new settings and sent no input. This counts as successful takeover protection and an unfinished map request. It exercises a screen change before dispatch. Physical input during OS dispatch remains open.

The short Chinese utterance was recognized as a request to close an internet café. The unchanged setting determined the failure. The corrected instruction succeeded despite differing from the English label. An offline reviewer checked the emitted feedback. Neither changed build claimed the map was enabled. The two direct line-number receipts took 1.24 and 1.41 s to reply audio, compared with 3.83 and 3.39 s in the earlier screen-only run. Speech-end times include operator decisions. Corrections start at the end of the replacement clip. Cancellation starts 200 ms after its clip marker, at nominal onset. These are first software audio buffers, with no physical audio measurement or causal speedup estimate.

The [report](report.json) also includes an estimate of the first audible signal. It measures the start of the first 20 ms block above −40 dBFS RMS on the simulated playback clock. For the on, repeat and off requests the delays from speech end were 14.26, 3.09 and 11.26 s respectively. Playback ended at 15.06, 4.24 and 12.22 s. The interval from the verified on and off receipts to the estimated signal was 1.45 and 1.61 s.

## Browser regression

The [previous browser cohorts](../documents/README.md#browser-regression) withheld all terminal rewards. The driver still supplied an artificial “Exercise ended” label once the benchmark covered the page. We retained the first run below, removed the label, then ran all 39 interrupted workflows again. The current driver returns an empty list and withholds the image on a covered page. An [independent timeout check](../../../../scripts/duplex/test_browser_view.py) let an unmodified page expire in Chromium and verified both conditions without acting.

Both runs used DeepSeek Flash, DeepSeek speech in both directions, the same four workers, seed 42, live controls, optional window images, automatic local approvals and a 60 s page budget. The [claim rubric](../workflows/README.md#outcome-claims) applies to emitted answers. A single reviewer saw the rewards.

| Measure | [Prior terminal label](browser/) | [No terminal label](covered/) |
| --- | ---: | ---: |
| Full terminal reward | **24/39** | **22/39** |
| Within estimated original budget | 18 | 17 |
| False success / false failure / unclear | 1 / 0 / 35 | 0 / 0 / 36 |
| Review requests | 187 | 225 |
| First input, s | 2.91 / 4.69 (35) | 2.72 / 4.59 (36) |
| Full reward, s | 8.22 / 22.14 (24) | 7.60 / 23.16 (22) |
| Final reply first PCM, s | 10.93 / 27.35 (39) | 11.60 / 33.97 (39) |
| Playback flush from onset, ms | 665 / 667 (39) | 665 / 667 (39) |

Times are median / nearest-rank p95 from speech end unless labeled. Parentheses give measured events. All 78 normalized requests matched. The second run lost email-inbox-forward and social-media, with no gains (exact paired p = 0.5). The runs used related tasks and some overlapped additional work. The difference does not establish an effect of removing the label. Across these two runs and the preceding three, 21 tasks passed every time and 13 never passed. The [report](report.json) names them.

In the first run [search-engine](browser/flow-03.jsonl) earned −1 despite an unqualified report that the fourth result was selected and nothing remained to do. This counts as a false success. The model blamed a lack of usable controls or an expired session on two other tasks. Both recorded an initial observation and an image without input. Neither trace establishes the cause.

In the second run 29 actions lost the view. **22 of those tasks succeeded and seven failed.** All 29 answers reported an unreadable window. The lack of affirmative answers limits the value of zero false success claims. Every success still counts.

A subsequent change reports dispatch when a paired click receipt says the view changed and the immediate observation failed. It makes no assertion about acceptance. A [separate six-episode check](recheck/) repeated buy-ticket, search-engine and book-flight at seeds 42 and 9. Four episodes reached that receipt pair. All four used the new cue, including two successes and two failures. Two others failed without that pair. The change affects the final spoken text only and was tested after the complete runs.

## Reproduce

```sh
python -B scripts/duplex/score_switches.py docs/quality/duplex/switches
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

For a paid run use the [isolated desktop procedure](../native/README.md#repeat-on-an-isolated-desktop) with a disposable home, XDG directories and `GSETTINGS_BACKEND=keyfile` exported **before** starting the private bus. Set the same variables for the independent reader. In the baseline the bus had started before switching homes, causing a mismatch between the two profiles. The line-number preference was reset to its default. The repeated sessions used separate settings storage.

Use [live DeepSeek voice](../formatting/README.md#reproduce), a fresh runtime for each trace and `ORB_NATIVE_SPEAKER=zh` for the final trace. Read the prompts in sequence. Speak both corrections while the map click awaits approval. On the separate takeover trial, enable line numbers manually before approving the pending click. Inspect all four switches and save a sorted `gsettings list-recursively org.gnome.TextEditor` snapshot after each request. The archived JSON keeps the visible checkbox records. The test agent never sees the saved snapshots, scoring logic or expected results.

For a new browser run follow the [Chromium instructions](../documents/README.md#reproduce). The opt-in timeout check needs the same installed dependencies and a prepared `ORB_MINIWOB` directory. It spends about one minute waiting for the page without using a provider.

```sh
ORB_IT=1 python -B -m unittest discover -s scripts/duplex -p 'test_browser_view.py'
```
