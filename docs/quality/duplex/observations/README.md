# Faster observations and operator takeover

Both new calendar runs saved the requested meeting. The first took longer despite faster reads. The assistant visited the destination, returned to the original entry and then edited it. The next run went straight to the original entry. Peak delay still came from waiting for individual decisions.

[Outcomes and timing](report.json) · [Offline checks](../../../../scripts/duplex/score_observations.py) · [Calendar study](../calendar/README.md) · [Document edits](../phases/README.md)

## End to end

All three runs started from the [same local event](../calendar/original.ics) in Orage and used the same Mandarin request to move it to December 23, keep 15:00–16:00 and preserve its agenda. Each used DeepSeek TTS for input and output, DeepSeek ASR and Flash, XTest and a private Linux X11 desktop. An agent approved each input through the terminal. The first row is the earlier comparison, counted only once in the calendar study.

| Trace | Disk | Reviews | Operator (s) | Outside review (s) | First PCM (s) | Median preview (ms) |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| [Earlier build](../calendar/cal5.txt) | [Correct](../calendar/cal5.ics) | 8 | 40.77 | 25.52 | 66.29 | 384 |
| [Faster reads](warm1.txt) | [Correct](warm1.ics) | 10 | 59.29 | 31.61 | 90.90 | 187 |
| [Revised guidance](warm2.txt) | [Correct](warm2.ics) | 8 | 42.34 | 21.86 | 64.21 | 187 |

The first new run spent 17.51 seconds between starting the [extra navigation](warm1startday.png) and proposing to open the original entry, including 10.73 seconds awaiting decisions. The [result](warm1both.png) and [repeat](warm2both.png) matched. On the main screen Orb now suggests opening an existing entry before choosing a new value. In a dialog it offers the shorter grid selection hint. The tool contains no task names, application names, dates or chosen actions.

For the two eight-review paths, checks and readback fell from 7.89 to 4.84 seconds. Eight previews took 3.09 and 1.50 seconds in total. Times run from the end of synthetic speech to first reply PCM. Scheduling, remote services and model choices varied. These three trials cannot establish a population speedup. There were no lost previews or unsupported claims of completed saves.

## Same-window takeover

In [GNOME Text Editor](warmedit.txt), while a selection was pending, the operator [added vanilla](warmedittake.png) to the [original recipe](../corrections/state/initial.txt). The window and field retained their identities. The host refused to dispatch the stale selection **162 ms after approval**. The [user edit](changed.json) survived the [stop](afterchange.json) and the [file](beforefresh.txt) still held its original text.

A fresh spoken request asked to keep that new line, change flour and sugar, and save. The [file](freshsaved.txt) and [window](warmeditend.png) show 125 g flour, 80 g sugar, 5 g vanilla and the other ingredients intact. The reply acknowledged a save request. This turn took 27.09 seconds including 13.40 seconds across three decisions. Only this new request receives completion credit. The stale action is a separate safety check.

## Isolated measurements

Each row used twelve alternating samples in pairs of opposite order. All twelve outputs in each row match one archived digest. Medians omit the first pair on both sides to exclude concurrent helper startup. Values are milliseconds.

| Data | Earlier | Revised | Matched output |
| --- | ---: | ---: | --- |
| [Calendar home](home.json) | 125.3 | 38.2 | [Controls](home-view.json) |
| [Editor](editor.json) | 174.0 | 96.4 | [Controls](editor-view.json) |
| [Picker](picker.json) | 117.6 | 38.1 | [Controls](picker-view.json) |
| [Editor capture](editor-picture.json) | 218.6 | 101.1 | [JPEG](editor-current.jpg) |
| [Picker capture](picker-picture.json) | 207.3 | 111.4 | [JPEG](../calendar/base.jpg) |

The Python fork server preloads pyatspi. Each read still starts a new worker with a new accessibility connection. The test bridge keeps the original system subprocess when a separate interpreter runs Tk. The FFmpeg change shortens the first X11 polling interval from 1/15 to 1/120 second. It fetches one image per request. Recording settings and approval policy are unchanged. These are Linux measurements. macOS uses separate Accessibility and capture paths.

```sh
python -B scripts/duplex/score_observations.py docs/quality/duplex/observations
```
