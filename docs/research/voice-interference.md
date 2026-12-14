# Voice interference and conversational relevance

Reviewed 2026-12-12. The local review covered 243 persisted turns across December 8–10 in Shanghai time, including 96 voice inputs, 3 typed inputs and 144 Orb entries. The daemon log ends before the final turn. No recordings, secrets or verbatim conversation are included.

## What the review establishes

| Observation | Likely user impact | Status |
| --- | --- | --- |
| 62 Orb entries were marked interrupted. | Playback can stop unexpectedly. The flag also covers explicit stops, supersession and playback failures. | Cause cannot be inferred from text. Added pre-onset filtering in the cascade. |
| 32 consecutive Orb entries in about 63 seconds cycled through four subjects. Two other runs repeated one topic eight times each. | The stage fills with unrelated updates. None of the 32 has confirmed audio. | Text-only receipt handling already exists. Desktop now skips historical completions on connection. |
| A question about interruption was followed by a model-inventory update. A voice query was followed by a layout status. | An announcement looks like the answer. Adjacency alone cannot identify which model request produced it. | Separate delivery from conversation memory. Pass the delivered summary once to the cascade and ask the announcer to identify the topic. |
| Sentence fragments, hesitation and code-switching broke requests into separate turns. Agent names and technical terms were sometimes garbled. | Premature clarification, guessed referents and inconsistent routing. | Extend pauses on clear continuation cues when a hypothesis exists. Recognition accuracy and fragmented history still need evaluation with labeled audio. |
| Replies sometimes guessed a user's mood, contradicted earlier capability claims or delegated a simple question about current voice behavior. | The user must correct Orb or repeat the task. | Open. Replay with a fixed model and known tool availability before attributing to prompts. |
| Some permission and failure messages switched language, omitted the affected task or left consent ambiguous. Rest acknowledgements sometimes doubled. | Users cannot tell which action is pending or whether rest took effect. | Open. Verify permission receipts, language and presence events independently. Never infer consent from a backchannel. |
| Some completion claims preceded user reports that a feature was still missing in the running build. ACP probes also failed intermittently. | A source change sounds deployed. Recovery messages can sound like new work. | Open. Distinguish code, test, installed build and active daemon status. Probe failure alone cannot explain a particular reply. |

This is a historical audit. The database does not contain synchronized microphone levels, provider events or a definitive reason for every interruption. The counts are not false-positive rates.

## Evidence and design

- [Personal VAD](https://research.google/pubs/personal-vad-speaker-conditioned-voice-activity-detection/) conditions detection on a target speaker. At review time Orb had no enrollment, so the cascade filter used a bounded relative level estimate. It cannot distinguish equally loud speakers. [ADR 032](../decisions/032-local-voice-protection.md) subsequently added optional local speaker verification with enrollment, deletion and re-recording.
- [Contextual Acoustic Barge-In Classification](https://www.isca-archive.org/interspeech_2022/bekal22_interspeech.html) treats interruption verification as a separate classification problem. Preserve Orb's provisional playback duck and lexical backchannel check after the acoustic filter. ASR can arrive after the 200 ms deadline, so sustained false detections can still interrupt.
- [Next-Turn](https://www.isca-archive.org/interspeech_2026/tsoi26_interspeech.html) studies predicting the next speech onset during pauses. Orb uses a small continuation heuristic within its existing 500/900 ms endpointer. These timings and level thresholds are engineering choices, not published accuracy claims.
- The local Grok Bot 1.7 JavaScript bundle separates live response ownership and owed delivery in VoiceCallResponseGate and staySilentPlan. Qwen Live Harness also tracks interruption by response ID. Orb keeps its own receipt and interruption machinery. A background result enters follow-up context after delivery, and a new desktop connection leaves earlier ordinary results for review in Feed. Scheduled wakeups and current audiences remain eligible.

## Evaluation

Run `cd apps/orbd && ORB_IT=1 go test ./infrastructure/hearing -run '^TestForegroundSayClips$' -count=1 -v` on a Mac with Silero and the Tingting and Samantha voices. This exercises onset only. In the local run, the attenuated English clip (gain 0.025) held raw Silero activity for 1080 ms without admitting a turn. All three normal-level clips opened turns. The voices were sequential and synthetic.

Before tuning for release, replay consented audio with quiet and normal owners, overlapping talkers, keyboard taps, fans, music, Bluetooth input and speaker echo. Include a quiet first utterance and a change of distance mid-call. Measure false cutoffs per playback hour, missed intentional interruptions, median and p95 time to duck and flush, premature endpoints, and unrelated announcements per question. Compare the same clips with and without the filter. Keep telemetry to aggregate counts and durations.
