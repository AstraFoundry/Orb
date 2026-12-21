# Desktop recovery on macOS

On 2026-12-21 the local host confirmed a Safari launch, then returned a combined takeover or screen-change status from an 8 ms observation. The original trace lacked a reason. A delayed window reproduced this symptom on a disposable app. The original Safari cause is still unknown.

## What changed

[ADR 046](../../../decisions/046-desktop-recovery.md) separates reading, authority to dispatch and the decision about what remains. [OpenAI's Skydive description](https://openai.com/index/meet-skydive/) describes physical intervention. Local static inspection of Skydive 26.1217.1002610 found a skipped command result at offset `0x362420`, feedback about checking prior effects at `0x3dd75c` and a separate display-switch continuation at `0x3f9f74`. The binary SHA-256 was `c879ad275dd42ac5b51829d4ad0408dcc3ef4e06bcd6af3d55c6af9bab18f4aa`. This establishes client behavior only. The retry limits and event timing in Orb are local decisions.

## Paired effects

[All 15 matched scenarios](paired.tsv) ran against the working tree at `6ad6497` including uncommitted computer-use changes, then the candidate on the same Darwin 25.6 arm64 host with Go 1.27.3. The computer package source manifests, including tests, hash to `be92ea56527d37888513f0d35b7192e368dd55c263d257a9cd25e77e06680a07` and `1c9e91022883aa15ce20bf014004970ea7cadd3a4251fc321da38c98be6b9a07`. Hash each Go file in filename order and feed lowercase SHA-256, one space, repo-relative path and newline to SHA-256.

A separate agent froze a Go test overlay and graded actual hits against the disposable window's current layout. The baseline used an ordinary unavailable-window error. The new adapter classifies the equivalent absence as pending and supplies a foreground owner. The second delayed case returns the same empty controls on both arms. One trial per scenario per version, baseline first. This is a same-account diagnostic with scripted inputs. Timing samples include readback and are descriptive. There is no blind model-quality estimate.

| Outcome | Baseline | Final candidate |
| --- | --- | --- |
| Scenarios passing | 13/15 | 15/15 |
| Already ready | One correct click in 92 ms | One correct click in 91 ms |
| Two missing window reads | No click | One correct click in 214 ms |
| Two empty control reads | No click | One correct click in 214 ms |
| Permanent absence | Immediate combined stop | Nine reads over 1.485 s, no input |
| Ten cases requiring no click, including four intervention points | Zero clicks | Zero clicks |
| Reordered controls with a scripted fresh plan | One correct click | One correct click |
| Lost delivery receipt | One effect despite attempted repetition | One effect despite attempted repetition |

The first candidate also passed 15/15. Native repetition exposed a second readiness gap, so the same frozen cases were rerun after the preflight fix. Original unit checks for captures caught an excessively broad recovery path during development. Captures remain excluded. Six control-change assertions now check a skipped result, an expired frame and the original action counts. The independent overlay stayed unchanged.

## Native evidence and failures

The initial standalone probe lacked a running AppKit loop and failed launch verification on both versions for both ready and delayed cases. With the project event loop enabled, both pressed the ready fixture once. With the window withheld for 350 ms, the baseline stopped after one read (49 ms). The first candidate read five times (642 ms) and the app recorded one button press.

The durable [focus fixture](../../../../apps/desktop/infrastructure/macos/focus_darwin_test.go) releases a real Cocoa window after a pending AX read. A first direct launch did not activate the headless fixture. The harness now activates the fixture through NSWorkspace. The first smoke test passed. Repeats then passed 1/3 and 2/3. A focused window could disappear again between successful observation and preflight. After adding bounded preflight reads, 4/5 completed and a foreground switch stopped the fifth without input. The native reader now checks the bound owner before its AX walk as well. Final repeats passed 3/3 with 3, 2 and 3 pending reads and a fixture-confirmed click each. The last run included a transient failure after a successful observation. A focus loss still has to stop execution.

## Independent layout changes during a search

A later Safari trace recorded a skipped key, a successful re-observation, a delivered key and a skipped click. Both skips occurred before dispatch. The runtime reset its miss counter after delivery, but Cascade retained a response-wide flag. The [scripted search regression](../../../../apps/orbd/internal/runtime/computer_refresh_test.go) reproduced the generic failure at step six. With the duplicate flag removed, step seven reads the same window and step eight targets the project at its new position. The previous position holds an ad. The fixture simulates both model and host and checks the requested frame and target. It cannot establish the outcome of a real search or account action.

## Decision and limits

The [scripted Cascade flow](../../../../apps/orbd/internal/runtime/computer_recovery_flow_test.go) runs the real selector plumbing, tool dispatcher and desktop session. It swaps Bookmarks and Delete during review. Replanning pressed Bookmarks once. Already completed work, declining the new review, intervention and a switch produced no new input. These scenarios passed three race-enabled runs. The model and target app in this suite are simulated.

Keep the change for the tested scope. [Reproduction instructions](../../testing.md#front-window-control-on-macos) cover the native test. A signed release, live model planning, physical mouse and keyboard timing, external web navigation and the original account action remain unverified. No external account was modified.
