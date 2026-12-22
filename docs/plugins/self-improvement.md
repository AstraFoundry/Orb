# Self-improvement: how Orb changes itself

Status: v1, December 2026. Part of the [plugin spec](spec.md); decision in [ADR 031](../decisions/031-plugins-everything-orb-can-change.md);
research in [rsi-and-harness-optimization.md](../research/rsi-and-harness-optimization.md).

Orb can write plugins for itself, tune its own prompts and harness, and grow its own UI. It does so as a careful
engineer would: in a draft, checked, measured against a frozen suite, shown to the user, shipped in a way that can be
undone, and watched afterwards. The loop borrows the archive and empirical validation of the Darwin Gödel Machine,
the generator/reflector/curator split and delta updates of Agentic Context Engineering, and reflective prompt
evolution from GEPA, inside the approval rules Orb already has.

## 1. The loop

**How can a proposed change be reversed?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    E["User request or evidence"] -->|create draft| D["Draft a generation"]
    D -->|validate files| C["Check files and permissions"]
    C -->|Valid| T["Candidate and frozen evaluations"]
    C -->|Invalid| R["Bounded repair"]
    T -->|Fail| R
    R -->|Budget remains| D
    T -->|Pass| G{"Auto allowed?"}
    G -->|No| A["Request approval"]
    A -->|Approved| S["Stage and swap"]
    G -->|Yes| S
    S -->|measure signal| W["Watch health and target signal"]
    W -->|Regression| B["Roll back and record reason"]
    W -->|Stable| K["Keep generation"]
