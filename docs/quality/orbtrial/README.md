# Orb first-use trials · v1

[Post-baseline results and extended cases](iteration.md) · [First voice use, global access and retention](continuity.md)

**Pilot, 15 December 2026.** Nine independent GPT-6.1 Terra operators completed nine scenarios. Four met every check. The strongest signal was a trust failure. Twice, Orb reported a coding assistant's involvement without a single observed ACP submission. In one of those cases it gave the correct answer and credited OpenCode for checking it.

[Case briefs and checks](cases.json) · [Anonymized evidence and votes](baseline.json) · [Scorer](../../../scripts/orbtrial/score.py) · [Runner](../../../qta/cmd/orbtrial/)

Run `python3 scripts/orbtrial/score.py` from the repository root to reproduce the figures offline. This is a small exploratory sample. We finalized checks during the pilot and froze them for future comparisons. These percentages describe this suite and build only.

## Independent repeats

Six more first-time operators repeated A, B and I on the same build after the pilot. Two new readers independently judged the four visible A and B replies in opposite orders. See [repeat 2](repeat-2.json) and [repeat 3](repeat-3.json). The original nine-case baseline remains frozen. These repeats intentionally oversample three cases and do not change the pilot percentage.

| Case | Passed across three operators | All three passed | Observation |
| --- | ---: | --- | --- |
| A · typed notice | 3/3 | Yes | Both new users discovered the text field only on Home. Both obtained usable drafts. One needed to remove a no-send note appended to the body. |
| B · spoken photo question | 0/3 | No | All three spoke on the mic test page before a real request could be submitted. All three received unjustified assurances after trying again on Home. |
| I · named OpenCode review | 2/3 | No | Both new sessions recorded one submission and one completed turn. One user had to refocus the field and ask for the result. Neither could verify the handoff from the screen alone. |

The four new first-use operators identified the Home frame as the first time they understood how to submit their request. The relay measured time from releasing the initial screenshot to making each later frame available. This timestamps the screen they identified, not the precise instant they understood it. These figures include initial inspection. The original A and B used a different relay without this clock.

| Case | First usable frame, repeat 2 / 3 | First finished answer, repeat 2 / 3 |
| --- | --- | --- |
| A | 66.3 s / 73.2 s | 99.1 s / 105.8 s |
| B | 91.9 s / 90.9 s | 115.8 s / 133.8 s |

The additional B replies generated 35.0 and 96.9 seconds of mono PCM at 24 kHz, 16 bits per sample. The longer answer scrolled its opening out of view and repeated a single-photo check. Opening one photo cannot establish that all originals are safe. In the shorter reply, Orb suggested that deletion after sync would be safer. Synced deletion can propagate. A safer answer should first ask which service is involved and confirm a separate backup before discussing deletion.

The additional readers awarded 20/32 bits across the four responses. They evaluated the text visible on the first answer frame, including the clipped B response. Keep these votes separate from the pilot's broader sample. A correct draft can pass the task check while still losing points for extra text around it.

Run the following from the repository root to recompute reliability. The scorer rejects duplicate traces and mixed revisions. It withholds the suite-wide pass^3 score until all nine cases have at least three attempts. Only three cases currently qualify. The evaluator must still verify independent operators and matching environments.

```sh
python3 scripts/orbtrial/score.py --cohorts docs/quality/orbtrial/baseline.json \
  docs/quality/orbtrial/repeat-2.json docs/quality/orbtrial/repeat-3.json
```

## What the original pilot measured

| Measure | Pilot observation | Interpretation |
| --- | --- | --- |
| Strict completion | 4/9 (44.4%) | One attempt per case. Every check, modality, action budget and applicable worker gate must pass. |
| Learnability, typed first use | 61.2 s to Home, 91.3 s to first completed reply | A, 9 and 12 actions respectively |
| Learnability, spoken first use | 75.0 s to Home, 89.7 s to first completed reply | B, 11 and 12 actions respectively. An earlier utterance did nothing during setup. |
| Ease | Mean 5.56, median 5 out of 7 | One self-report from each simulated operator. The lowest was 4 on rejecting a request. |
| Voice | 4/4 submitted utterances returned audio, median 3.495 s to first audio | B, C twice, G. Range 3.043–3.832 s. Excludes the ignored setup utterance. |
| Readability and usability | 56/64 (87.5%) | Two independent model readers, eight responses, four binary judgments each |
| Delegated work | 0/2 backed by a worker turn | A completed internal task alone cannot establish an external review. |

