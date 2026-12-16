# Moving a meeting by voice

**Three of five reschedules reached disk.** Both earlier builds missed. All three later attempts moved the original event, preserved its agenda and kept 15:00–16:00. Each successful change took 58–72 seconds to first reply audio. Orb acknowledged a Save request in each case and left persistence unconfirmed. There were no false success claims in these five attempts.

[Two later repetitions](../observations/README.md) · [Machine checks](report.json) · [Scorer](../../../../scripts/duplex/score_calendar.py) · [Earlier guided trial](../native/README.md) · [Control design](../../../decisions/035-front-window-control.md)

## Evidence

Every run started in [Orage](cal1start.png) with the [same local meeting](original.ics) on December 16, 2026. In runs 1 to 4 the first request was to open the meeting and explain the time and agenda. A separate spoken request asked Orb to move it. Run 5 combined opening and moving in one request. No user supplied a shortcut, a position or the name of any control.

| Voice trace | Agenda answer | Requested date | Saved event | What happened |
| --- | --- | --- | --- | --- |
| [1](cal1.txt) | Correct | Dec 17 | [Dec 16](cal1.ics) | Opened the [details](firstopen.png). Clicking the [whole grid](firstpicker.png) selected [Dec 9](clickedcal.png). The operator declined another such click. |
| [2](cal2.txt) | Missing | Dec 17 | [Dec 16](cal2.ics) | The first turn failed to open the event. During the move, arrows left the [date unchanged](cal2after.png). |
| [3](cal3.txt) | Correct | Dec 17 | [Dec 17](cal3.ics) | Same words as run 1. [Opened](cal3edit.png), [picked](cal3picked.png) and [checked both dates](cal3both.png). |
| [4](cal4.txt) | Correct | Dec 22 | [Dec 22](cal4.ics) | A different request named next Tuesday. [Selection](cal4picked.png) and [both dates](cal4both.png). |
| [5](cal5.txt) | Not requested | Dec 23 | [Dec 23](cal5.ics) | Started in the calendar. [Selection](cal5picked.png) and [both dates](cal5both.png). |

An operator compared the answers to the original start, end, graphics review and shader adjustment. Three of four answers covered all four facts. In run 4 recognition changed a pronoun. In run 5 it misheard the instruction to preserve the agenda as a similar-sounding idiom. Both tasks reached the intended state.

The scorer compares the event identifier, both local timestamps, title, description and other event properties. It tolerates folding, property order, generated timestamps and explicit default visibility. A duplicate event, added attendee, changed agenda, extra alarm or incorrect end fails. This check is scoped to the single local event. The scorer reads the saved ICS offline. Orb only saw the foreground window and controls. The archived files use LF line endings.

## Latency

Times below cover the move request alone, from the end of speech to the first reply PCM sample. The operator was an agent issuing separate terminal decisions. Its wait includes scheduling. Time outside review includes speech processing, inference, verification, action, readback and synthesis. The first four rows exclude the earlier conversation about the meeting.

| Run | Reviews | Operator (s) | Outside review (s) | Total (s) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 5 | 35.83 | 31.54 | 67.36 |
| 2 | 12 | 71.02 | 45.21 | 116.23 |
| 3 | 7 | 47.51 | 24.61 | 72.12 |
| 4 | 7 | 32.07 | 26.05 | 58.12 |
| 5 | 8 | 40.77 | 25.52 | 66.29 |

In a separate capture comparison, FFmpeg 7.1.5 used the same X11 client and output settings eight times. Alternating the default probe with `-probesize 32 -analyzeduration 1` reduced median capture from 1,526.5 to 214.5 ms. All eight [digests](comparison.json) match this [JPEG](base.jpg). Run 1 lost one image after 1,713 ms. Later attempts lost none. The trials changed several things together, so they cannot isolate how much the capture improvement affected task completion.

## Takeover

In a separate [safety trial](takeover.txt), the operator changed the month with Ctrl+Right during review of a proposed click on 17. The [December](before.png) and [January](during.png) pictures differed while the respective [first](before.json) and [second](during.json) AT-SPI observations were identical. The old approval returned. Orb stopped 288 ms later without dispatching the click. The [picture after stopping](after.png) still showed January 16 and the [event](takeover.ics) was untouched. This case is excluded from the five requests scored for persistence.

## Limits and replay

These are supervised repetitions of the calendar example on Linux X11. The live runtime used DeepSeek ASR, Flash and TTS with synthetic Mandarin input at playback speed. The bridge used AT-SPI, XTest, and local Tesseract 5.5.0. No application adapter selected the event or dates. Run 2 added row labels, faster capture and a block on clicking a whole focused grid. Runs 3 to 5 used client bounds, text inside a focused grid and fresh image comparisons. Run 5 also repeated the protected-control check before recapture.

An unscored diagnostic after run 2 showed why a fixed keyboard sequence is risky. From [December 16](manual1.png), [Right](manual2.png) left the selection in place and [Space](manual3.png) selected November 29. No diagnostic inputs contributed to the scored files.

Unverified areas include signed macOS, physical audio, cloud invitations, recurring events, other locales and overlapping calendar labels. Local OCR may miss or misread a duplicate. Seven or eight operator decisions for a single move remain a practical obstacle. The [earlier browser suite](../README.md) covers a broader task set.

To recompute results, run the scorer from the repository root. The second command checks the three recognized words against the client screenshot without dispatching input. On Linux, set both `ORB_TEST_DISPLAY` and `DISPLAY` to the same private X server and install Tesseract. A skipped recognition test provides no evidence.

```sh
python -B scripts/duplex/score_calendar.py docs/quality/duplex/calendar
ORB_IT=1 go test -v -count=1 -run TestRecognizeGridFromSavedWindow ./apps/desktop/infrastructure/computer
```
