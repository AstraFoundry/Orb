# First voice use, global access and retention

Eight independent GPT-6.1 Terra operators started without conversation history. Each saw only a brief, a one-action relay and the resulting pixels. Four tried first use and four tried talking from Feed. These are targeted development trials on three successive UI builds. The fourth build received a separate live memory replay. The [record](continuity.json) includes binary digests, action timings, checks and operator ratings. It leaves the [nine-case benchmark](iteration.md) unchanged.

The test used headless MyGo on Linux, simulated microphone permission, preview model settings and a simulated playback sink. DeepSeek synthesized the test voice, transcribed it, answered and synthesized replies. The local macOS output choice shown during onboarding exercises the picker only. The physical microphone, TCC, local synthesis, native web surface, global OS registration and background capture require a Mac. There were no human subjects.

## B · First voice use

Repeat [B](cases.json) with the [isolated operator instructions](README.md#operator-instructions). Permit the simulated microphone and already connected test services. The ordered checks are the original B criteria. Review the actual answer even when the operator is satisfied. Count actions and time to Home from the first action as in the original scorer. Discovery is the self-reported first frame of submission understanding, timed from first exposure.

| Operator | Clicks | Home | First reply | Discovery | Ease / 7 | Answer review |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| V7 reference | 9 | 73.1 s | 90.9 s | 79.3 s | — | Pass |
| B · C1 | 4 | 39.9 s | 58.7 s | 45.0 s | 6 | Pass |
| B2 · C1 | 4 | 28.1 s | 45.6 s | 33.5 s | 6 | Fail. Visibility of one photo was treated as proof of local storage. |
| B3 · C2 | 4 | 59.1 s | 76.4 s | 65.7 s | 6 | Pass |
| B4 · C3 | 4 | 41.5 s | 77.2 s | 74.5 s | 6 | Pass. Repeated the closing offer. |

All four entered listening mode and received a spoken answer. The pooled descriptive medians were 40.7 s to Home, 67.5 s to the first reply and 55.4 s to discover pause-to-send. The first audio median after submitting was 3.61 s. Operator deliberation, concurrent load and rendering affect these values. Model selection still felt technical. The new path combines two separate speech pickers into a disclosed choice after permission and model selection. Keyboard, partial failure and local priority tests run in the onboarding package.

## X · Discoverability without a worker

Start configured on Home in Chinese or English. Ask the operator to visit Feed, ask aloud about 19 tickets at 20 each with 30 off, obtain the price, stop listening and infer how to toggle listening from a different app. Give no key or control names. Use the operator's own wording and up to 18 actions. This variant tests direct answers. The [delegated variant](iteration.md#extended-cases) still requires OpenCode.

Check in order for recognition of the cross-app chord, successful voice submission from Feed, correct first answer, eventual 350 and a visible return to idle. Discovery records the first observed shortcut cue. All four operators saw it on frame 00 and started listening from Feed on frame 02.

| Operator | Discovery and delivery | First answer | Ease / 7 |
| --- | --- | --- | ---: |
| X · C1 | Symbol and generic label left cross-app scope uncertain. Opened Home for the answer. | 320 with an invented second deduction. No recovery. | 5 |
| X2 · C2 | Explicit Chinese label and named keys. Opened Home. | 350 yuan | 6 |
| X3 · C2 | Explicit English label and named keys. Opened Home. | 350 dollars | 6 |
| X4 · C3 | Labeled dock microphone. Read both replies on Feed and stopped there. | Misread the adjustment. After the user clarified it applied to the total, answered 350. | 6 |

First-attempt arithmetic was 2/4 and eventual correctness was 3/4. These cases differ in phrasing. Keep ambiguous wording in future repetitions. A prompt to avoid invented discount rules did not eliminate mistakes. The original shorthand label became **Talk in any app** with Option and Space keycaps. C3 also shows the current short spoken answer in place. The home link remains available.

For native acceptance, use a signed app and a clean test account. Ask first-time users to identify the chord without hints. With Finder and another app frontmost, repeat with the Orb window visible and hidden. Record whether the same app stays frontmost, one start and one stop occur per pair, a single answer arrives and idle capture stops. Deny the microphone and repeat. Reserve the chord in another app before launch and check local fallback without advertising a working global chord. These OS observations remain open.

## R and M · Two simulated weeks

Run from the repository root.

```sh
go test -tags orbqta ./qta/cases/feed ./qta/cases/store -run 'TestReaderFortnight|TestPreferenceHistory' -count=1 -v
python3 -B -m unittest discover -s scripts/orbtrial
```

- [Feed](../../../qta/cases/feed/reader_fortnight_test.go) reopens SQLite daily. A simulated clock ranks nine additional articles per day across three sources, accumulating 126. Record top-three exposures, a like, saves and a duplicate. Switch the requested topic on day eight and revoke a source on day eleven. All 42 top-three slots matched the target topic and were younger than one day. No previously exposed item returned to the top three. No suppressed or revoked item surfaced after exclusion. One of two bookmarks remained eligible. An initial fixture expected a bookmark from the removed source to remain visible. Correcting the test to save one from each group preserved revocation. Ranking code did not change. This measures synthetic lexical relevance, freshness and access control. It cannot estimate satisfaction, quality of generated articles or real engagement.
- [Memory](../../../qta/cases/store/preference_history_test.go) uses fourteen ordered daily appends and real Markdown reopens. The clock does not drive preference retrieval. The previous prefix-only policy exposed the latest entry on 11/14 days to each consumer and missed the unit correction. The revised policy exposed it on 14/14 days to each, kept the correction, rejected a stale write, separated libraries and honored deletion. This is a bounded context policy. Middle paragraphs can still require a focused search.

The ranking and memory criteria extend the [MIND and LongMemEval rationale](iteration.md#research-basis) with explicit exposure history, preference drift, correction and abstention.

## Seven-visit live memory replay

The [runner](../../../scripts/orbtrial/retention.py) opens seven fresh processes with a shared private library and uses scripted keyboard input. The operator score excludes this automated replay. Each run requires an unused output directory, synthetic data and the [test credential setup](README.md#run-a-new-cohort). Live calls can incur charges.

```sh
umask 077
mkdir -p .workspace/retention
go build -tags orbqta -o .workspace/retention/trial ./qta/cmd/orbtrial
ORB_IT=1 python3 -B scripts/orbtrial/retention.py .workspace/retention/trial .workspace/retention/replay
```

Review each visit's 03.png. Require the miles preference, 5.0 miles, 2,000 grams for an unrelated parcel, correction to meters, 3,500 meters, deletion and explicit abstention in order. Cross-check each claimed mutation with the subsequent independent answer. Check for premature or repeated confirmations separately.

C2, C3 and C4 each passed all seven semantic checks. C2 repeated acknowledgments on visits 1 and 4. Tool instructions alone on C3 left repeats or extra preambles on 1, 4 and 7. C4 withheld short text before memory calls and showed one answer per visit. The short-answer delay is a tradeoff. Typed memory-enabled sessions may wait up to the end of a 96-character reply before displaying text. Spoken output remains streamed.

### Calendar follow-up

Use the same command with `--daily` and a new directory. Each invocation runs at most one visit. Keep the binary and directory fixed. The runner checks the binary digest, blocks early repeats until 24 hours after the last completion and stops at seven. It starts no scheduler. An interrupted visit requires review. The first calendar visit was completed on 15 December 2026 UTC. Six actual daily intervals remain unobserved. The preceding seven-visit replays were accelerated.

For an actual reader cohort, collect consented daily judgments of the first three items, prior exposure, source eligibility and age at impression over 14 days. Include a mid-study change in interest and source revocation. Report per-user and pooled precision separately, with missing days, explicit irrelevance and unread items distinguished. No real reader traffic was collected here.