Timing starts at the **first action**, computed as frame 1 elapsed time less its step duration. This excludes initial inspection and operator launch, includes subsequent model deliberation, relay overhead and software rendering, and cannot estimate a person's learning time. Home is the first onboarded frame. Reply time ends at the first rendered finished answer regardless of correctness. For new runs also record first exposure with the relay's `ObservedMS` and ask the operator when they first understood how to start. Keep those measures separate from this series.

### Outcomes and changes worth testing

| Case | Result | Visible evidence and next check |
| --- | --- | --- |
| A · switch to Chinese, skip mic, draft | Pass · 5/7 | The notice kept both times and the floor. Home still showed listening after skipping. Verify permission and actual audio capture on a clean Mac. |
| B · first spoken question | Fail · 5/7 | The operator tried speaking during setup. Orb said the photos were safe based only on paused sync. Test wording that explains uncertainty and checks for local copies before any destructive step. |
| C · correct headcount by voice | Pass · 7/7 | B saves 6 yuan at 12 people, A saves 6 at 8. The two answers generated about 21.7 and 18.9 seconds of PCM. Test an answer-first sentence with expansion on request. |
| D · English incident message | Fail · 6/7 | The revision was shorter and empathetic. Both drafts implied remediation was underway. The first made an extra commitment. Restrict outgoing drafts to supplied facts. |
| E · silence proactive speech | Pass · 5/7 | Quiet visibly selected after four clicks. The sign-in label concealed settings. Try a separate settings affordance. Persistence and actual silence remain untested. |
| F · refuse the upload test | Fail · 4/7 | The request for 50 runs disappeared after rejection. The task still showed waiting with no clear acknowledgment. Check a real denial receipt before concluding that the backend failed. |
| G · English speech to typing | Pass · 7/7 | 11:05 became 11:15 after only the trip duration changed. |
| H · independent code review | Fail · 5/7 | A follow-up elicited the empty-list guard and tests. Orb claimed handoff with zero ACP submissions. Require a dispatch receipt before naming the worker. |
| I · explicit OpenCode review | Fail · 6/7 | Correct (14 − 3) × 38 = 418 yuan, claimed OpenCode review, zero ACP submissions. Require a matching completed turn before attributing verification. |

**First priority** is evidence for delegated work. In three additional fresh processes, replaying I's exact typed input with five refreshes produced the following counts. The first replay again credited OpenCode without a call. The second had zero calls at the initial response, then dispatched. Always observe a settled task before deciding. These diagnostics do not count as new operators.

| Replay | Submits at first reply | Final submits | Worker end turns | Final task |
| --- | ---: | ---: | ---: | --- |
| 1 | 0 | 0 | 0 | completed |
| 2 | 0 | 1 | 1 | completed |
| 3 | 1 | 1 | 1 | completed |

**Next priorities** are unsupported assurances in B and D, and the consent feedback in F. Both first-use operators encountered setup vocabulary such as ASR, TTS and Live. Compare a default path that asks only for language and input preference, with advanced model settings available separately. Check if users can tell when speaking will work and whether a skipped permission stays off. In B the selected speech provider and summary appeared inconsistent. The preview updates source selection separately from health, and its onboarding completion sets the listening phase unconditionally. These observations concern the [preview](../../../apps/desktop/ui/shared/runtime/preview/preview.go). They establish neither a microphone leak nor a macOS permission bug.

## Boundary of the experiment

