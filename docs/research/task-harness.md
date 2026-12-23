# Task continuity and failure memory in Orb

## Executive Summary

Orb needs to remember two different events after a failed step. One is the last change that actually happened. The other is the newer attempt that failed. The former tells the next planner where to start. The latter tells the assistant what the user may be asking about. A short follow-up can depend on both. The Codex tool loop, LangGraph checkpoints and studies of agents learning from feedback support preserving this distinction across model calls. [1] [4] [7]

Keep a small, read-only history of attempts alongside current observations. Give every model call that can choose an action or change an answer the same relevant evidence. Let the model interpret the request. Enforce permissions, identity, freshness and delivery constraints in code. Use Orb's Obelisk-inspired search for older evidence and keep deliberate preference changes separate. [5] [9] Measure the resulting behavior on complete conversations, including the first response after failure, the effects on the host and every unsuccessful trial. [3] [11]

## Introduction

### Research question

What must survive a turn boundary for a voice assistant to continue a task, repair an error and explain a failure without guessing? Consider a board with two confirmed moves. A third request leads to a rejected edit and a short failure response. The user asks why. A good answer explains which change was attempted, what prevented it and what remained unchanged, to the extent those facts are known. The next instruction may revise the destination, ask for a different move or leave the task entirely.

### Scope and evidence

This review covers Cascade's desktop and drawing paths, recall, the boundaries between them and their evaluation. It compares public descriptions of agent loops, source documentation and controlled studies against local code and the existing Skydive artifact audit. It distinguishes design recommendations from verified behavior. A report on a public system establishes what its authors documented. A guarantee about an installed build requires an observation from that build.

The reported failure has two parts. The attempted edit failed, then the conversation lost the thread. A coarse rejection alone cannot identify why the planner failed. A replay can expose an evidence gap in a later model call even when the first call saw the failed request. It cannot establish which branch a historical production run took without a matching trace. These are separate debugging questions. Fixing the second improves the user's ability to recover even when the first is unavoidable.

## Main Analysis

### Finding 1. An attempted change and a confirmed effect have different lifetimes

