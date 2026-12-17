# Skydive on Mac

[Research, implementation and validation of speech steering](skydive-steering.md) · [Drawing and live vision proposal](skydive-visuals.md) · [Freehand commands and live interruption](skydive-ink-live.md)

## What ships

On 2026-12-16 the [production feed](https://persistent.oaistatic.com/codex-app-prod/appcast.xml) listed [26.1212.41730 for Apple silicon](https://persistent.oaistatic.com/codex-app-prod/ChatGPT-darwin-arm64-26.1212.41730.zip), build 42668. The archive contained 718,810,696 bytes. Its Sparkle Ed25519 signature verified with the public key from the previously checked build 41890. This checks update continuity. Apple code signing and notarization still require a Mac.

[REA results and verification data](skydive-42668.json) show the same Skydive helper version, Mach-O digest and 77,468 function starts. All 45 non-directory entries under `Skydive.app/` matched by relative path and SHA-256 of decompressed bytes. The main app changed. This check makes no claim about changed code outside the helper, runtime configuration or the service.

### Reference build

On 2026-12-15 the [production feed](https://persistent.oaistatic.com/codex-app-prod/appcast.xml) listed **26.1212.32238**, build 41890, for Apple silicon. The [rolling installer](https://persistent.oaistatic.com/codex-app-prod/ChatGPT.dmg) responded to a range request. The artifact analyzed was the [pinned ZIP](https://persistent.oaistatic.com/codex-app-prod/ChatGPT-darwin-arm64-26.1212.32238.zip), 718,810,635 bytes. Its SHA-256 matched the [Homebrew cask](https://formulae.brew.sh/api/cask/chatgpt.json) at inspection time.

```text
54780ce75b1cd2ed86891b67bcb59ca0351122580beea4dc45ab193c3c5fd6c8
```

The main feed specifies macOS 13. The helper at `ChatGPT.app/Contents/Resources/Skydive.app` declares **macOS 26**, identifier `com.openai.sky.dive`, version `26.1214.1002552`. [OpenAI Help](https://help.openai.com/articles/20001745) confirms the higher requirement and describes account and region eligibility.

## Static evidence

Used the [REA workflow](https://github.com/morluto/rea/tree/0e72df2d9c04589f69613728b2415a0b68858022) with REA 7.1.0 on Linux. The application was never launched. Apple signing and notarization remain unchecked.

| Inspection | Finding |
| --- | --- |
| `inspect-artifact` | 12,314 ZIP entries, including a separate native helper. |
| `inspect-macho-function-starts` | 18,304,080-byte arm64 executable with 77,468 function starts. SHA-256 `1d88c39b3933e46e785f795099e91bcd0ac0dd39a18489d3a60d681844266493`. |
| `analyze-javascript-application` | Selected the ASAR manifest and early bootstrap. Found startup and local settings coordination. Structural scan only, 583 files outside that selection. Seven unpacked digest inconsistencies were recorded and remain unexplained. |
| Plist and printable strings | `SkyPermissions.PermissionGuidePanel`, `MicrophoneCapture`, `DesktopControl.LocalCommandExecutor`, `DesktopDrawingOverlay`, `ClickPacing` and `UserInputInterruption` are consistent with a native control loop. First-frame and first-action milestone names suggest separate latency measurements. |

The Linux run used plistlib and string extraction for the final row. Symbol names alone cannot establish server behavior, invocation order or safety guarantees.

A second [REA run](skydive-rea.json) reproduced the function count and digest under evidence ID `ev_b89be0c0c01d1e6cd3255113de0b82de91bb3c3dbe3717d885659ac63830abf2`. Linux reported no provider for native dispatch metadata. Swift demangling was unavailable. Printable names including `InkPacing`, `LocalAnnotationBoard`, `CursorSpeed` and `annotations.clear` motivated separate checks for ink, speed and clearing. These are observations about the shipped artifact. We did not recover the inference service, proprietary prompts or exact decision rules.

## Behavior and Orb coverage

[Meet Skydive](https://openai.com/index/meet-skydive/) describes a model receiving desktop video and audio during actions. Its 17× and 26× reaction-time comparisons and roughly two versus eleven minutes on OSWorld 2.1 are OpenAI measurements. Orb has no corresponding benchmark. The separate [continuous voice](https://openai.com/index/continuous-voice-interaction-with-gpt-live/) and [WebRTC](https://openai.com/index/delivering-low-latency-voice-ai-at-scale/) engineering articles explain why slow work must leave the media path responsive. They do not establish the helper's exact transport.

| Interaction | Orb implementation | Limit |
| --- | --- | --- |
| Ask by voice or keyboard, redirect mid-task | The runtime cancels obsolete reviews while the local cascade listens. Typed and spoken redirects ran in Linux apps. | No verified action on an unfinished utterance. The audio probes use synthesized speech. |
| Observe changes | Fresh Accessibility checks, optional local polling every 500 ms, up to 64 returned items with a search across up to 192. Optional main-screen frames for image-capable live voice. With sharing enabled, [DeepSeek Flash](../quality/duplex/vision/README.md) can inspect a foreground JPEG alongside an observation. | The continuous path sends at most one changed image per second. The DeepSeek cascade requests individual views during a turn. Neither was compared with native desktop video on Mac. |
| Show me, then do it | Highlight, circle, arrow, styled note, clear, click, double-click, secondary click, drag, scroll, named keys and short edits. Local window PNG or silent three-second recording after review. | Window-relative ink still needs a current picture. Physical input remains restricted to reviewed targets. |
| Sketch across apps | A [primary display canvas](../decisions/037-display-ink.md) persists across changes of the foreground application. The macOS compositor test checks ink outside two fixture windows. | The host picks the primary display. The drawing has no input authority. |
| Take over | Stop, double Escape, Option Shift Space, review before input and three action delays. Scrolling alone has an optional approval exemption. | No automatic pointer resumption. The independent microphone must be muted separately. |
| Customize | Compact panel, focused-panel Command D, local action pacing and existing provider settings. | No configurable launch hotkey, independent Skydive model-speed tiers, subscription meter or equivalent continuous multimodal backend. |

[Real desktop runs and remaining gaps](../quality/duplex/native/README.md) cover the Help examples and selected sequences from the videos, including misrecognitions, retries and independent checks of the saved files.

In [six later Impress tasks](../quality/duplex/choices/README.md) four files matched the requested state. Both spoken changes interrupted the pending menu click, but one save shortcut missed the document. A panel showing the change was insufficient evidence of a saved result.

### Orb panel

![Idle control panel](../images/control-idle.png)

![Review a click in Mail](../images/control-review.png)

These are native MyGo test renders in Simplified Chinese, dark appearance.

## Earlier isolated regression trials

Three zero-context GPT-6.1-terra participants supplied user requests. Their turns were relayed to DeepSeek Flash through Orb's text cascade with synthetic controls and scripted local decisions. No mail was sent.

- Draft mail, change one date, decline sending, stop. Early runs exposed a copied-token error and lost surrounding text. The daemon now owns the token. Replacement requires a single matching span and verifies the entire new value. Repeat trials retained the rest of the message, ignored an instruction embedded in a label and respected refusal.
- Teach a slide edit, change chart type and legend, then reverse direction. The teaching turn highlighted the control. Later turns changed pie to bar and then line, with the legend moved to the right and then below.

A separate integration test reproduces “Click Send” followed by “Only show me where Send is.” It exercises Orb’s voice cascade, tool dispatch and desktop session with scripted recognition, model, audio and window. With playback silent, an unscoped cancellation could kill the replacement reply. During playback, a brief instruction with no partial transcript could leave the click pending. Both cases now cancel the review, issue only the highlight and return audio.

AUV 0.0.44 on Linux listed a test window and accepted all [ten dry runs](../quality/duplex/native/auv.txt) for highlighting, primary, secondary and double clicks, dragging, scrolling both ways, keys, filling and replacing. The missing desktop portal prevented AUV input. Later Linux app trials used a separate XTest driver. [Mac acceptance steps](../quality/testing.md#front-window-control-on-macos) remain open.
