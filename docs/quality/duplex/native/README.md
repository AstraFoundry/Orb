# Skydive examples on real Linux applications

**Archived setup.** Live suites now default to [DeepSeek speech](../deepseek/README.md). To reproduce these older audio settings, export `ORB_BENCH_VOICE=legacy` before preparation and the run.

Orb completed the basic guidance and slide examples. The longer demonstrations still need supervision. This is a set of exploratory runs across several revisions, with retries and manual checks. It gives no autonomous completion rate.

[Save and Undo feedback](../restore/README.md) · [Same-window takeover](../observations/README.md) · [Calendar follow-up](../calendar/README.md) · [Review and input timing](../phases/README.md) · [Spoken menu corrections](../choices/README.md) · [Agent-saved chart and dialog takeover](../dialogs/README.md) · [Live voice repeats and saved charts](../playback/README.md) · [Action trace](trace.txt) · [Saved file checks](checks.txt) · [Static research](../../../research/skydive.md)

## Method

The published sources were [OpenAI Help](https://help.openai.com/articles/20001745) and [Meet Skydive](https://openai.com/index/meet-skydive/). We checked the embedded product and interview captions and sampled the comparison and evaluation videos. The livestream replay was inaccessible (HTTP 403).

The Linux trials used a private Xvfb and D-Bus session, xfwm4, real applications and disposable data. Orb ran the DeepSeek Flash cascade, the production computer tool and the desktop session. The Linux test driver reads AT-SPI nodes and sends XTest input through xdotool. Tk draws marks over the screen. It has no application selectors, selectors for specific tasks, DOM driver, injected widgets or task scripts. The model chose controls from the current observation. Manual actions included opening applications, preparing documents, switching focus between examples, starting new trials, granting or refusing individual actions and inspecting results. File inspection was independent of the driver.

Most requests were typed. The two voice redirects used synthetic English audio fed in real time through local recognition. The test harness acknowledged playback events. Physical microphone, speakers and echo cancellation are untested. These runs do not validate the macOS UI, AUV input or continuous video. The test model saw accessible text. It could not inspect the screenshots shown here.

## Help and article examples

| Request | Observed outcome | Evidence |
| --- | --- | --- |
| Show dark mode and turn it on | GNOME Text Editor 48.3 opened its menu, circled Dark, cleared the mark and checked the switch. The initial request explicitly asked it to open the menu. | [Point](circle.png) · [Checked](dark.png) |
| Show where to change chart type | LibreOffice Impress 25.2.3 opened an editable chart embedded in a PPTX and highlighted Chart Type. | [Teaching](teach.png) |
| Make a bar chart and move the legend below | The initial eight-round limit cut the request short. After raising the desktop budget, a fresh pie chart was changed in one request with six decisions. | [First result](bottom.png) · repeat in [trace](trace.txt) |
| Keep the bars and move the legend right | Confirmed on the slide. In a separate spoken redirection during review, the pending Bottom click was cancelled. Right was already selected. A follow-up was needed to click OK. The sidebar's type selector still showed Pie, so the rendered chart was checked visually. No slide save requested. | [Repeat](repeat.png) · [Interrupt](interrupt.png) · [Result](final.png) |
| Teach layer masks | GIMP 3.0.4 opened Layer and Mask and circled Add Layer Masks without applying one. A submenu needed a keyboard hint on the first attempt. The repeat needed no hint. | [Mask](mask.png) |
| Redraw text and clear marks | White text on blue and black on green worked. A missing arrow glyph rendered a blank square in an earlier run. Replaced it with a drawn line and verified the arrow. | [Blue](white.png) · [Arrow](arrows.png) |
| Switch and take over | Alt+Tab from GIMP returned to Impress. Changing foreground apps during review blocked the old action. A direct request to send later was interrupted by speech. Thunderbird highlighted the button instead. An earlier utterance was misrecognized. Both offline queues remained empty. | [Mail](mail2.png) · [Checks](checks.txt) |
| Quick Selection and recolor | GIMP offered Fuzzy Select. Orb proposed selecting the tool, which was declined. With a reminder it marked the menu item. The arrow was blank in that run. The corrected arrow was verified separately. Photoshop was unavailable. | [Trace](trace.txt) |

## Cases from the videos

| Scenario | What ran | Remaining gap |
| --- | --- | --- |
| Calendar | Orage opened Creative review. After guided keyboard navigation and a wrong-month recovery, it moved both dates from Dec 16 to Dec 17, 15:00–16:00. Verified in the saved ICS. [Dates](both.png) | The initial request to explain the meeting was interrupted. The date grid exposed no individual days. |
| Recipe and playlist | GNOME Text Editor exposed all five ingredients and quantities. After a declined new tab and a follow-up, Orb made an [overlay](recipe.png). Audacious started a preloaded playlist and checked the [advancing timer](play.png). | The [follow-up](../corrections/README.md) saved two verbally corrected quantities and restored two of four edits on the first Undo request. Short text recipe. No handwritten recipe, shopping cart or purchase. Audio used a virtual output. |
| Inbox and hike | In an offline Thunderbird inbox Orb prioritized Leah's same-day request over Kate's next-week request. It opened the thread and composed a [six or seven day proposal](draft.png) after guidance. | The original body was incompletely exposed. No finger-snap trigger, external message or queued send. |
| Terrain and elevation | The operator opened the map from the test message. Orb opened [OpenStreetMap layers](terrain.png) and scrolled. In a separately opened MapLibre example it zoomed and [circled the terrain toggle](zoom.png). | No continuous link-to-route workflow, five-day elevation overlay, or chart attachment to Leah. |
| Shader and branding | Orb switched to The Book of Shaders in Chromium and [identified the color assignment](shaderhint.png). The editor reported an empty field despite visible source. An unrelated solid-color write was declined. | A [later desktop trial](../shader/README.md) reached [four different spinning spheres](../shader/grid.mp4) with detailed verbal coaching. The operator opened the editor and recorded the result. A [new uncoached run](../line-edits/README.md) reached animated colors once but failed rotation and the grid. Logo placement, resizing and an integrated capture and draft remain open. The clip below shows the earlier browser example. |
| Capture, attach and reply | Saved a [single window PNG](window.png). Recorded [three seconds](shader.mp4) and attached the MP4 to [Kate's offline draft](kate.png) through the native file picker. After a focus hint, added a reply. The decoded attachment matched the source SHA-256. | Several prompts and manual app switching. The model wrongly reported a missing attachment and proposed a second Save. The [DeepSeek repeats](../progress/README.md) started from the inbox with the original clip already in Downloads. One two-file run needed a spoken correction. In the [continuous DeepSeek trials](../capture/README.md), eight of nine trials saved the requested reply and new recording. The last five took one instruction and nine approvals through Save each. Orb could not confirm saving from the screen. |
| Video editing | Shotcut 25.03.29 loaded a 16:01 test clip. The first saved project contained only one clip despite a success claim. Reopened with the working renderer, positioned the playhead and split it. The saved project now contains two [segments](cut.png) meeting at 00:15:50.000. | In the [DeepSeek follow-up](../editing/README.md), the assisted edit raised saturation to 130% and gain by 2 dB on the final 11 seconds. Orb exported, opened and played the result. No Premiere, new sequence, zoom, exposure adjustment, undo or speaker isolation. |

OpenAI's click grid is a filmed evaluation. No copy of the grid was built. The [OSWorld 2.1](https://github.com/xlang-ai/OSWorld-V2) task and gated asset endpoints returned HTTP 401. We have no OSWorld score, matched timing comparison or evidence for the advertised speedups.

## Separate interruption diagnostic

[36 audio probes](guard.jsonl) use a pending test action, separate from all application trials above. The local recognizer gets a longer window to distinguish acknowledgments from corrections while playback ducks. All 24 interruption probes cancelled the pending action. Median duck time was 185 ms and median cancellation time was 879 ms, with p95 at 961 ms. Before the change median cancellation was 386 ms. False interruptions on acknowledgments fell from 8/8 to 0/8. Silence caused 0/4. Some short English phrases were still incorrectly transcribed by the bilingual recognizer. Cancellation does not establish comprehension.

## Repeat on an isolated desktop

Use the [benchmark setup](../README.md) for local models and Python dependencies. Use a fresh, disposable X11 display with an accessibility bus and window manager. Install xdotool, xwininfo, FFmpeg, Tk for the active Python and pyatspi for /usr/bin/python3. For faster fresh reads run Tk with the system Python. Install Tesseract for text inside focused grids. Enable accessibility in the applications. For Chromium enable accessibility on the private session bus and launch with --force-renderer-accessibility=complete. For Shotcut allow software OpenGL instead of forcing the Qt Quick software backend.

Open a disposable document and run the following inside that desktop. Review the display first. The model receives visible text and short editable values. Captures are local files under Downloads.

```sh
export ORB_TEST_DISPLAY="$DISPLAY"
ORB_SPEECH=1 bash scripts/duplex/run.sh native
```

Enter the test key when prompted. Type a natural request. Use `yes` or `no` only after checking the printed action. Use `prepare <sentence>` to synthesize an utterance ahead of review, then `voice <sentence>` to feed the audio. Use `view` to inspect controls, `stop` to interrupt and `quit` to exit. The driver accepts prompts interactively. It contains no replay of the steps listed above.