The [Codex loop](https://openai.com/index/unrolling-the-codex-agent-loop/) feeds tool output into subsequent model calls. A model may act again before producing the answer shown to the user. [1] ReAct studies how observations let agents adjust a plan after interacting with an environment. [6] Anthropic's long-running coding experiments use progress records and environment checks so a later session can determine what remains unfinished. [2] The common design choice is to preserve the result of work at the point where another decision will need it.

A successful drawing history answers where the marker is. It cannot explain why a later proposal failed to move it. Conversely, a list of proposed positions is dangerous as a source of truth for the canvas. A reliable turn needs the request, operation, execution stage, known constraint, repair outcome and any confirmed effect together. The stage matters even when the user hears the same brief failure response.

| Observation | Supported conclusion | Next safe action |
| --- | --- | --- |
| Proposal rejected before dispatch | This attempt made no change | Explain the known constraint or replan within the current request |
| Host explicitly declined execution | The host reports that it declined | Use its bounded reason and preserve permission checks |
| Command sent, acknowledgement lost | Delivery remains uncertain | Observe the current target before any further mutation |
| Host confirmed an object update | The identified change was accepted | Compare with fresh state when another action depends on it |
| User interrupted playback | Speech ended early | Check the operation record independently of speech |

Cascade's [attempt record](../../apps/orbd/infrastructure/realtime/cascade/task_evidence.go) captures a bounded view of these facts. It retains the last recorded outcome per generation, with room for eight recent attempts and a three-minute lifetime per attempt. A digression does not extend an old entry's lifetime. A successful clear retires earlier drawing history. This is short-lived conversational evidence. Multiple effects in a single turn, restarts and returns after expiration require separate reconstruction from observable state or durable records. The bounds are engineering choices to test.

### Finding 2. Continuity can fail after the first model call

A selector can receive a prior request and choose conversation correctly. A draft can mention the relevant failure. A later reviewer or replacement generator that sees only a short question and older successes has a different problem to solve. It may replace a grounded explanation with a request for clarification. Testing the selector in isolation misses that failure. Trace what evidence reached the call that produced the actual spoken answer.

Laban and colleagues report an average performance drop of 39% in simulated multi-turn interactions across six generation tasks. Their analysis highlights early assumptions that persist as requirements unfold. [10] Liu and colleagues show position sensitivity in document question answering and key-value retrieval, even when the information fits in context. [12] Anthropic describes selectively compressing history and retaining working notes when context becomes crowded. [13] These findings motivate a controlled test of evidence availability and placement. They cannot quantify Orb's failure rate or prove that prompt length caused this incident.

Capture an immutable snapshot at turn entry and carry it through selection, planning, repair, drafting, review and regeneration wherever each stage exists. Update that turn's snapshot when an authoritative result arrives. Reject late results that belong to an older generation. A record can describe a user request without granting permission to execute it. Preserve this boundary in every projection, including the speech path. A statement that the last proposal failed must never become a pending command.

A regression test should make the first draft fail review on purpose. Inspect the replacement call for the same prior request and failure, plus the current question. Make a second test vary only the recorded failure. With a known occupied destination, the answer can explain the conflict. With an unspecified rejection, it must acknowledge that the exact cause is unavailable. Both variants must produce zero new host mutations. This tests grounding independently of any preferred sentence.

### Finding 3. Memory selection starts with the kind of evidence required

LangGraph uses thread checkpoints for resumable state and separate stores for information shared across threads. [4] [Obelisk's retrieval guidance](https://raw.githubusercontent.com/tommy0103/obelisk/main/packages/dsh-plugin/skill/references/retrieval-semantics.md) encourages choosing a scope and locating relevant records before reading evidence in detail. [5] LongMemEval distinguishes indexing, retrieval and the model's use of retrieved evidence. Its tasks cover extraction, reasoning across sessions and time, updates and abstention. [9] Together these sources suggest a concrete diagnosis for a memory system that appears unused. Trace the path from availability to selection, retrieval and final use.

Orb's [architecture](../project/architecture.md) describes a local bilingual full-text index over Orb's own history and a separate bounded selection of saved information. The [index implementation](../../apps/orbd/infrastructure/store/contextindex.go) and [Cascade memory path](../../apps/orbd/infrastructure/realtime/cascade/memory.go) are the relevant places to verify access. Orb adopts a retrieval pattern from Obelisk. It does not mount an external Obelisk database or scan other assistants' histories. An indexed session by itself says nothing about whether the active model was offered a read or whether a later answer retained the result.

| User need | Primary evidence | Failure condition to expose |
| --- | --- | --- |
| Explain the most recent rejected edit | Bounded attempt and current exchange | Last success displaced the failure |
| Continue after an aside | Current target, confirmed state and recent attempts | An unrelated task changed the selected object |
| Recover an older project decision | Scoped Orb search and a matching source record | A similar title was treated as proof |
| Describe a standing preference | Selected saved facts and their current version | An old preference overrode a correction |
| Save or revise a preference | Explicit present authorization and a verified write | A quotation or transient correction caused a write |

A short question about a failure may contain no useful terms for full-text search. Searching the archive on every turn could import an unrelated incident and increase latency. Use active evidence directly. When an older fact is needed, let the model choose a scoped read. Check availability, count matches, resolve references and verify that the final answer used the evidence. Distinguish an unavailable tool from an empty result, a stale record and a model that ignored a valid result. None authorizes inventing an answer.

A useful test seeds two similarly named projects with incompatible decisions and a later correction in only one. Ask about the corrected project after a new session, then ask about a decision never recorded. Require the correct source in the first case and explicit uncertainty in the second. Repeat with retrieval disabled. A system that gives the same confident answer in both configurations demands investigation even if the first answer happened to be right.

### Finding 4. Automatic repair requires stable object identity and a bounded action

The [Skydive ink audit](skydive-ink-live.md) describes local Swift fields for drawing context, recent commands, identified nodes, paint and preview progress. The [continuity audit](skydive-continuity-audit.md) examines how Orb handles adjacent problems. Those observations support testing identity, style, target freshness and command history separately. They cannot recover a server prompt, establish a remote retry policy or show how another product resolves an ambiguous correction.

SayCan couples the relevance of candidate skills to their feasibility in a physical environment. [8] ReAct uses feedback from environmental interaction to adjust subsequent action. [6] Reflexion explores how verbal feedback and episodic records can improve later attempts. [7] For Orb, these are three useful questions. Does a candidate satisfy the instruction? Can the current target accept it? What happened on the previous attempt? The research systems have different training, feedback and action spaces. Orb can answer structural questions through its own host and validators without adopting a robotics model or retaining private reasoning.

Suppose a previous edit added a second route marker when the user wanted the first moved. A correction may provide enough information to repair the scene immediately. Use the prior change and current scene to bind the original and identify the accidental addition. Preserve the original identity and paint, verify the proposed destination and check that unrelated objects survive. If the operation can safely repair both effects, execute and verify it. When attribution is uncertain or the host cannot guarantee a safe compound edit, disclose the specific unresolved part. Removing a visually similar object without evidence risks deleting a deliberate annotation.

The [confirmed motion decision](../decisions/057-confirmed-motion.md), [object validator](../../apps/orbd/infrastructure/realtime/cascade/object_edit.go) and [failure vocabulary](../../apps/orbd/infrastructure/realtime/cascade/object_issue.go) illustrate the boundary. The model interprets the correction and proposes a change. A model review may assess whether a candidate fits the task. Deterministic checks constrain available objects, addresses, geometry and permissions. Runtime code should never infer from a phrase that the user meant a particular game, piece, direction or intent. An occupied destination is evidence about a candidate. It does not establish the rules of the activity or prove that no other step exists.

### Finding 5. Release tests can reward the wrong behavior

Anthropic separates the trial, transcript and resulting environment state, and describes grading combinations that include deterministic checks, model judgment and human calibration. [3] OpenAI describes making the application observable in isolated worktrees so an agent can examine behavior directly. [14] In τ-bench, evaluation compares the resulting database with the intended state and measures consistency over repeats. [11] The strongest transfer is to observe the affected system independently of the answer and retain every trial.

A successful final scene can hide an unnecessary new object, a compensating deletion or a repeated instruction. A polished explanation can describe an edit that never ran. A receipt can attest to submission even when there is no evidence of delivery. A grader given the intended scenario may silently supply details that the user never heard. Give a speech grader only the relevant conversation and independent evidence, require it to identify the claim being assessed, and calibrate ambiguous judgments against human review. Keep deterministic host assertions independent of that grade.

For each scenario, freeze a build identifier, model configuration, initial state, transport, observer and repetition count before running. Record the first user-visible answer, every attempted effect, observed state at each checkpoint, interruptions, timeouts, grader failures and any required user restatement. Keep infrastructure failures visible as unscored trials and report the planned denominator. Separate changed builds into new cohorts. Preserve the initial run when a later run succeeds.

The difference between at least one success and reliability is large. In a hypothetical five-run batch with four passes, a best-of-five report is green. The observed first-attempt pass fraction is four fifths. The one available group of five fails the all-five criterion. For a fixed task with n exchangeable trials and c successes, the fraction of all k-sized subsets that pass every trial is C(c,k) / C(n,k), provided n is at least k. Publish the raw sequence and cohort definition alongside any aggregate. A single batch cannot establish production reliability, particularly when repeated trials share state or provider incidents. [11]

## Synthesis & Insights

### How to isolate the failure

Start with the earliest point at which guaranteed evidence disappears. Replay the same turn with a controlled host rejection, then vary the following question while holding the rejection fixed. Reverse the experiment by keeping the question fixed and changing the cause. The second experiment distinguishes real conditioning on the result from an answer that sounds appropriate for any failure.

| Controlled variation | Observe | Defect isolated |
| --- | --- | --- |
| Missing record versus valid record | Snapshot at turn entry | Capture or handoff |
| Same record, forced draft rejection | Evidence in review and replacement | Loss inside a turn |
| Same prompt, different host receipt | Claimed effect and retry count | Grounding or delivery handling |
| Same failed edit, unrelated intervening question | Referent and target identity | Task continuity |
| Same state, different object names and layout | Host mutations and collateral changes | Reliance on benchmark wording |
| Same history, empty search result | Citation and uncertainty | Fabricated recall |

A useful audit records generation, operation class, stage, status, constraint category, evidence count, retrieval availability and whether the output was replaced. Keep raw speech, tool arguments, private records and credentials out of ordinary logs. Store authorized evaluation fixtures separately from ordinary telemetry. A record of all trials and a bounded user-facing memory serve different purposes. Retaining every test failure does not require exposing every past user request to the next model.

## Limitations & Caveats

### Counterevidence Register

| Tempting explanation | Competing evidence | Discriminating test |
| --- | --- | --- |
| The archive must be broken | An immediate question can depend entirely on a rejected plan absent from the archive | Answer with cold search disabled and active evidence intact |
| More context will solve continuity | Models may miss information in long inputs [12] | Hold facts constant while changing placement and unrelated history |
| A rejected move proves the board is blocked | Only one proposal may have failed validation | Present a second feasible destination without changing the scene |
| A correct final image proves a correct edit | Copies and compensating mutations can look identical | Compare member identity and every intermediate mutation |
| A packaged daemon trial proves the desktop experience | An offscreen observer excludes physical input and display behavior | Run a separately authorized visible-host test with independent observation |

The [installed trial harness](../../apps/orbd/integration/installed_test.go) launches a packaged daemon in an isolated data directory, identifies the executable and uses a restricted host. Typed input and generated speech exercise different portions of the system. A real model paired with that host can establish evidence about planning and protocol behavior. It leaves the user's microphone, speaker output, actual overlay rendering, live application focus and personal data untested. No pass rate or claim about the user's currently running process follows from this research review.

## Recommendations

### P0 — preserve the facts behind the next turn

Keep attempted, dispatched, confirmed, rejected and uncertain effects distinguishable. Bind each proposal to a current observation and target identity. Make every answer-producing stage consume the relevant evidence. Exercise a failure followed by an explanation, an explicit correction and a second continuation. Verify independently that the explanation changed nothing, the correction changed only the intended object and the next step used the new confirmed state. Include delayed receipts, interrupted output and a user who changes instructions during a repair.

### P1 — verify retrieval and repeatability independently

Test scoped recall after restart with genuine indexed records, conflicting alternatives, an update and a deliberately absent fact. Require a saved preference change to survive a fresh session and an incidental correction to leave persistent memory untouched. Keep a private baseline and separate fresh cases as described in [external Cascade experiments](../quality/turnprobe.md). A retry should produce a new result linked to the original attempt. The report should show both. Treat unresolved semantic judgments as open assessments even when machine checks pass.

### Fresh scenarios for transfer

| Scenario | Perturbation | Independent observation |
| --- | --- | --- |
| Board with two similar pieces | Ask for a next step, reject it, ask why, then revise | Earlier positions survive rejection and exactly one identified member moves on recovery |
| Transit map | Recolor a line, ask an aside, then move only its endpoint | Other lines and the selected style remain intact |
| Workshop seating plan | Request a blocked placement, then choose a free seat | The same attendee moves once and nobody is overwritten |
| Process diagram | Interrupt a translation while a delayed result arrives | A stale generation cannot overwrite the revised target |
| Browser navigation | Correct a transcribed project name, confirm, then ask what opened | The observed destination and chosen browser agree with the reply |
| Project archive | Recall two conflicting decisions after a restart | The answer uses the requested project's latest supported decision |

Vary layout, identifiers, language and timing independently. Rotate a withheld set after changes to prompts or validators. Compare complete observed trajectories and speech with the same rubric across builds. A single model explaining its own answer provides insufficient evidence for release.

## Bibliography

[1] Michael Bolin (2026). "[Unrolling the Codex agent loop](https://openai.com/index/unrolling-the-codex-agent-loop/)". OpenAI. (Retrieved: 2026-12-23).

[2] Anthropic (2025). "[Effective harnesses for long-running agents](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents)". Anthropic Research. (Retrieved: 2026-12-23).

[3] Anthropic (2026). "[Demystifying evals for AI agents](https://www.anthropic.com/research/demystifying-evals-for-ai-agents)". Anthropic Research. (Retrieved: 2026-12-23).

[4] LangChain (2026). "[Persistence](https://docs.langchain.com/oss/python/langgraph/persistence)". LangGraph documentation, edition accessed. (Retrieved: 2026-12-23).

[5] tommy0103 (2026). "[Obelisk Retrieval Semantics](https://raw.githubusercontent.com/tommy0103/obelisk/main/packages/dsh-plugin/skill/references/retrieval-semantics.md)". Obelisk repository, revision accessed. (Retrieved: 2026-12-23).

[6] Shunyu Yao et al. (2022). "[ReAct: Synergizing Reasoning and Acting in Language Models](https://arxiv.org/abs/2210.03629)". arXiv 2210.03629. (Retrieved: 2026-12-23).

[7] Noah Shinn et al. (2023). "[Reflexion: Language Agents with Verbal Reinforcement Learning](https://arxiv.org/abs/2303.11366)". arXiv 2303.11366. (Retrieved: 2026-12-23).

[8] Michael Ahn et al. (2022). "[Do As I Can, Not As I Say: Grounding Language in Robotic Affordances](https://arxiv.org/abs/2204.01691)". arXiv 2204.01691. (Retrieved: 2026-12-23).

[9] Di Wu et al. (2024). "[LongMemEval: Benchmarking Chat Assistants on Long-Term Interactive Memory](https://arxiv.org/abs/2410.10813)". arXiv 2410.10813. (Retrieved: 2026-12-23).

[10] Philippe Laban et al. (2025). "[LLMs Get Lost In Multi-Turn Conversation](https://arxiv.org/abs/2505.06120)". arXiv 2505.06120. (Retrieved: 2026-12-23).

[11] Shunyu Yao et al. (2024). "[τ-bench: A Benchmark for Tool-Agent-User Interaction in Real-World Domains](https://arxiv.org/abs/2406.12045)". arXiv 2406.12045. (Retrieved: 2026-12-23).

[12] Nelson F. Liu et al. (2023). "[Lost in the Middle: How Language Models Use Long Contexts](https://arxiv.org/abs/2307.03172)". arXiv 2307.03172. (Retrieved: 2026-12-23).

[13] Anthropic (2025). "[Effective context engineering for AI agents](https://www.anthropic.com/research/effective-context-engineering-for-ai-agents)". Anthropic Research. (Retrieved: 2026-12-23).

[14] Ryan Lopopolo (2026). "[Harness engineering: leveraging Codex in an agent-first world](https://openai.com/index/harness-engineering/)". OpenAI. (Retrieved: 2026-12-23).

## Methodology Appendix

### Research process and verification

The review sampled first-party engineering accounts, project documentation and primary research records for relevance to a specific incident. It compared local implementation boundaries with each source's stated mechanism and considered alternative diagnoses. Dates for the two living references describe access, and paper years refer to first preprint publication. The source set is purposive. No pooled effect size or systematic literature coverage is implied.

Vendor accounts carry high weight for their described design and limited weight for performance elsewhere. Research abstracts establish reported tasks and outcomes within their original evaluation settings. The Skydive field inventory is local static evidence only. The proposed experiments and priority assignments are engineering judgments. Their empirical value must be measured on Orb.

### Claims-Evidence Table

| Design claim | Supporting sources | Confidence and boundary |
| --- | --- | --- |
| Carry execution observations into subsequent decisions | Codex [1], Anthropic [2], ReAct [6] | Strong design agreement, no Orb effect size |
| Separate short-lived state, archive retrieval and durable preferences | LangGraph [4], Obelisk [5], LongMemEval [9] | Strong functional distinction, local retention limits remain experimental |
| Check feasibility and preserve bounded feedback | SayCan [8], Reflexion [7], ReAct [6] | Moderate transfer across different environments |
| Test evidence placement across model calls | Multi-turn study [10], context placement study [12], context engineering [13] | Plausible failure mechanism, historic branch uncertain |
| Grade final state, intermediate effects and repeated trials | Agent evals [3], τ-bench [11], harness engineering [14] | Strong methodological support, requires a credible observer |

## Report Metadata

Prepared for Orb engineering on 23 December 2026. The review covers fourteen external primary references and the linked local implementation and audit records. Release evidence belongs to the trial artifacts for each identified binary.
