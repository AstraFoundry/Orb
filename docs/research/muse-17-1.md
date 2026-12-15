# Muse 17.1 for Mac and the first spoken turn

For the upstream mechanism, see [background work and return behavior](muse-background-work.md). That investigation covers inferred ideas, task runs, persisted briefings and the Mac open signal.

**Finding.** The supplied build contains an explicit call-opening greeting protocol. Muse can listen while connecting and ask the service to skip the greeting when the caller has already spoken. The package does not establish a return-after-idle policy or the source of a personalized opening. Those are separate questions from who speaks first.

## Evidence by claim

The locations below are zero-based **byte offsets** in `Contents/Resources/hatch/index.html`, except for the native addresses marked as file offsets. The short evidence labels refer to the inventory below. Observations describe code in this build. No session was started.

| Claim | Status | Evidence |
| --- | --- | --- |
| A call can open with assistant speech. | High confidence in the intended behavior | J/F, 7,891,120–7,891,495. The internal **Greeting delay (seconds)** setting says “If you start speaking first, the greeting is skipped.” Blank selects the server default and zero requests an immediate greeting. The runtime has a matching opt-out. |
| The client can yield to speech before connection. | High confidence in a conditional implementation | J/F, 826,810–838,208. An audio worklet buffers microphone input. The call hook combines buffered-track use, detected speech and voice introduction state to construct the opt-out. |
| The assistant knows the recent topic. | Plausible input, unverified use | J/F, 864,459, 868,355, 873,422 and 7,889,291–7,889,690. A call can carry a thread ID. **Recent turns to keep** controls conversation history on call start. The UI compares against 15 and uses 15 as its placeholder. The actual server setting and the greeting's use of history are unknown. |
| Muse reports on a goal or offers a next step. | Separate data structures observed | J, 24,963,367–24,964,527. Goal details expose updates, suggestions, associations and recent briefings. No data flow from those records to the opening was established. |
| Waiting a specific number of minutes triggers a report. | Unknown | The observed delay is relative to the start of a call. No elapsed-absence check was identified in the greeting hook or the inspected admission parameters. A remote rule remains possible. |
| Opening Quick Chat, switching apps or restoring a connection counts as a fresh call. | Unknown | N, native offsets `0x41712e0`, `0x41c0b20`, `0x4258ab0`. Opening Quick Chat and starting a call have separate shortcut descriptions. Quick Chat also has a call button. No equivalence of entry points is established. |
| Muse chooses a topic from the active window or screenshot, or prepares speech before activation. | Unknown | N includes foreground-app capabilities in other workflows. The inspected greeting parameters do not link them to the opener. The observed ring buffer holds **caller audio**. It provides no evidence of cached assistant speech, precomputed text or a ranking model. |

## Call path

1. **Capture early.** At 869,134 the call path requests the early microphone. The worklet in `EmbedWebVoiceCallRuntime-ztb7htX4.js` computes frame RMS, counts frames at or above 0.01 and emits a first speech event after 0.3 seconds of qualifying audio. A quiet run over 0.2 seconds resets the count. The ring has eight seconds of capacity. These constants describe this processor only. They give neither the greeting delay nor a guaranteed maximum startup time. The processor can be unavailable and the call can use an unbuffered track (835,460).
2. **Decide whether to suppress.** The first speech event initiates an asynchronous read of `user/voice.json`. The imported helper at 21,021,178–21,022,557 checks for a valid voice selection and treats an explicit `intro_completed: false` as incomplete. At 837,503 the hook returns `proactive_greeting_enabled: false` only if it is sending the buffer, has heard speech and has resolved the introduction check to true. In every other case the hook omits the field. Omission leaves the decision open. A pending read, a short utterance and fallback audio are useful edge cases to test.
3. **Send with call admission.** At 873,422 the hook contributes to the initial admission object. The first join merges that object and sends `voice.calls.join` (839,773–840,866). The audio-only helper at 19,518,341 retains the other fields. The same callback is passed at 865,053 to the call lifecycle helper at 23,605,249. Its alternative start branch spreads the result into `voice.start_call` at 23,612,650 when there is no bound admission receipt. These branches do not imply two start requests per call.
4. **Report later speech.** A gated path reports `voice.user_speech_started` on a non-final user transcript while connected (840,866, 866,384). A separate gated reporter sends `ended`, `resumed` or `cancelled` through `voice.calls.user_speech` during startup (19,504,520). These are possible coordination signals. Their downstream effect on an already playing greeting was not observed.
5. **Configure the opening.** The delay editor writes `greeting_delay_ms` in `user/voice_config.json`, deleting the property for blank input (7,890,720). The input parser rounds seconds to milliseconds (22,084,064). The settings wrapper checks `hatch_web:ecto1_is_employee`, and the two rows have an additional voice feature condition (7,901,894–7,903,382 and 17,947,554). The build does not establish general availability of these controls. The runtime hook and the settings UI have distinct gates.

