# Computer use on macOS: identifying the right target

Reviewed 18 December 2026. The incident to explain is an assistant treating its own application focus as evidence that its window is covering a target. A second failure is describing its own dashboard when asked about the desktop.

## What the implementation can establish

| Question | Evidence | Limit |
| --- | --- | --- |
| Which Orb page is selected? | The [page declaration](../../apps/desktop/ui/app/app.go) and [daemon copy](../../apps/orbd/internal/runtime/page.go) identify a route, its version and available operations. | The last selection survives a loss of focus. It provides no window geometry or visibility. |
| What is on my screen? | The [desktop host](../../apps/desktop/bootstrap/core.go) takes a fresh primary-display screenshot. A [separate visual request](../../packages/core/perception/perception.go) returns a description. | The image includes whatever is visible, potentially including Orb. A second monitor is outside this capture. |
| What is in this window? | [FrontControls](../../apps/desktop/infrastructure/macos/computer_darwin.m) checks the foreground PID, then reads accessible controls. Explicit sharing may provide a separate window image. | With Orb active the PID guard can return before checking for a visible window. An empty desktop with the Orb menu active can therefore yield an own-window receipt. |
| Open a named application | A [reviewed launch](../decisions/043-computer-targets.md) resolves one installed app and checks the foreground identity. | Foreground identity does not prove a particular settings pane, file or document is open. |

The [original Cascade flow](../decisions/013-open-page-as-orb-tools.md) included internal page metadata in the system message. The context selector already excluded this data. The explanation after a screen read still received that system message, injected updates and older dialogue. A deliberately conflicting fixture reproduced the data exposure on both successful and failed reads. This identifies an opportunity for confusion. It cannot establish which inputs caused an individual historical response without a per-turn trace.

The **Always** preference enables visual capabilities. The [stream worker](../../apps/orbd/internal/runtime/voice.go) requires a provider that accepts live images. [Cascade](../../apps/orbd/infrastructure/realtime/cascade/cascade.go) has no such capability. It waits for final speech recognition and can request one eligible window image after observation. Choosing text only prevents automatic window-image sharing. An explicit desktop question still requests a separate primary-display screenshot.

## Comparison with published implementations

| System | Documented behavior | Implication for Orb |
| --- | --- | --- |
| [Claude Cowork](https://support.claude.com/en/articles/14128542-let-claude-use-your-computer-in-cowork) | Prefers a connector, then a browser, then screen interaction. Discovers applications before requesting app access. Background windows are the default on macOS 15 and later. | An app request can begin with local discovery even on an empty desktop. Approval scope and input method are separate choices. |
| [Cua Driver](https://github.com/trycua/cua/blob/main/libs/cua-driver/rust/Skills/cua-driver/MACOS.md) | Reuses a live target or launches an app and waits a bounded time for a window. Its normal launch is hidden. | Reuse its target selection principle. A user asking to see an app needs a visible result, so hidden launch alone would fail that goal. |
| [Peekaboo](https://github.com/openclaw/Peekaboo/blob/main/README.md) | Pins an interaction to a window ID and supports background semantic actions. Some inputs require an exact snapshot or explicit foreground consent. | Keep identity across turns and renew evidence after changes. Never redirect input to a different window that became active during review. |
| [Codex](https://openai.com/index/codex-for-almost-everything/) | Supports background work with a separate cursor. The announcement describes behavior without specifying the internal driver. | A user's focus need not define the agent's target. Private macOS implementations in third-party drivers cannot be attributed to Codex from this evidence. |
| [Skydive](https://openai.com/index/meet-skydive/) | Streams desktop video during execution and audio tokens during speech. The user can interrupt with physical input. Certain consequential actions pause for review. | Speed depends on observation and inference overlap. A shorter cursor delay cannot supply a missing view. Public material does not establish a fixed token count per action. |
| [Anthropic computer tool](https://platform.claude.com/docs/en/agents-and-tools/tool-use/computer-use-tool) | A single response can contain an ordered batch. A failed action halts the remaining actions in that batch. | Evaluate bounded, reversible steps against fresh state. Do not batch across an approval, focus change or interrupted request. |
| [Browser Use](https://github.com/browser-use/browser-use/blob/main/browser_use/agent/service.py) | Its optional end-of-run judge compares the result with the task, using the final page when available. | Prefer concrete postconditions, such as the intended window appearing. A model judgment can supplement independent checks. |

## What existing trials say

Recounting the [second DeepSeek run](../quality/duplex/deepseek/run2/) gives 21 full-credit tasks out of 39. Each of the other 18 recorded at least one input delivery. Ten of those 18 recorded none of the four explicit step problems below. A successful dispatch therefore leaves a substantial class of unsuccessful tasks undetected.

The median interval from speech end to first input was 2,983 ms. Separately, speech end to final transcript took 1,579 ms, final transcript to first tool 656 ms, and first tool to first input 746 ms at the median. These medians are computed separately. The trials used Linux Chromium, synthetic speech and automatic approvals. They do not estimate current macOS latency or establish how often an Orb page confused a real model. In the [paired window trial](../quality/duplex/vision/README.md), control text alone yielded abstentions on all three visual questions. The image arm answered all three.

Reproduce from the repository root without a model or network request.

```python
import json
from pathlib import Path
from statistics import median

rows = [json.loads(line) for path in Path("docs/quality/duplex/deepseek/run2").glob("*.jsonl")
        for line in path.read_text().splitlines()]
misses = [row for row in rows if row["raw"] != 1]
errors = {"invalid_step", "screen_changed", "edit_not_verified", "delivery_unknown"}
def statuses(row):
    return {step["status"].split(":")[0] for step in row["actions"]}

print(len(rows), len(misses), sum("input_delivered" in statuses(row) for row in misses))
print(sum(statuses(row).isdisjoint(errors) for row in misses))
for end, start in [("first_input", "speech_end"), ("final", "speech_end"),
                   ("first_tool", "final"), ("first_input", "first_tool")]:
    print(end, start, median(row[end] - row[start] for row in rows))
```

## Next acceptance study

Keep the dashboard open on one identifiable page. Independently vary the main window between visible, minimized and hidden, and the foreground app between Orb and a disposable document. Give the document and dashboard distinct randomly generated labels. Ask about the desktop, Orb page, active document and a named app in different orders. Include a failed capture and a duplicate app name. Grade the actual tool source, observed label, target bundle and window visibility separately from speech. Repeat with a second monitor and record which display was captured. Keep protected windows and private content outside the study.

For field diagnostics, retain only bounded source, route, result and timing categories when enabled. The current conversation rows alone cannot distinguish a wrong route from a failed capture or an unsupported explanation. Avoid collecting transcripts, window titles, bundle paths and images in diagnostic logs.