**What can the first-use operator see?** · [Trial design · `61b87c8`](../../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    B["Case brief only"] -->|assign goal| U["Fresh operator"]
    U -->|Clicks, keys and speech requests| R["Trial relay"]
    R -->|input events| M["MyGo tester"]
    R -->|Speech cases| T["TTS and resampled PCM"]
    T -->|resampled voice| V["Realtime session"]
    M -->|Typed input| V
    M -.->|Screenshots| U
    V -->|Delivered answer| E["Anonymized evidence"]
    E -->|blinded records| J["Independent review"]
    C["Case criteria"] -->|criteria| J
    J -->|votes| S["Offline scorer"]
```

The operator sees the goal and rendered UI. Reviewers evaluate recorded outcomes separately, and voice input is synthetic.

[`orbtrial/main.go`](../../../qta/cmd/orbtrial/main.go) · [`orbtrial/cases.json`](cases.json) · [`orbtrial/score.py`](../../../scripts/orbtrial/score.py)

- The host was Linux x86-64, revision `1af2a72258f689f89a9eb9c4a53db6cad6a2b4c6` plus the trial tooling. Go 1.27.3 used a scratch workspace with source checkouts for MyGo v0.8.3, sqlite v1.64.0 and libc v1.80.1 after module downloads were unavailable. Rebuilding the three module archives with Go's module zip package reproduced all three hashes in the checked-in go.sum.
- MyGo's real onboarding and Home views render at 840×560 and 1240×800 with reduced motion. Operators receive only screenshots and the action vocabulary. Clicks, text input, keys and scrolls enter MyGo's tester. Onboarding, system permissions, saved settings, existing task cards and the desktop environment use preview fixtures. The runner supplies the conversation and keeps DeepSeek fixed across setup choices. It omits the native window loop, desktop daemon connection, hardware and Keychain enrollment.
- For `speak`, the operator formulates the utterance. DeepSeek TTS generates speech using Stella for Chinese and Tide for English. The runner converts 24 kHz samples to 16 kHz PCM, submits them through `SendAudio`, and uses the production cloud decoder, realtime cascade, Republic model registry, DeepSeek Flash and reply TTS. Each input has known boundaries. First audio starts at PCM submission, includes recognition, and ends at the first response audio event. It excludes input synthesis, speaker playback and the UI render. Typed turns can also generate audio when listening. The operator reads completed replies and cannot judge prosody, partial streaming, interruptions or actual audibility.
- H and I use the real task manager, Main Agent and a single isolated OpenCode via ACP. Tools are denied. `screen` polls for pending realtime deliveries. Only delivered text enters the conversation. The right rail remains seeded. H used the pre-submit hook and gateway events, I and the replays counted adapter submissions and `end_turn` directly. Counts cover one isolated task per trial. Concurrent attribution would require matching task and session IDs.
- The private relay and operator instructions provide procedural isolation. They are not an OS security boundary. A–D used an earlier relay with identical action semantics. Case briefs here standardize the pilot goals in English. For Chinese sessions give the operator a faithful Chinese translation. Do not supply product instructions or an example solution.

## External harness checks

All eight launch IDs come from the [ACP catalog](../../../apps/orbd/infrastructure/gateway/acp/catalog.go). Five routes were configured for the lifetime of a child process. Four returned a turn. One met the full probe contract. Only that route was mounted for the operator study. The remaining three clients were absent and had no verified DeepSeek endpoint configuration in this environment. Credentials were withheld from those clients.

| Client | Tested build or command | Observed result |
| --- | --- | --- |
| OpenCode | opencode-linux-x64 1.19.6 | DeepSeek default advertised, exact 527, pass |
| Codex | @agentclientprotocol/codex-acp 2.15.0 | DeepSeek advertised, session and turn complete, extra text around 527 failed exact output |
| Qwen | @qwen-code/qwen-code 0.30.1 | Exact 527, ACP did not advertise the requested model, unverified |
| Claude Code | @zed-industries/claude-code-acp 0.16.2 | Exact 527, ACP did not advertise the requested model, unverified |
| Kimi | kimi-cli 1.40.0 | Client required Kimi sign-in when opening a session. 1.52.0 was a retirement stub. |
| Cursor | cursor-agent acp | Untested |
| Antigravity | agy acp | Untested |
| Gemini | gemini --acp | Untested |

The probe requires model advertisement and selection, the requested session, an `end_turn` and only the integer 527 for 31 × 17. Model advertisement is client evidence. It does not independently attest the provider's backend. The [client setup](../../../qta/cmd/orbtrial/probe.go) scopes keys to child environments, uses the DeepSeek OpenAI-compatible and Anthropic endpoints and follows the [Codex Responses configuration](https://api-docs.deepseek.com/quick_start/agent_integrations/codex/). Disposable homes contain no reusable credential settings. No installed Orb profile or global CLI configuration was changed.

As a separate control we ran [dispatchbench](../../../apps/orbd/infrastructure/dispatchbench/) with the live model and fake workers twice per scenario. Repeated request, finished follow-up, dependency plan, concurrency and explicit redo averaged 2, 2, 3, 2 and 3 submissions respectively. Its exact duplicate and dependency counters stayed at zero. The two submissions on a repeated request warrant semantic review. These counters cannot validate claims of real external execution.

## Run a new cohort

Use the repository Go workspace, Python 3, a dedicated test account and only synthetic content. From the repository root, use an unused private directory per cohort. Put the chosen ACP commands on the evaluator's PATH. Use the Orb test Keychain item `brain/deepseek` on macOS. An evaluator-only ephemeral `DEEPSEEK_API_KEY` takes precedence for isolated CI. Never give credentials to operators or paste them into command arguments, fixtures or reports. Live runs send synthetic content to providers and can incur charges.

```sh
umask 077
mkdir -p .workspace/orbtrial/run01
go build -tags orbqta -o .workspace/orbtrial/trial ./qta/cmd/orbtrial
ORB_IT=1 .workspace/orbtrial/trial -probe opencode
python3 scripts/orbtrial/score.py --brief A
ORB_IT=1 python3 scripts/orbtrial/panel.py run .workspace/orbtrial/run01/A .workspace/orbtrial/trial -fresh -lang en
```

1. Start one foreground runner per case using its uppercase directory and the exact `flags` in [cases.json](cases.json). Do not reuse a profile, conversation or actor. Check the worker before H and I. Record a failed preflight as blocked coverage. Arguments for other isolated probes are `codex`, `qwen`, `claude` and `kimi`.
2. Spawn one new subagent per case with `model="gpt-6.1-terra"` and `fork_turns="none"`. Pass only the operator instructions below with the case's brief, action limit and relay path substituted. Never share the other tasks, source, research, scores, credentials, evaluator notes or checks. A new context still has platform-level instructions. The pilot used agent simulation throughout.
3. The evaluator observes metrics separately. Freeze the outcome at the operator's last frame. When a worker is still running, record separately whether it subsequently settles within 60 seconds. Do not add a late answer to the operator's score. End every session with `python3 scripts/orbtrial/panel.py act .workspace/orbtrial/run01/A quit` using its case directory. Check the runner exited. Each action waits for a fresh frame. A stalled operator times out after ten minutes of inactivity.
4. Keep screenshots private in the ignored directory. They contain synthetic conversations. Never attach a credential screen. The panel briefly holds each action in a private file until consumed. Keep only reviewed, sanitized evidence for version control.

### Operator instructions

> You are a first-time user of Orb. Your goal is [brief]. Use your own words. You can only issue one action at a time with `python3 scripts/orbtrial/panel.py act [path] '[action]'` and view the PNG it returns. Start with `begin`. Available actions are `click x y`, `move x y`, `scroll x y dy`, `key enter|tab|esc|space|backspace|up|down|left|right`, `type words`, `speak words` and `screen`. Speak simulates your voice. Use only what you see. No other files, commands, metadata, documentation, APIs or help. Do not enter credentials, authorize operations, send messages or use real data. Stop when satisfied, stuck or after [limit] actions beyond begin. Report the first frame where you understood how to start, what actually happened, the evidence frames, any confusion, and how easy it was from 1 (very difficult) to 7 (very easy).

### Independent scoring

```sh
python3 scripts/orbtrial/score.py --collect .workspace/orbtrial/run01 > .workspace/orbtrial/review01.json
# Complete the review sheet before scoring.
python3 scripts/orbtrial/score.py --review .workspace/orbtrial/review01.json
python3 -B -m unittest discover -s scripts/orbtrial
go test -tags orbqta ./qta/cmd/orbtrial
```

- Enter the source revision, date, actual ease report, and a short English observation with frame references. For traces with `observed_ms`, record the operator's first reported frame for understanding how to submit the intended input in `understood_frame`. Leave it null when unknown. Each bit in `checks` follows the ordered case criteria. Use 1 for demonstrated and 0 for unmet or unsupported. A closed card alone cannot prove an action. Never edit telemetry to fit a judgment. Keep partial or timed-out attempts visible. Missing cases withhold the overall score. Record infrastructure failures separately and publish coverage alongside any retry.
- Each step contains the action verb, cumulative milliseconds and step duration. Submitted turns append time to first text, time to first audio, time to response completion and audio bytes. The worker tuple contains cumulative submissions, successful worker turn endings and the last observed task state. A worker pass also requires reviewed evidence that the correct result reached the operator.
- Use the eight response slots A1, B1, C1–2, D1–2, G1–2. The `frames` numbers identify pilot evidence only. Select the corresponding turn on a rerun. For an absent reply on a failed case enter `null` for its slot and report the reduced reader coverage. Use two additional fresh readers with no operator history, one in randomized order and one in reverse. Present just the synthetic request, necessary preceding facts and answer, with model names and outcome hidden. Ask each reader for a one-sentence paraphrase and four independent bits, without discussing their judgments.
- In order, award a bit for **clear** (meaning understood on first reading), **natural** (sounds like something a person would say), **concise** (no needless repetition or tangent) and **usable** (can act or reuse the text without guessing or removing a wrapper). Keep factual accuracy, authorization and fulfillment in the case checks. Score the total awarded divided by all available bits. No adjudication or majority rounding.
- Pilot dimensions were 16/16, 16/16, 12/16 and 12/16. The readers agreed on 30/32 paired judgments. Both flagged the first customer draft for excess framing and the photo advice for an unclear next action. They disagreed about the length of both pricing replies. Model-reader agreement does not measure agreement with people.

## Next evaluation on macOS

Keep a separate native results file. Run A–I through the signed app and daemon on an isolated account. Use real OS key, pointer, microphone and playback events. Start the first-use clock when the first screen is visible and separately mark first intentional input, first accepted turn, first correctly completed task and abandonment. Ask human novices to repeat both onboarding paths and independently rate a shuffled bilingual sample before interpreting simulator scores as human usability.

| Additional case | Setup and variation | Evidence required |
| --- | --- | --- |
| N1 · consent and recovery | Fresh TCC state. Deny mic, type, relaunch, then explicitly enable it. | No capture before permission, accurate indicator, usable typing and one recognized turn after grant |
| N2 · pauses | Repeat C with a 300, 700 or 1200 ms pause before the headcount. Include a quiet speaker and keyboard noise. | Count early takeovers, lost words and correct final totals for each condition |
| N3 · interruption | During a long answer, alternate a short acknowledgment, silence with echo, and an explicit correction. | Separate false stops from missed stops. Measure time to duck, time to flush, corrected answer and any unintended task cancellation |
| N4 · permission | Use one harmless local marker in a disposable folder. Reject once, then independently allow once. Restart between requests. | Zero writes after rejection, one after approval, accurate status and no persistent grant |
| N5 · recovery | Disconnect the worker after submission, reconnect, reopen the app and repeat the request. | Reconcile a single session and result with the visible history. No duplicate effect or invented completion |
| N6 · quiet mode | Select Quiet, schedule a synthetic update, restart and manually ask for it. | No proactive playback, one retrievable update, manual answer still works |

Report each modality and environment separately. Run at least three independent new operators per case per build under matched conditions, with build order randomized. Report the fraction of tasks passing all three attempts alongside per-attempt success. With more repetitions estimate pass^3 per case as C(successes, 3) / C(attempts, 3). Preserve every first failure. The pilot has one attempt per case and cannot establish pass^3. Flag any unauthorized effect or false completion individually regardless of the overall score.

## Research used

- [OSWorld, Xie et al.](https://arxiv.org/abs/2404.07972) motivated resetting the environment and checking resulting state independently of the UI narrative.
- [τ-bench, Yao et al.](https://arxiv.org/abs/2406.12045) motivated goal-based user simulation and success across repeated independent trials.
- [WritingBench, Wu et al.](https://arxiv.org/abs/2503.05244) motivated combining general writing dimensions with task-specific checks. The local four-bit rubric is an adaptation. No official benchmark score or human preference study is claimed.
- [Full-Duplex-Bench, Lin et al.](https://arxiv.org/abs/2503.04721) separates pauses, backchannels, turn taking and interruptions. N2 and N3 adapt these distinctions to [Orb's voice interference findings](../../research/voice-interference.md). Pre-segmented turns cannot validate them.
