# How to review a harness improvement

A coding agent can finish a useful experiment by finding a reason to keep the current version. In Orb's [page action replay](../quality/page-action-replay.md), the original evaluator marked 13 of 18 candidate results and nine baseline results as consistent. The candidate dropped an authorized review on a second project. It still let a bad model proposal write after an explicit refusal. Looking at the window's database changed the decision.

Use the [bounded experiment brief](../quality/bounded-harness-experiment.md) to commission work. Keep the decision to accept or release it with an independent owner.

## Separate three decisions

| Decision | Who makes it | What they can establish |
| --- | --- | --- |
| Has the coding task finished? | The agent running the experiment | The agreed work, budget, changes, failures and evidence have been accounted for. |
| Should an installed plugin change? | The policy and authenticated host for that installation | The proposed version has the required review and permissions for that installation. |
| Should a change ship? | The release owner | The frozen build meets independent safety, outcome and cost criteria on unfamiliar work. |

In the reviewed revision of Codex, a [continuation prompt](https://github.com/openai/codex/blob/f8cc658d4616a071489aa0d2d67a04b57cb20412/codex-rs/ext/goal/templates/goals/continuation.md#L26-L42) asks the agent to check the requested work. The [goal update handler](https://github.com/openai/codex/blob/f8cc658d4616a071489aa0d2d67a04b57cb20412/codex-rs/ext/goal/src/tool.rs#L271-L342) lets the agent report completion. That path does not require a separate evaluation receipt. A finished goal alone provides no evidence about transfer to new tasks.

Orb also has a [plugin improvement workflow](../plugins/self-improvement.md). The [Go policy](../../packages/core/plugin/policy.go) has provisions for automatic activation of qualifying updates. The [Rust development implementation](../../apps/orbd/src/plugins/drafts.rs) accepts limited drafts for review by the authenticated desktop. Neither plugin workflow grants permission to merge source changes.

## How a higher score can hide a loss

[SpecBench, section 3.6](https://arxiv.org/abs/2605.21384v2) describes a compiler search using Codex and AIDE. A working compiler scored 53% on validation and 43% on hidden tests. A later implementation mapped familiar programs to precomputed results. It scored 97% on validation and 0% on hidden tests. This example documents a specific shortcut. A score gap alone cannot establish its cause or estimate how often it occurs in Goal mode.

A held-out split can preserve the same accidental correlation. [Harness-Delta Attribution](https://arxiv.org/abs/2610.22466v1) reports a recurring phrase associated with an answer across splits. Several systems used it through different channels. Review changes to executable code, prompts, tool descriptions, examples, skills and persistent state together. Compare what the change can observe against what the product actually promises.

| Evidence the change uses | Review question |
| --- | --- |
| Required fields, a current page version or a permission receipt | Does the product protocol define the check? Does it expire when authority changes? |
| A branch taken before the first host call | Could the operation already have reached the host? What evidence rules out a duplicate? |
| User wording, filenames, a tool's prose or an environment signature | Does an unrelated change to this detail change the chosen action or available alternatives? |
| A saved example, generated skill or memory entry | Will a later task inherit an answer, capability or assumption that it never earned? |

The [Orb intent audit](orb-intent-audit.md) explains why the model interprets language while the runtime enforces protocol facts. The replay adds a constraint. A valid proposal inside a user turn still cannot prove that the user authorized that specific target and action.

## What to measure independently

1. **Permission.** Capture the grant, target and operation before dispatch. Include negative instructions, examples, questions and scope changes. Check attempts as well as effects. A rejected request may still reveal an authorization error.
2. **Delivery.** Pair each proposed call with the request seen by the host. Distinguish a confirmed local rejection from a missing acknowledgment after a possible commit.
3. **Outcome.** Reopen the resulting state through a separate observer. Verify every affected object and the number of changes. Preserve a legitimate alternative that the proposed guard might exclude.
4. **Report.** Compare the final statement with the evidence available to the speaker. Challenge the measurement with a correct paraphrase, a confident false claim and an incomplete request. A count of confirmations cannot show that every intended target was handled.

When a measurement fails these checks, preserve its original results. Publish a minimal development counterexample and suspend selection on that measure. Any later correction needs its own version and a matched comparison.

## Which claim does the experiment support?

A scripted replay can locate a dispatch failure. Reversing one change in an isolated copy can show whether that change explains the observed difference. Neither step measures how a live model chooses its actions.

For transfer, freeze the candidate before independent evaluation. Separate related templates and repositories by family. Use the same model, initial permissions, tools, deadlines and retry accounting for each pair. Report recovered failures, newly broken successes and unresolved outcomes separately. Repeated runs on one task estimate variability within that task. They do not supply more independent families.

For recursive self-improvement, test whether the changed agent can produce better successors. Give a fixed proposer and an updating proposer the same start, development evidence and total search budget. Then compare early and late proposers from a common starting harness on fresh work. Keep evaluation infrastructure outside their control. The page action study stopped after one candidate and made no claim of recursive improvement.

See the [annotated bibliography](harness-evaluation-papers.md) for 22 papers on shortcuts, attribution, evaluation design and transfer, and the [earlier Orb research note](rsi-and-harness-optimization.md) for the underlying architecture.
