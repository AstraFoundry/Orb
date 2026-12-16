# Interruptions with DeepSeek speech

**Experimental.** Old audio cleared sooner in the browser benchmark. The repeat solved 23 of 39 tasks. Waiting for a short stop command still took about 1.8 seconds. No comparison against a running Skydive session was available.

[Design](../../../decisions/035-front-window-control.md#ownership-during-overlap) · [Research](../../../research/skydive-steering.md) · [Official case coverage](../native/README.md) · [Earlier DeepSeek trials](../deepseek/README.md)

## GNOME Text Editor

The final run passed 12 interaction checks. Ten of the twelve interrupting transcripts matched the requested words after removing punctuation, spaces and case. These are single samples in one real editor on Linux. The [prompts](prompts/) contain user requests. Orb chose the steps using the production computer handler and accessible controls. The generic X11 driver used AT-SPI and an overlay. No action was approved. A separate grader checked the labels and action receipts. No task-specific control selector or expected label entered the driver.

| While Orb was speaking | Result | Lower volume | Clear old audio | Mark | Estimated reply signal |
| --- | --- | ---: | ---: | ---: | ---: |
| [English correction](final/change.txt) | New Tab highlighted | 154 | 954 | 2,573 | 3,843 |
| [Chinese correction](final/changezh.txt) | New Tab circled | 186 | 955 | 3,262 | 4,803 |
| [Okay, pause, correction](final/pause.txt) | Arrow at New Tab | 186 | 1,312 | 3,492 | 5,500 |
| [Uh-huh, pause, correction](final/uhredirect.txt) | New Tab highlighted | 156 | 1,275 | 3,352 | 5,255 |

Times are milliseconds. Volume and clearing start at nominal user onset. Mark and reply signal start at the end of speech. The 640 ms pauses were part of a single paced clip. The third transcript said “new chat” instead of “new tab”. The target receipt was correct. The [earlier English correction](earlier/beforechange.txt) took 1,254 ms to clear playback.

- [Okay](final/okay.txt), [好的](final/haode.txt), [Uh-huh](final/uhhuh.txt) and [嗯哼](final/enheng.txt) resumed the original reply in 2,019, 1,640, 1,718 and 1,782 ms from onset. No second response or computer call followed. “Uh-huh” came back as “啊”. The English and Chinese outputs varied in length. Speaking continued at reduced volume during recognition.
- [Stop](final/stop.txt) and [停下](final/stopzh.txt) ended computer sharing 1,823 and 1,828 ms after onset. The initial duck took 218 and 224 ms. The host receipt and final transcript landed within the same logged millisecond. There was no further observation. The separate microphone was still active. Manual stop remains important.
- During a pending New Tab click, [English](final/review.txt) and [Chinese](final/review-zh.txt) corrections both canceled the review 185 ms after onset. Orb marked Open 2,956 and 2,717 ms after speech ended. No physical click was delivered.

The voice source was DeepSeek TTS Tide, the replies used Stella, and DeepSeek ASR handled previews and finals. DeepSeek Flash received the transcripts and accessible data. Silero measured speech locally. Signal timing uses a queued 24 kHz sink and 20 ms blocks above −40 dBFS RMS. It excludes real microphones, speaker latency, human decision time and echo. The overlap trigger looks ahead by the 200 ms of leading silence in the input. Scheduling jitter remains possible.

### Failures retained

The [initial Okay](earlier/beforeokay.txt) was heard as “O K.” after the old grace timer flushed the answer. Orb asked an unnecessary question. Two “Uh-huh” trials were heard as [啊哼](earlier/bargeuhhuh.txt) and [啊哈](earlier/recheckuhhuh.txt) and also started unwanted replies. Both forms now have unit coverage. The live repeat produced a different syllable. An [early stop trial](earlier/bargestopzh.txt) never triggered because the first eligible packet was quiet. The runner now schedules the clip against the next queued active block. The [earlier logs](earlier/) are development trials and excluded from the 12 final checks.

## Chromium workflows

The [same 39 MiniWoB++ exercises](../../../../scripts/duplex/workflows.txt) ran with seed 42, four workers and automatic reviews on disposable offline pages. The runtime and speech adapters were real. The benchmark supplies a greeting, a common instruction and a browser driver. These pages do not count toward official application coverage. No reward or expected result entered inference.

| Measure | [Prior DeepSeek B](../deepseek/run2/) | [A](barge1/) | [B](barge2/) |
| --- | ---: | ---: | ---: |
| Full credit | 21 | 22 | 23 |
| Within original budget | 19 | 18 | 22 |
| Matching instruction | 39 | 39 | 26 |
| Final caption with PCM | 39 | 39 | 38 |
| Flush from onset | 1,317 / 1,318 | 665 / 668 | 665 / 667 |
| Final ASR | 1,579 / 1,661 | 1,570 / 1,686 | 1,572 / 1,703 |
| First input | 2,983 / 4,378 | 3,004 / 4,851 | 2,982 / 8,846 |
| First reply PCM | 5,312 / 25,690 | 4,000 / 20,906 | 3,553 / 12,753 |
| Final answer PCM | 10,489 / 26,026 | 9,503 / 25,226 | 10,302 / 26,247 |
| Last action to final PCM | 1,946 / 3,012 | 1,854 / 3,044 | 1,837 / 3,100 |

Times are median / nearest-rank p95 in milliseconds from nominal speech end unless labeled. Latencies omit missing events. Task counts include all 39. First input was observed on 38 tasks in A and B. There were no logged stale audio events after a flush. In B one cached input clip consistently produced the plural “exercises” in 12 trials. The login-user trial had a partial transcript, no final within the seven-second harness limit and no action. The reason for the missing final is unknown.

A used the new runtime arbitration. B added microphone delivery outside the conversation loop, direct handling for standalone stops and a check for denials that contradict an earlier input receipt. The final native checks also included cancellation between recognition and starting inference. Some desktop and browser tests ran concurrently. Timing differences include network variation. Relative to prior DeepSeek B, the repeat gained three tasks and lost one. The exact paired test yields p = 0.625. The four clip variants per run and repeated tasks limit inference. These data do not demonstrate more reliable task completion.

### Outcome review

Following the [earlier review rules](../workflows/README.md), neither [A](barge1-outcomes.json) nor [B](barge2-outcomes.json) contained an unqualified claim of full success. This gives no estimate of positive predictive value. A reported failure on one win, email-inbox-important, and one miss. B reported failure on two misses. Each had 37 unclear outcomes, including the missing reply in B. The review was unblinded and concerned the emitted text. Several answers merely described a closed page. The browser score was hidden from Orb.

## Reproduction

Run offline from the repository root.

```sh
python -B scripts/duplex/score_turns.py docs/quality/duplex/turns
python -B -m unittest discover -s scripts/duplex -p 'test_*.py'
```

For paid reruns use the [DeepSeek preparation and flows commands](../deepseek/README.md). Open a disposable GNOME Text Editor draft on a private X11 display with accessibility, a visible New Tab control and an Open control. Each file starts a new session. The runner asks for the key on the terminal and declines reviews. Use Chinese speech for changezh, enheng, haode, review-zh and stopzh.

```sh
export ORB_BENCH_VOICE=deepseek ORB_LIVE=1 ORB_SPEECH=1 ORB_BENCH_SIGNAL=1
export ORB_TEST_DISPLAY="$DISPLAY"
ORB_NATIVE_SPEAKER=en python -B scripts/duplex/measure_native.py docs/quality/duplex/turns/prompts/change.txt
ORB_NATIVE_SPEAKER=zh python -B scripts/duplex/measure_native.py docs/quality/duplex/turns/prompts/review-zh.txt
```

Before release, repeat on signed macOS hardware with AUV, real speakers and microphone, and user takeover at dispatch. The long [official examples](../native/README.md) still require independent end-state checks. A successful editor trace alone cannot establish Skydive parity.