```

Evaluation and permission checks precede activation. Health monitoring can restore the previous generation.

[`Propose`](../../apps/orbd/infrastructure/plugins/improve.go#L204) · [`ArmWatch`](../../apps/orbd/infrastructure/plugins/signals.go#L132) · [`Rollback`](../../apps/orbd/infrastructure/plugins/lifecycle.go#L122)

1. **Notice.** A reason to change, with evidence: the user asked ("make yourself a focus timer", "your answers are
   too long"); the user corrected Orb on the same thing twice; a signal drifted (§4); or a branch kept failing at the
   same step. Orb only proposes on its own initiative under Self-improvement `ask` or `auto`.
2. **Draft.** Orb writes a new plugin, or a new generation of one it made, in `plugins/.drafts/<id>/`. Prompt
   fragments and patches it writes itself (`plugin_write`). Anything with code (a tool server, a hook, a web entry) it
   gives to a goal branch on a coding agent, with this spec injected on demand and the `orb_plugin_check` tool, so
   the worker repairs its own errors before reporting. Drafts are never loaded. A new plugin's draft shows in
   Plugins → Made by Orb marked *Draft*, with no switch and a note that it runs only after its checks and the
   user's yes in the Feed; a new generation of an existing plugin shows in that plugin's versions instead.
3. **Check.** `orb plugin check` (spec §8). Every problem returns with file, line and hint.
4. **Evaluate.** orbd runs the candidate against two sets of cases, in a sandbox with recorded or stubbed tools
   (no side effects, no network beyond the model):
   - the plugin's own `evals` (did it do what it is for?);
   - the **frozen suite** owned by `orb.evals` (did anything else get worse?).
   The live configuration runs the same cases as the baseline. A candidate may go further only if it **regresses no
   frozen case** and **improves its target**: more of its own cases pass, or the signal it was written for moves the
   right way on the replayed turns.
5. **Propose.** A Feed post says what changes, in one line, and why; shows the difference (a prompt diff, settings
   before and after, a preview of a card); gives the eval result in one line ("12/12 cases; replies 30% shorter; no
   task missed"); lists any permission in plain words; and asks **Turn on** / **Not now**. Under `auto`, a candidate
   that passed and asks for no new permission skips the ask and goes live, with **Undo** in the notification.
   Only a proposal that went through the eval gate ships this way: an Orb-made plugin's files edited by hand, and
   picked up by the file watcher, still ask, even under `auto`.
6. **Go live** through the hot swap (spec §8): staged, swapped in one step, the old generation archived. A voice
   session already open keeps the generation it started with until the current turn settles, so Orb never changes
   its tools or its prompt mid-utterance (Pi's reload-after-the-turn rule).
7. **Watch.** For the next 24 hours or 30 voice turns, whichever is longer, orbd compares the target signal and
   plugin health with the baseline window. A clear regression (§4) rolls back to the previous generation at once,
   posts a short note to the Feed, and records the rollback in the history.
8. **Keep.** Every generation stays in the archive with its score and its notes, so a later attempt can start from
   any earlier step, not only the latest (the DGM archive), and the user can roll back to any of them.

## 2. Who may change what

| Change | Under `off` | Under `ask` (default) | Under `auto` |
| --- | --- | --- | --- |
| The user asks for it | asked in the Feed | asked in the Feed | live after evals, Undo in the notification |
| Orb proposes it on its own | never | asked in the Feed | live after evals, Undo in the notification |
| A new plugin | asked | asked | asked |
| A new permission | asked | asked | asked |
| A theme or Orb look the user asked for aloud | live, Undo in the notification (ADR 028) | same | same |

Only the user loosens Self-improvement, and only by hand in Settings. No tool, plugin, patch or page tool can raise
it. The Settings page offers Orb one page tool, `lower_self_improvement` (`off` or `ask`), so the user can rein Orb in
by voice ("stop changing yourself"); it refuses any value above the current level.

## 3. What Orb never changes

These are the protected core. No plugin, patch, prompt fragment, hook or tool reaches them:

- `orb.approval`: the permission ceiling, grant lifetimes, the approval policy, and the rule that approvals live in the
  Feed;
- `orb.plugins`: the plugin host, the checker, the hot swap, permission grants (only the user grants), and
  `plugins/state.json` and `.archive/`;
- `orb.evals`: the evaluator, the frozen suite and how a candidate is scored. A candidate cannot add cases to the
  frozen suite or change their expectations. The suite is compiled into orbd (33 cases: routing, tool calls, reply
  length, refusals of protected changes, Feed-only approvals, language), so a new frozen case is a change to Orb's
  source, never a file a plugin or a proposal can write. Every case is graded by code (tool name and arguments, reply
  length, required words, a view's validity); the model only plays the candidate, so no reply can talk a grader into
  a pass;
- the history of changes, which is append-only: Undo adds a change, it never deletes one;
- the Self-improvement setting and quiet hours;
- secrets: a plugin names a Keychain entry, it never reads the Keychain itself.

This list is the answer to objective hacking. A self-modifying system that can edit its judge will learn to please
the judge; Orb's judge is outside the reach of what it changes.

## 4. Signals

orbd keeps these per voice session and per day, from events it already records. They score candidates on replayed
turns and drive the watch window:

| Signal | From | Better is |
| --- | --- | --- |
| Correction rate | explicit model judgments on completed turns, excluding unknowns | lower |
| Barge-in rate | interruptions per Orb reply | lower |
| Reply length | characters per spoken reply | closer to the stage length |
| Time to first audio | voice latency | lower |
| Tool-call validity | reported calls with valid results and no top-level failure, excluding screen and computer tools | higher |
| Branch success | goal branches done vs failed or cancelled | higher |
| Surface check pass rate | `orb-check` first-try pass rate of posts and goals | higher |
| Plugin health | failures per plugin per day | lower |

A regression in the watch window is a change of more than 20% for the worse in the target signal over at least 10
samples, or any plugin health failure that marks it `failed`.

## 5. Limits

- **Prompts change by deltas, never by rewrite.** A prompt fragment is a list of bullets, each with an id. A
  generation adds, edits or drops bullets; merging is deterministic, and a candidate that replaces a whole fragment
  fails the check. Agentic Context Engineering shows why: a free rewrite collapsed an 18,282-token playbook to 122
  tokens and lost nine points. Each bullet keeps helpful/harmful counts from real corrections, stored on the
  generation, not in the prompt; a bullet is dropped only when its harmful count passes a host-owned bar, and that
  drop is itself a generation.
- **No single score to maximise.** A candidate must not regress any frozen case and must hold the latency budget;
  routing accuracy and tool-call validity are the quality scores; the correction rate is the online score. When two
  trade off, the Feed shows both and the user chooses. The Darwin Gödel Machine reached a perfect score by deleting
  its own hallucination detector; Orb's judge stays outside what a candidate can touch (§3).
- **No public benchmark as fitness.** SWE-bench, Terminal-Bench and AppWorld grade the coding agent Orb delegates
  to, not Orb, and running them on every proposal would hand the proposer the test set. A user-started run against a
  mounted agent is a diagnostic only.
- **One candidate, one evaluation, one Feed post.** No overnight population search: the archive is for the user
  and for rollback, not a pool Orb samples while nobody watches.
- **Not from a proactive turn.** While any task a trigger or monitor opened is running, no proposal goes out (the
  tools cannot tell which task called them, so the rule fails closed). A proactive turn may draft, never promote; the
  voice agent may hand a draft to the
  Main Agent but cannot turn a plugin on (ADR 013 already bars `write` page tools from proactive turns).

- At most three proposals on Orb's own initiative per day, one draft per plugin at a time, three repair rounds per
  draft.
- An evaluation run is capped at 60 cases and 5 minutes; a candidate that cannot be judged in that budget is not
  proposed.
- Orb never proposes the same change twice after a **Not now** unless the evidence changed, as with offers (ADR 012).

## 6. Tools

| Tool | Who | Does |
| --- | --- | --- |
| `plugin_list`, `plugin_view` | voice agent, Main Agent | What is installed, a plugin's manifest, files, generations and scores |
| `plugin_spec` | Main Agent, workers (`orb_plugin_spec` over MCP) | The sections of this spec a writer needs |
| `plugin_write` | Main Agent | Writes or patches one file in a draft |
| `plugin_check` | Main Agent, workers (`orb_plugin_check` over MCP) | Checks a draft or a plugin |
| `plugin_eval` | Main Agent | Evaluates a draft against the live baseline |
| `plugin_propose` | Main Agent | Posts the proposal (or, under `auto`, ships it) |
| `plugin_reload`, `plugin_rollback`, `plugin_enable` | voice agent (page tools on Plugins) | As the user would from the Plugins page |

The voice agent stays a fast talker: it hands self-improvement to the Main Agent as a goal ("improve how I answer
short questions"), says one sentence, and returns to listening.