The native executable also contains `RSProactiveVoicePrompt` and `READY_FOR_GREETING` strings (N, file offsets near `0x42c2544` and `0x43436cb`). A shared calling library could supply them. They are weaker evidence than the admission code and do not establish which native path ran, what prompt was sent or where content was generated.

## Reproducibility and limits

The supplied DMG contained `Muse Installer/Muse.app`. The binary plist reports `com.meta.endo`, short version `17.1`, build `1140073630`. The executable is universal x86_64 and arm64. The HTML digest matches the SHA-256 entry in the bundle's own `_CodeSignature/CodeResources`. This is an internal consistency check. Apple certificate trust and notarization were not verified.

| Artifact | SHA-256 |
| --- | --- |
| Muse-17.1.dmg, 114,108,929 bytes | `cd4cf31c2ec5f91d113e85fea2e4511d72a654dfc5f6921df44f6322db549770` |
| Contents/MacOS/Muse | `017cbe6e917b342d535ab5dbdaa6a9527097d7b6519d281ddcdd0d859ae2ccd6` |
| Contents/Resources/hatch/index.html | `6de01d4710a160e266373e6a21e84b53925c8781e3688880803296842f91df48` |

Used the [REA skill](https://github.com/morluto/rea/tree/c40ebb5785fe28941905ac9d14d6b84482a15c78/.agents/skills/reverse-engineer-anything) and `rea-agents@7.1.0` CLI on Linux. REA inspected the disk image, extracted app and executable. Its native Apple providers were unavailable here. Used 7-Zip for HFS+ extraction, Python plistlib for the plist and resource manifest, and offsets from native strings and manual static tracing for supplementary evidence. No Muse code, installer or embedded script was executed. No live service, account or server configuration was inspected.

| Label | REA operation and scope | Evidence ID |
| --- | --- | --- |
| D | inspect-artifact, DMG root only | `ev_c860c30e78fa5f1708746cf131ab5f2f72901900d0cb50a8ebe94de353f74066` |
| A | inspect-artifact, extracted app directory | `ev_ab364cf6596db716f22127784c35b46738f4d5037389a44615d27a5fb14028c2` |
| N | inspect-artifact, universal executable | `ev_63d569e7133dfe549dea5c1d3bae44fbeb1a53e37eee5b1651a642cf21bd590e` |
| J | analyze-javascript-application, three selected chunks | `ev_145a0320f77bc26c2a668e3c9d67a22098759bab72a7c881fd90007cd6f63417` |
| F | analyze-javascript-application, nine focused ranges | `ev_466e54d7a391ad406417a4260e23d7a76d0c6266415c49b723af29e071e55210` |

For J, split the HTML on the embedded `//# endo-chunk=endo-chunks/` headers. Take bytes following the header newline up to the next header. Select the runtime above, `HatchSettingsDialogContent.react-mvoR8DP_.js` and `goalsQueries-DTDXsbTn.js`. All three parsed, but REA hit a member-alias analysis limit in the runtime. For F, parse the following original byte ranges separately as JavaScript, with exclusive end offsets. All nine parsed with no skipped files. References between fragments require manual checking against imports and exports in the complete HTML, including `endo-initial-BR0_ans_.js`. Evidence IDs identify the local analysis runs. The byte offsets and file digests allow independent inspection.

```text
826810–879774        7888274–7891577      7901894–7903382
17947554–17947812    19504520–19506081    19518341–19518463
21021178–21022557    22083830–22084246    23605249–23613411
```

## What would settle the remaining questions

Run the [matched trials](muse-return-briefing.md#how-to-tell-what-muse-uses) on a signed-in Mac. Separate **any assistant-first audio** from **a factually correct personalized update**. Hold the call method fixed. Cross short and long absences with unchanged and newly completed work, then swap the most recently discussed goal and the visible app. Use distinct synthetic facts available only in the thread, task result or foreground document. A generic greeting cannot score as a correct update. Report both rates and first-audio latency by condition. External behavior alone cannot prove a particular model, cache or prompt.
