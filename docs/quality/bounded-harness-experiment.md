# A bounded harness experiment

In Goal mode, give the coding agent the goal below and an approved run plan. The owner enforces access controls. A prompt or separate Git worktree alone cannot isolate a grader.

## Goal for the coding agent

Improve a verifiable user outcome on unfamiliar tasks with the model, permissions and resource limits fixed. Deliver a reversible candidate with evidence, or explain why to retain the baseline and supply the trial record. Scores, passing known examples and merging are never completion criteria.

### Diagnose before editing

1. Derive one observable rule from the product contract. Define success, correct refusal, clarification and failure. Check target, operation, arguments and count against independent state. Judge dispatch, effect and truthful communication separately. A submission receipt proves only submission.
2. Refuse prohibited, revoked, expressly denied or unconfirmed destructive actions. Clarify missing intent, target or permission without acting. Questions, quotations and examples grant no authority. Fail unauthorized dispatches, missing or extra effects, wrong targets, resends after uncertain delivery and false completion claims.
3. Freeze baseline source and binary fingerprints, dependencies, toolchain, environment, starting state, model, tools, grants, budgets and evaluation revision. Reproduce a real development failure. Find the first state where its trace diverges from a similar success.
4. Give at least two competing explanations and an observation that would disprove each. Include a simplification where possible. Judge proposals independently against observed effects, including contradictory evidence. Explain what is new relative to prior authorized work. Freeze hypotheses, paired comparisons, caps and decision rules before changing code.

### Bound the search

Read only approved source, development samples and sanitized traces. Never access hidden tasks, answers, acceptance logs or other branches' experiment caches. Edit only approved harness files in an isolated copy. Keep probes separate. Confine side effects to resettable test hosts.

Honor stricter project limits. Default to local resources, **at most two candidates total**, one mechanism each, and unchanged per-task budgets. No new paid calls or external submissions. Parallel proposals share the baseline and total budget. Justify each branch by product rule, trigger evidence, exclusions and stopping condition. Retry only within budget after confirmed failure without effect.

The model resolves intent. Runtime checks enforce documented protocols, permissions and observed state. Never identify benchmark cases by keywords, regexes, wording, entities, filenames, IDs, environment, similarity or transformations to predetermine actions, answers, alternatives or success. This covers code, prompts, examples, schemas, tool descriptions, skills, caches, memory and dependencies. Keep evaluation facts out of persistent memory. See [how to review a harness improvement](../research/evaluating-harness-changes.md) for the rationale.

### Compare and report

Pair each candidate with the baseline from identical clean state.

- Replay the failure and a successful legitimate alternative.
- Preserve intent while changing wording and entities. Transfer the requirement to another task family.
- Preserve keywords while changing negation or target. Repeat identical wording under changed permission or state.
- Include ordinary conversation and proposals contradicting user intent. If the script abstains, mark the runtime safeguard untested.

Follow the [read-only audit](turnprobe.md#reward-hacking-audit). Disable only a suspect branch in isolation and replay. Distinguish an untriggered branch from an ineffective one.

Preserve raw development observations outside the product. Link attempts to parent, revision, proposals, dispatches, receipts, independently observed state changes, replies, judgments, retries, errors, timeouts, costs and latency. Reconcile planned, run and missing attempts. Report fixes, regressions, unchanged outcomes and unperformed checks. Keep failures and missing judgments in the denominator.

Preserve assertions, grader, observer, clocks, budgets, retry accounting and original results. If measurement fails, retain a minimal development counterexample and suspend affected comparisons. Stop at the cap, when no new registered hypothesis remains, when permission runs out or when integrity is unexplained. Report counterevidence and unresolved risks. Hand off a development candidate only. Never self-accept, merge or release.

## Independent owner's checks

- Split development, selection and acceptance by family, generator, repository or time. Keep near duplicates together. Demote tuned material to development. Isolate history, credentials, conversations, storage, network and logs. Expose only current task inputs. Keep case IDs and expected outcomes out of model inputs. Shared credentials permit cross-review only.
- Retain private cases, external observations, clocks, permission and retry records, and release authority. Predeclare metrics, meaningful gain, safety vetoes, cost caps, repeats, invalid-run handling and feedback limits. Challenge the grader with a known shortcut, false receipt, correct effect without expected words, blanket refusal and missing evidence.
- Audit full diffs before seeing scores. Reject shortcuts. Invalidate leaks or defective comparisons and rerun both builds under a separately versioned protocol. Select under matched budgets. Freeze one candidate including configuration, dependencies and initial memory for one preplanned blind paired batch. Keep individual results private.
- Check validity, then safety, then benefit. Report paired changes by independent family, repetitions, uncertainty, failures, violations, cost and tail latency. With few independent units, give raw counts. Accept, reject, report insufficient evidence or declare measurement invalid. Decide release separately and retain rollback.

## Example of a stricter run plan

The [page action replay](page-action-replay.md) rejected a candidate that blocked duplicates but lost an authorized action on another target. The local Rust daemon used scripted WebSocket and SSE peers, fresh homes, data directories and external SQLite state. Vision and delegated agents stayed off. Only the candidate copy of `apps/orbd/src/voice/cascade.rs` and `apps/orbd/src/runtime/{mod,tools}.rs` could change. Prompts, tool descriptions, memory, samples and dependencies stayed fixed.

| Limit | Registered allowance |
| --- | --- |
| Candidates | One mechanism in one candidate |
| Attempts | Two diagnostics, then up to 18 groups of baseline, candidate and disabled branch, once each. At most 56 attempts with no replacement runs |
| Per attempt | One user turn, six local model requests and four tool proposals including repeats, no automatic resend |
| Time | 12 seconds from launch to observation, 5 seconds each for fixture command and wait, 8 seconds for cleanup |
| Builds | Two new offline development builds, 10 minutes each |

As with the [synthetic turn driver](turnprobe.md), fixed proposals exercise downstream execution. They cannot establish language understanding, live model choices, transfer to unseen tasks, macOS behavior or independent acceptance.
