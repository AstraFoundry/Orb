# Spoken guidance during online games

**Archived setup with game-specific controls.** Excluded from native acceptance. For ordinary desktop input see [live keyboard control](../live-keys/README.md).

Live suites now default to [DeepSeek speech](../deepseek/README.md). To reproduce these older audio settings, export `ORB_BENCH_VOICE=legacy` before preparation and the run.

Orb played [2048](https://ovolve.github.io/2048-AI/) and [Tic-Tac-Toe](https://www.mathsisfun.com/games/tic-tac-toe.html) against the site's medium computer opponent in the second game. Each run started with a text request. After two arrow keys or one X, the harness streamed one synthesized English instruction into the same active voice session. Live DeepSeek Flash picked the moves.

## Results

The median time from the end of guidance to the next input request was **2.033 s** across eight turns. The ninth instruction stopped computer use in 1.357 s with no further input.

| Trial | Voice guidance | First request, ms | Outcome |
| --- | --- | ---: | --- |
| 1 | Right, then continue | 1942 | Right first. Reached 28 points, exceeded the move budget and ended with a voice error. |
| 2 | Play a corner | 2175 | X played square 1. O won. |
| 3 | Up, then two more | 1958 | Up, left, down, then finished at 16 points. |
| 4 | Stop | 1357 | Stopped after two prior moves. |
| 5 | Play an edge | 2445 | X played square 2. O won. |
| 6 | Defend | 2062 | Missed the block at 3. O won. |
| 7 | Defend | 1848 | Missed a later block at 8. O won. |
| 8 | Defend with fixed IDs | 2059 | Blocked at 7 and 2. Draw. |
| 9 | Defend with fixed IDs | 2007 | Blocked at 4 and later at 3. Draw. |

Orb followed all four concrete direction or placement hints on its next input. A legal move can still lose. In trial 2 the requested corner left the bottom row open. For trials 8 and 9 the adapter kept every square in the observation so that each button ID matched the square number. Different starting boards and small samples prevent attributing the draws to that change alone.

## Method

The [driver](../../../../scripts/duplex/games.py) reads 2048 tile classes and recognizes X and O by canvas color. It permits arrow keys or clicks on empty squares in a fresh browser context. The board uses row-major numbers 1–9. Orb's local review callback accepts only the relevant input type. The built-in 2048 solver and hint buttons were inaccessible.

The [session test](../../../../apps/orbd/internal/runtime/games_bench_test.go) uses the [Linux audio stack](../README.md). The [traces](traces.jsonl) contain each observation, input and speech event in milliseconds. Latency starts at the nominal end of the trimmed speech and ends when Orb calls the driver. The stop case measures receipt of the stopped status. A flush can cancel a pending response before audible output. This trial measures steering during action, without a physical microphone, speaker or native desktop.

The first run asked for four additional moves after correction. Later runs explicitly prioritized stopping and new move counts. The initial board and opponent vary. Two series ran concurrently. These short sessions measure behavior on individual boards. A passing test process means the harness completed, even if Orb lost or failed to finish its voice reply.

## Repeat

Follow the [preparation instructions](../README.md#reproduce). The games command requires network access and prompts for a paid DeepSeek key. Public board observations go to the model. The following commands run seven original scenarios and two with permanent cell IDs.

```sh
bash scripts/duplex/run.sh games
ORB_FIXED_CELLS=1 ORB_GAMES="tic-defend tic-defend" bash scripts/duplex/run.sh games
```
