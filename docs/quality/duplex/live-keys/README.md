# Voice steering on a public game

Orb moved a live [2048 board](https://ovolve.github.io/2048-AI/) from 0 to 56 points in 11 approved moves. It honored a change of direction and two stop requests. It also misread one column and dropped five post-move images. This short interaction tests steering, not game mastery. [Offline audit](results.json) · [Previous game-specific experiments](../games/README.md) · [Calendar trials](../navigation/README.md)

## Evidence

| Request | Observed actions | Result |
| --- | --- | --- |
| [Five moves with keyboard only](publicgame.txt) | [Start](gamezero.png) → [Left](game1.png) → [Down](game2.png). Left was awaiting review when the operator spoke. | Score 4. A stale key proposal failed before review. |
| [Use Right instead and pick two more moves](publicgame.txt) | [Right](game3.png) → [Left](game4.png) → [Up](game5.png) | Score 16. The old Left never ran. Orb ended sharing on its own and said “Stopped.” |
| [Pick a move, then Stop](gamehalt.txt) | Canceled pending Down. [After stop](gamestop.png) | No input. Score 16. |
| [Five moves in a new session](gamerepeat.txt) | [Down](game6.png) → [Left](game7.png) → [Up](game8.png) → [Right](game9.png) → [Left](game10.png) | Correct score 32. The reply added a 4 to the first column. The image shows 8, 8, 2, empty. |
| [Merge the two eights in one move and report only the score](gamerepeat.txt) | Orb chose [Up](game11.png). Two 8s became 16 and two 4s became 8. | Correct spoken “56”. The post-move JPEG was dropped. The model still received accessible items. |
| [Play two more, then Stop](gamerepeat.txt) | Canceled pending Left. [After stop](gameend.png) | No input. Score 56. |

The two stopped board crops were pixel-identical to their respective previous captures. This covers interruption during review. It does not test a physical takeover during an AUV command already in flight.

| Spoken intervention | Pending operation canceled from speech onset | Next review or stop receipt from end of speech | Stop receipt from onset |
| --- | ---: | ---: | ---: |
| Right instead | 186 ms | 3,639 ms to Right review | — |
| Stop, first | 250 ms | 1,422 ms | 1,916 ms |
| Stop, second | 218 ms | 1,366 ms | 1,805 ms |

The second five-move request took 57.31 s from speech end to the first response PCM, including 40.49 s across five reviews, input dispatches and readbacks. The one-move merge took 12.90 s, including 6.73 s from review to receipt. The voice response to Stop started after 3.04 s and 2.88 s respectively. Synthetic audio was played in real time with a modeled output buffer. There was no physical microphone or speaker. The operator was an agent.

## Stability and limitations

The first five moves lost three post-input JPEGs and required six additional observations, including a failed search. The subsequent build remembered recent same-window instability during capture, moved navigation images after their receipt even if controls changed, and clarified when to end sharing. During its five-move request only the first post-input JPEG was lost. One extra observation followed. Another image dropped on the later single move. Boards and prompts differed, so this is insufficient to infer a latency improvement. The run does not instrument the exact reason for every dropped frame.

The public page ran in Chromium's app window on a disposable X11 display, with default browser sandboxing and the environment's own proxy roots in that temporary profile. The native runner used the same AT-SPI, foreground JPEG, XTest and review path as the real desktop trials. It had no DOM, tile detector, board extractor, hint engine, site-specific instructions or move script. Every key was chosen by DeepSeek Flash or requested in speech. The operator approved each delivered arrow and took evidence screenshots. No hints or auto-run were used. Crops were for offline inspection only.

DeepSeek TTS synthesized the microphone input and replies. DeepSeek ASR transcribed all eight requests correctly after normalization. A local detector identified speech onset. The same board persisted across three fresh voice sessions. Use the [native setup](../vision/README.md#reproduction) and the PROMPT lines from the logs to repeat with a new board. Never automate approvals on a personal desktop. The scorer requires Pillow for offline pixel comparison.

```sh
python -B scripts/duplex/score_live_keys.py docs/quality/duplex/live-keys
```
