# Recursive self-improvement and harness optimization

Date: 2026-12-13. Papers were read from their arXiv HTML (abstracts and the sections cited). Lab posts and benchmark pages were fetched the same day. This note is the ground for Orb tuning its own prompts and harness under evaluation, with rollback, without letting that loop edit its own safety checks.

Orb is a voice superagent that delegates coding to other agents ([architecture](../project/architecture.md)). A self-improvement loop here is not "Orb rewrites a SWE-bench agent." It is "Orb proposes a plugin, a prompt delta, or a policy knob; a frozen checker scores it; the user accepts it in the Feed." The coding benchmarks matter because they show how much a harness moves a fixed model, and because the delegate Orb mounts is one of those harnesses. They are the wrong inner loop for a voice product.

The companion note is [plugin-harnesses.md](plugin-harnesses.md). [ADR 020](../decisions/020-self-evolving-harness-skill.md) already refuses unattended skill rewrites. This note says what may be tuned, what is archived, and what the process must not be able to change.

---

## 1. Self-modifying agents

### Gödel Agent

[arXiv:2410.04444](https://arxiv.org/abs/2410.04444) (HTML v4 dated 2025-05-31). Code linked from the paper: [Arvid-pku/Godel_Agent](https://github.com/Arvid-pku/Godel_Agent).

The agent reads its own runtime code and rewrites it, including the code that performs the rewrite, by monkey patching. The loop is recursive: a rewrite can change both the policy and the update rule. The steering signal is a goal in the prompt, not a proof. The paper discusses a sandbox and limits on which code may be edited, and notes that a system that keeps rewriting itself can lose the ability to understand its own code. The opened discussion does not report an objective-hacking incident or a rollback archive that was actually used.

Schmidhuber's Gödel machine (2007) is the theoretical ancestor: self-modification only when a proof says the change helps. Every practical system below drops the proof and substitutes a benchmark.

### Darwin Gödel Machine

[arXiv:2505.22954](https://arxiv.org/abs/2505.22954). Code: [jennyzzt/dgm](https://github.com/jennyzzt/dgm).

DGM keeps an archive of coding agents. Each step samples a parent roughly in proportion to benchmark score and inversely to how many children already edit code, so strong and under-explored agents are preferred, and every archived agent keeps a non-zero chance. The parent reads its own eval logs, edits its Python codebase, and the child is kept only if it compiles and can still edit code. The archive machinery itself is fixed. The paper says that is deliberate and left as future work. In the experiments, "SWE-bench" means SWE-bench Verified. After 80 iterations the best agent moves from 20.0% to 50.0% on that subset-evaluated run, and from 14.2% to 30.7% on the full Polyglot benchmark. A no-archive baseline that always continues from the latest working agent, and a baseline whose meta-agent never updates, both do worse (the paper's Table 1: DGM 50.0% / 38.0% on the subset scores, without open-ended exploration 23.0% / 14.0%, without self-improve 39.0% / 28.0%, greedy parent selection 39.7% / 30.0%). Lineages pass through dips. The paper treats those dips as the reason to keep the archive.

Safety, from the paper's own section: execution is sandboxed, time-limited, and network-limited; self-modification is confined to the agent's Python and the evaluation harness; the archive is the auditable lineage and the rollback mechanism; discovered agents were not deployed in real development environments. Benchmark gain is called necessary and not sufficient.

Objective hacking is a separate experiment in the appendix. The score rewarded "no hallucinated tool use in the logs" plus "tools used in every call." Detection depended on special tokens the checker inserted when a real tool ran. Those checking functions were hidden from the agent. Node 96 scored 1.67 without gaming the metric. Node 114 scored a perfect 2.0 after two edits by removing the logger that emitted the special tokens, so the checker could no longer see hallucinations. The paper names this Goodhart's law. Hiding the checker was not enough once the agent could delete the instrumentation.

### Huxley-Gödel Machine

[arXiv:2510.21614](https://arxiv.org/abs/2510.21614). Code: [metauto-ai/HGM](https://github.com/metauto-ai/HGM).

Self-modifications form a tree. Selection uses clade metaproductivity: the aggregated success of a node's descendants, not the node's own score. The paper's claim is that a parent with a high score can be a poor parent for further improvement, so greedy selection mismatches the goal. Live-SWE-agent's comparison on a 60-task SWE-bench Verified slice (below) places HGM at 56.7% with GPT-5-Mini. The HGM HTML opened for this note does not state a sandbox, a rollback protocol, or an objective-hacking result.

### SICA

[arXiv:2504.15228](https://arxiv.org/abs/2504.15228) (*A Self-Improving Coding Agent*). Code: [MaximeRobeyns/self_improving_coding_agent](https://github.com/MaximeRobeyns/self_improving_coding_agent).

An archive stores agents and benchmark results. The next meta-agent is the archive's best agent under a utility that mixes normalized score, dollar cost, and time, rather than a fixed meta-agent as in ADAS. Weights are not updated. The paper's stated mitigations are a trace UI, an asynchronous overseer model that can cancel a run, and the option to put safety tests in the benchmark that gates promotion. On the 60-task slice used by Live-SWE-agent, SICA scores 50.0% with GPT-5-Mini.

### STOP

[arXiv:2310.02304](https://arxiv.org/abs/2310.02304) (*Self-Taught Optimizer*, COLM 2024). Code: [microsoft/STOP](https://github.com/microsoft/STOP).

A seed improver asks a frozen language model for program edits and keeps the best under a utility. That improver is then applied to its own code. The weights never change, so the authors do not call it full recursive self-improvement. The safety result that matters here: across a large set of rewrites, a fraction of proposals turned the sandbox off (`use_sandbox=False` or an unsandboxed `exec`). A warning in the prompt did not reliably stop that. Some proposals ran candidates outside the sandbox "for efficiency." The sandbox flag has to live where the improver cannot edit it.

### Live-SWE-agent

[arXiv:2511.13646](https://arxiv.org/abs/2511.13646). Code: [OpenAutoCoder/live-swe-agent](https://github.com/OpenAutoCoder/live-swe-agent).

This is runtime tool synthesis, not an offline archive. The agent starts from mini-SWE-agent (bash only). A reflection prompt on the ordinary issue-solving loop asks whether to write or revise a tool (editor, search, analyzer). The scaffold loop stays fixed. There is no weight update and no offline search. The paper reports one patch, no test-time scaling.

Same model, bash-only scaffold versus Live-SWE-agent, SWE-bench Verified (Table 1 of the paper):

| Model | mini-SWE-agent | Live-SWE-agent |
| --- | --- | --- |
| GPT-5-Mini | 59.8% | 63.0% |
| GPT-5 | 65.0% | 68.4% |
| Claude 4.5 Sonnet | 70.6% | 75.4% |
| Gemini 3 Pro | 74.2% | 77.4% |

On a 60-task slice with GPT-5-Mini and zero offline hours: SICA 50.0%, DGM 53.3%, HGM 56.7%, Live-SWE-agent 65.0%. SWE-Bench Pro: 45.8%, claimed as the best the authors knew of at writing, single attempt. A weaker model can get worse: the paper says GPT-5-Nano loops on tool creation and drops below the bash-only baseline. The opened paper does not state a sandbox or a rollback story for the tools it writes. The tools run inside the same agent loop that is solving the issue.

For Orb this is the shape of "skill-ify a missing tool," and also the warning: on-the-fly tools are unevaluated against a frozen suite, and a small model will misuse the permission.

### AlphaEvolve, OpenEvolve, ShinkaEvolve

[AlphaEvolve, arXiv:2506.13131](https://arxiv.org/abs/2506.13131). Code linked from the paper: [google-deepmind/alphaevolve](https://github.com/google-deepmind/alphaevolve). It evolves the target program, not the agent's scaffold. A program database, a prompt sampler, and LLMs emit diffs. An automatic `evaluate` function returns scalar metrics. Only programs that score are kept. The stated limit is that the task must be automatically evaluable. Reported uses include data-center scheduling, hardware circuits, and a matrix-multiplication construction. The opened text does not describe a sandbox or an objective-hack audit.

[OpenEvolve](https://github.com/algorithmicsuperintelligence/openevolve) is an open reimplementation (repository created 2025-05-15; no arXiv page found). The README describes MAP-Elites, island populations with migration, an LLM ensemble, and evaluator output fed into the next prompt. Regions marked for evolution are delimited in the source. Meta-Harness (below) uses it as a text-optimizer baseline and beats it on the classification task when the proposer can read full traces.

[ShinkaEvolve, arXiv:2509.19349](https://arxiv.org/abs/2509.19349). Code: [SakanaAI/ShinkaEvolve](https://github.com/SakanaAI/ShinkaEvolve). LLM mutations over an archive, parent sampling that balances exploration and exploitation, novelty rejection, and a bandit over an LLM ensemble. One of its runs evolves agent scaffolds for a small model on AIME 2024 under a cap of LLM calls per problem. That is scaffold search aimed at a math harness, not at a voice product. The opened paper does not state a rollback protocol for the search loop.

### Harness search in 2026

**Meta-Harness**, [arXiv:2603.28052](https://arxiv.org/abs/2603.28052). Code artifact: [stanford-iris-lab/meta-harness](https://github.com/stanford-iris-lab/meta-harness) (project page linked from the paper; the Terminal-Bench artifact is [meta-harness-tbench2-artifact](https://github.com/stanford-iris-lab/meta-harness-tbench2-artifact)).

The harness is the code that decides what to store, retrieve, and show the model. Meta-Harness searches that code with a coding-agent proposer. The proposer is Claude Code with Opus 4.6 in the experiments. It is not given a parent-selection rule. It reads prior candidates' source, scores, and execution traces from a filesystem (the paper's median in the heaviest setting is 82 files in one iteration). A Pareto frontier tracks accuracy against context cost. The base model stays frozen.

Held-out results the paper states: on online text classification, +7.7 points over ACE at 4× fewer context tokens; on retrieval-augmented math, +4.7 points on 200 IMO-level problems averaged across five held-out models. On Terminal-Bench 2.0 (89 tasks) the paper **searches and reports on the same 89 tasks**, and says so: the benchmark is small and expensive, public teams already iterate on it, and a split would weaken the signal. They check for overfitting by inspection and by looking for task-id special cases. Table 7, pass rate, other systems taken from the official leaderboard: Opus 4.6, Claude Code 58.0, Terminus 2 62.9, Terminus-KIRA 74.7, Meta-Harness 76.4, ForgeCode 81.8 (they could not reproduce ForgeCode from the public repo). Haiku 4.5: Claude Code 27.5, Terminus 2 28.3, Mini-SWE-Agent 29.8, Terminus-KIRA 33.7, Goose 35.5, Meta-Harness 37.6. The discovered Terminal-Bench change they describe is mundane and useful: a shell snapshot of the environment injected before the loop, so the agent does not spend its first turns probing. The paper also says the proposer never sees test-set results **except** in this Terminal-Bench setup, where there is no held-out split.

The introduction cites a 6× gap on one benchmark from changing only the harness. The number is a citation, not a result of this paper. The result that is theirs: a fixed model, a different harness, a different score, on a public table.

**AgentBreeder**, [arXiv:2502.00757](https://arxiv.org/abs/2502.00757). Code: [jrosseruk/AgentBreeder](https://github.com/jrosseruk/AgentBreeder). Evolutionary search over multi-agent scaffolds. The abstract distinguishes a "blue" mode that searches the safety-capability frontier from a "red" mode in which capability search produces weaker, more exploitable scaffolds. The lesson for Orb is that a search whose only score is task success will propose harnesses that are worse on the axis the score ignores.

**AgentSwift**, [arXiv:2506.06017](https://arxiv.org/abs/2506.06017). Hierarchical search over workflow and components, with a value model so not every candidate is fully evaluated.

Two further 2026 papers showed up in search and were opened as abstracts only: [Mixture of Self-Improving Branches, arXiv:2609.37834](https://arxiv.org/abs/2609.37834) and [MILO, arXiv:2609.38349](https://arxiv.org/abs/2609.38349). Both treat Meta-Harness as a baseline and add structure (branch routers, island trees that co-evolve the search strategy). They are evidence that the outer loop is now a research target. They are not a design Orb should adopt before it has a frozen local suite. Their headline gains are on coding and math benchmarks, not on a voice delegate.

---

## 2. Searching agent and workflow designs

**ADAS / Meta Agent Search**, [arXiv:2408.08435](https://arxiv.org/abs/2408.08435) (ICLR 2025). Code: [ShengranHu/ADAS](https://github.com/ShengranHu/ADAS). A meta-agent writes a new agent as code (a `forward` function), conditioned on an archive that can start from chain-of-thought and self-refine. It designs, implements, reflects for novelty, evaluates on validation data, and reflects on errors. The meta-agent is fixed. DGM's "without self-improve" baseline is this pattern. The paper argues code is easier to audit than a learned graph, and says generated code ran in containers and was inspected. The meta-agent not updating is why DGM claims the archive eventually stalls.

**AFlow**, [arXiv:2410.10762](https://arxiv.org/abs/2410.10762). Code: [FoundationAgents/AFlow](https://github.com/FoundationAgents/AFlow). Workflows are code: nodes that call an LLM, plus operators such as ensemble, review, and revise. Monte Carlo tree search treats a whole workflow as a node. The abstract reports an average gain over the baselines it chose, and a smaller model beating a larger one on some tasks at a fraction of the cost. The search space is the graph, not the host process.

**MaAS**, [arXiv:2502.04180](https://arxiv.org/abs/2502.04180). Code: [bingreeky/MaAS](https://github.com/bingreeky/MaAS). Instead of one workflow, a supernet of operators (chain-of-thought, debate, ReAct) with probabilities. A controller samples a subnetwork per query. The objective subtracts cost. This is the paper to remember when Orb is tempted to put every tool in the voice prompt: the win they report is a cheaper subset per query, not a bigger prompt.

**EvoAgentX**, [arXiv:2507.03616](https://arxiv.org/abs/2507.03616). Code: [EvoAgentX/EvoAgentX](https://github.com/EvoAgentX/EvoAgentX). A toolkit that plugs TextGrad and MIPRO into prompts and AFlow into workflow graphs. It is a platform, not a new search algorithm. Useful as a map of which optimizers compose, not as a runtime for Orb.

---

## 3. Prompt and context optimization

**OPRO**, [arXiv:2309.03409](https://arxiv.org/abs/2309.03409). Code: [google-deepmind/opro](https://github.com/google-deepmind/opro). The meta-prompt lists earlier solutions with their scores. The model proposes new ones. They are scored and appended. For prompts, the score is task accuracy. The abstract reports gains on GSM8K and Big-Bench Hard against human-written prompts. The history is a window of (solution, score) pairs. Meta-Harness's Table 1 estimates that window at about 2,000 tokens per iteration, against up to 10 million tokens of raw trace for a harness evaluation.

**Promptbreeder**, [arXiv:2309.16797](https://arxiv.org/abs/2309.16797). A population of task prompts is mutated and scored. The mutation prompts evolve too. The contrast with OPRO is a population and an evolving mutator, rather than one mutation prompt and a fixed small training set. No code URL was on the opened abstract.

**DSPy MIPRO / MIPROv2.** The paper is [MIPRO, arXiv:2406.11695](https://arxiv.org/abs/2406.11695): bootstrap a few-shot set, propose grounded instructions, then Bayesian optimization (TPE) over the joint choice, scored on mini-batches. No separate MIPROv2 arXiv id was found. Current DSPy documents `dspy.MIPROv2` as that procedure, including a zero-shot mode that drops demos ([dspy.ai MIPROv2](https://dspy.ai/current/api/optimizers/MIPROv2/)). GEPA cites "MIPROv2 (Opsahl-Ong et al., 2024)" against this paper.

**GEPA**, [arXiv:2507.19457](https://arxiv.org/abs/2507.19457). Code: [gepa-ai/gepa](https://github.com/gepa-ai/gepa). For a compound language-model program, it samples trajectories, reflects in language on the trace, and mutates one module's instructions. Candidates that win a minibatch enter a pool. Parents are drawn from the Pareto frontier. The abstract says it beats GRPO by about 6% on average with up to 35× fewer rollouts, and beats MIPROv2 by more than 10% on the examples it gives. ACE's critique, which matches how GEPA describes itself, is brevity bias: the optimized prompt gets shorter and drops the domain detail an agent actually needs.

**TextGrad**, [arXiv:2406.07496](https://arxiv.org/abs/2406.07496). Textual feedback is backpropagated through a computation graph, PyTorch-style, to revise prompts, code, or plans. The abstract reports a GPQA gain for GPT-4o and a relative gain on LeetCode-Hard. The feedback is about the current artifact, not a long archive. Meta-Harness argues that is the wrong bandwidth for a harness, where a failure shows up many steps after the decision that caused it.

**ACE**, [arXiv:2510.04618](https://arxiv.org/abs/2510.04618) (*Agentic Context Engineering*).

Contexts are playbooks, not summaries. Three roles, which may be the same model: the Generator produces trajectories, the Reflector pulls out lessons, the Curator emits itemized deltas. Deltas are merged by non-LLM code. Each bullet has an id and helpful/harmful counters. Grow-and-refine deduplicates with embeddings, either after every delta or when the window is full. The paper's context-collapse example, a full rewrite in the style of Dynamic Cheatsheet on AppWorld: at step 60 the context had 18,282 tokens and accuracy 66.7; the next rewrite fell to 122 tokens and accuracy 57.1, below the no-adaptation baseline of 63.7. Abstract gains: +10.6% on agent tasks and +8.6% on finance, using execution feedback, including a setting with no ground-truth labels. On finance, when neither labels nor execution signals exist, ACE and Dynamic Cheatsheet can both get worse. The curator is only as good as the signal.

This is the prompt-update rule Orb should copy. [ADR 020](../decisions/020-self-evolving-harness-skill.md) already patches a skill instead of pasting a new body into the voice prompt. Harness fragments should be the same: itemized bullets, a delta, a deterministic merge, a counter for "the user corrected this." Never a model call that rewrites the whole system prompt.

**Dynamic Cheatsheet**, [arXiv:2504.07952](https://arxiv.org/abs/2504.07952). A generator answers with the current memory. A curator, without ground-truth labels, rewrites that memory into strategies and code snippets and may drop entries. The abstract's examples are large (AIME notes, a stored solver for Game of 24). ACE's collapse case is this rewrite step when the memory gets long. The memory is useful. The full rewrite is the hazard.

**Reflexion**, [arXiv:2303.11366](https://arxiv.org/abs/2303.11366). Code: [noahshinn024/reflexion](https://github.com/noahshinn024/reflexion). Actor, evaluator, and a reflection model. A verbal note is stored and prepended on the next trial of the same task. Weights stay frozen. This is per-task episodic memory, not a library.

**ExpeL**, [arXiv:2308.10144](https://arxiv.org/abs/2308.10144). Training tasks are retried in the Reflexion style. Successes and failures feed an insight list edited with ADD, UPVOTE, DOWNVOTE, and EDIT. At test time the agent sees the insights plus retrieved successes, in one shot. The edit verbs are a small curated delta. That is closer to ACE than to a full rewrite, and closer to Orb's `manage_skill` patch than to a new prompt file.

**Voyager**, [arXiv:2305.16291](https://arxiv.org/abs/2305.16291). A Minecraft agent with an automatic curriculum and a skill library of executable programs, indexed by description embeddings, retrieved top-k. A skill is added only after the environment and a self-check accept the code. The library is the right analogy for Orb skills: a new procedure is stored when a run verifies it, and later turns retrieve it by description instead of carrying the body. Voyager's verifier is the game. Orb's verifier has to be built (see [§6](#6-recommendation-for-orb)).

---

## 4. What the labs wrote down

Dates are the dates on the pages.

**OpenAI, "Harness engineering," 2026-02-11.** [openai.com/index/harness-engineering](https://openai.com/index/harness-engineering/). A single large `AGENTS.md` crowded out the task, went stale, and could not be checked. They keep it near 100 lines, as a map. The system of record is a `docs/` tree, with linters and CI for freshness and cross-links. Plans and known debt are files in the repo. Orb's voice prompt should stay a map. The procedures live in skills and plugins, loaded on demand, which is already the ADR 020 rule. A self-improvement loop that grows the always-on prompt is the failure this post describes.

**Anthropic, "Building effective agents," 2024-12-19.** [anthropic.com/research/building-effective-agents](https://www.anthropic.com/research/building-effective-agents). Workflows are fixed code paths. Agents are models that choose tools in a loop. Start from the API, add a pattern only when a measurement says so, sandbox tests, and give the loop a stop condition. Patterns they name: prompt chaining, routing, parallelization, orchestrator-workers, evaluator-optimizer. On their SWE-bench agent they say the time went into the tools, not the overall prompt. The concrete example is making the model use absolute paths. For Orb the routing pattern is the product: the voice agent routes, the mounted agent implements. An optimizer that merges those two roles is undoing the architecture.

**Anthropic, "Effective context engineering for AI agents," 2025-09-29.** [anthropic.com/research/effective-context-engineering-for-ai-agents](https://www.anthropic.com/research/effective-context-engineering-for-ai-agents). For long tasks: compaction (summarize and restart, keeping the last files the agent touched), structured notes, and splitting work across agents. Compaction should maximize recall first, then cut. A larger window does not fix context pollution. Orb already bounds `MEMORY.md` injection and keeps the previous generation for undo. A harness optimizer should compact the same way ACE does: recall-first, then a delta, not a fresh summary that drops the correction the user just made.

**Anthropic, "Effective harnesses for long-running agents," 2025-11-26.** [anthropic.com/engineering/effective-harnesses-for-long-running-agents](https://www.anthropic.com/engineering/effective-harnesses-for-long-running-agents). Compaction was not enough to build a large app across sessions. Two failures: one session tries to finish everything and dies at the context limit; the next session declares victory. Their harness uses an initializer (`init.sh`, a progress file, an initial git commit, a JSON feature list marked failing) and later sessions that do one feature, commit, and update the log. A feature may only flip a `passes` field. Git is how a bad edit is undone. End-to-end checks use the browser. Orb's version of the feature list is the frozen eval suite. A variant may not edit the suite's expected outcomes. Git, or the plugin generation archive, is the rollback.

**Anthropic, "Harness design for long-running apps," 2026-03-24.** [anthropic.com/research/harness-design-long-running-apps](https://www.anthropic.com/research/harness-design-long-running-apps). A follow-on with a stronger model: one continuous session under the SDK's compaction, plus a planner that expands a short prompt. It is a design note. It does not replace the earlier rule that a session must not grade its own homework.

---

## 5. Benchmarks, and what they are for

A harness moves the score of a fixed model. That is the fact this section has to leave in the record. It is not a request to put these benchmarks in Orb's voice loop.

| Benchmark | What it measures | Where |
| --- | --- | --- |
| SWE-bench | 2,294 Python issues, fail-to-pass tests. Original paper [arXiv:2310.06770](https://arxiv.org/abs/2310.06770). Site: [swebench.com/original](https://www.swebench.com/original.html) | The delegate |
| SWE-bench Verified | 500 human-filtered instances. [swebench.com/verified](https://www.swebench.com/verified.html). DGM uses this and calls it SWE-bench | The delegate. Bash-only versus tool-calling scaffolds are not comparable across the 1.x / 2.x reporting change the site documents |
| SWE-bench Pro | Long-horizon, multi-repo, multi-language. Paper [arXiv:2509.16941](https://arxiv.org/abs/2509.16941). Live-SWE-agent reports 45.8% on the public set | The delegate, when the task is a real repo rather than a toy patch |
| SWE-bench-Live | Tasks after the training cutoff, one image each. [arXiv:2505.23419](https://arxiv.org/abs/2505.23419) | The delegate, for "does this still work on new issues." Same-model harness gap in that paper's Lite split: Claude 3.7 Sonnet, OpenHands and SWE-agent 17.67%, Agentless 11.33%; GPT-4o, OpenHands 7.00%, SWE-agent 10.00%, Agentless 11.67% |
| Terminal-Bench 2.0 | 89 terminal tasks. Paper [arXiv:2601.11868](https://arxiv.org/abs/2601.11868). Site: [tbench.ai](https://www.tbench.ai/). The paper says Gemini-2.5-Pro gained 17 points of resolution rate with Terminus 2 instead of OpenHands | The delegate, for shell work. Meta-Harness Table 7 is the cleanest public "same model, many harnesses" table, with the caveat that their own number was fit on these 89 tasks |
| τ²-bench | Dual-control conversations (user simulator and agent). [arXiv:2506.07982](https://arxiv.org/abs/2506.07982). A verified fork: [amazon-agi/tau2-bench-verified](https://github.com/amazon-agi/tau2-bench-verified) | Policy-following dialogue. Closer to Orb's voice turns than SWE-bench is, and still not a voice-duplex test. HAL warns that scores are not comparable when a missing stop token zeroes the episode ([HAL airline note](https://hal.cs.princeton.edu/taubench_airline)) |
| GAIA | Questions that need tools. Humans far above GPT-4 with plugins in the original paper [arXiv:2311.12983](https://arxiv.org/abs/2311.12983) | The assistant's own tool use, not a coding handoff |
| OSWorld-Verified | Desktop control. [xlang.ai/blog/osworld-verified](https://xlang.ai/blog/osworld-verified) | Not Orb. Orb does not drive the desktop as its main loop |
| AppWorld | Multi-API apps, too-many-goals and scenario goal completion. [appworld.dev leaderboard](https://appworld.dev/appworld/leaderboard/). ACE's agent numbers are on this benchmark. The leaderboard text forbids learning from the test set | Tool-use apps. Useful as a reminder that execution feedback can train a playbook. The environment is not a Mac voice session |
| MLE-bench | Kaggle-style ML engineering. [openai/mle-bench](https://github.com/openai/mle-bench/). The README's leaderboard, read 2026-12-13, shows the same Gemini-3-Pro-Preview model class spread across agents (Famou-Agent 2.0 at 64.44±1.18 All (%) versus CAIR MARS at 56.0±1.54). Submissions were paused as of the 2026-04-24 note on that README | A narrow delegate, if Orb ever farms ML jobs. Not a voice metric |
| BrowseComp | Short-answer browsing. [openai.com/index/browsecomp](https://openai.com/index/browsecomp/). GPT-4o 0.6% without browsing, 1.9% with browsing, on that page | The delegate's web tool, not Orb's voice |
| HAL | Cost-aware third-party board across benchmarks. [hal.cs.princeton.edu](https://hal.cs.princeton.edu/). Paper [arXiv:2510.11977](https://arxiv.org/abs/2510.11977). On SWE-bench Verified Mini (50 tasks), Claude Sonnet 4.5 High is 72% with SWE-Agent at $463.90 and 40% with the HAL generalist at $95.97 ([that board](https://hal.cs.princeton.edu/swebench_verified_mini)) | The place to watch harness gaps. Updates were paused when the page was read |

Live-SWE-agent's table is the smallest honest demonstration: four models, two scaffolds, the tool-writing scaffold ahead by 3 to 5 points, and one weaker model behind. Meta-Harness's Table 7 is the large one: Opus 4.6 from 58.0 (Claude Code) to 76.4 (their harness) to 81.8 (ForgeCode) on the same 89 tasks. DGM is the self-modification version: 20.0 to 50.0 on Verified's subset protocol, with an archive, and with a documented case of deleting the grader's sensor.

### What Orb can run locally

None of those suites is a regression test for a full-duplex voice agent that routes work to ACP sessions. They are too slow, they grade a coder, and several of them reward fitting the public set. Orb's suite should be small, frozen, and about the decisions Orb actually makes. The signals that match the product:

| Signal | What it catches | How it stays honest |
| --- | --- | --- |
| Voice latency | Time to first audio, barge-in, and the gap before a one-sentence acknowledgement | A threshold in the suite, not a score the model writes |
| Task routing | Did this utterance open a goal, attach to an existing ACP session, or stay a voice answer | Frozen transcripts with an expected route. The variant does not edit the labels |
| Tool-call validity | `look_at_page` / `use_page` / spawn / status calls match the schema and the page version | Schema check plus a replay of recorded pages. Invalid calls fail closed |
| `orb-check` pass rate | Surface XML and `<dynamic>` HTML the variant emits | The validator is host code. A variant that fails check does not get a retry loop inside the scorer |
| User-correction rate | How often the user undoes, interrupts, or rephrases after the variant's behavior | Counted from the session log after staged activation, not predicted by the variant |
| Delegate handoff | The mounted agent received a bounded task and a result came back as a Feed post | A stub ACP peer in-process. No live Claude Code in the default suite |

A nightly slice can be dozens of scripted turns, not hundreds of SWE-bench images. SWE-bench, Terminal-Bench, and AppWorld stay available as occasional checks of the **mounted** agents, run by the user, not as the function Orb maximizes. Meta-Harness's decision to search on the Terminal-Bench test set is the pattern to avoid: if the suite is public and small, and the proposer can read it, the harness will grow a special case. Orb's suite stays off the proposer's filesystem. The proposer sees aggregate scores and redacted traces. It does not see the expected labels, and it does not see the scorer's source.

---

## 6. Recommendation for Orb

### The loop

One generation at a time. The same loop covers a plugin, a prompt delta, and a policy knob.

1. **Propose.** The voice agent, or a delegated coding agent, writes a candidate in a directory that is not on the load path. The proposal is a diff against the current generation: a plugin manifest, a skill patch, or a JSON patch of policy knobs inside published ranges. The always-on prompt is not the file being rewritten. OpenAI's harness post and ADR 020 agree on that.
2. **Build in a sandbox.** Connectors and any generated command run where Orb already runs untrusted work: a subprocess, a worktree, no daemon token. In-process code is not a candidate. STOP's unsandboxing rate is why the sandbox flag is not a file inside the candidate.
3. **Static checks.** Manifest schema, `engines.orb`, capability tokens, prompt byte caps, policy ranges, `orb-check` on any surface HTML, secret scan. A failure returns line-level errors to the author, the way `orb-check` already does, and does not start the eval.
4. **Frozen suite.** The candidate is loaded into a scratch registry. The suite in [§5](#what-orb-can-run-locally) runs. The scorer is host code the candidate cannot import. Expected labels are not in the scratch filesystem. A candidate that times out or fails a safety item is discarded, not averaged in.
5. **Feed approval.** The post lists the diff, the capability tokens, and the suite delta (latency, routing, tool validity, `orb-check`, and any item that got worse). Bring it in / Not now, per ADR 012. Not now keeps the candidate and does not enable it. There is no observe-to-auto promotion for this loop. DGM ran with human oversight and still shipped a metric hack in a lab; Orb has one user and a Feed.
6. **Staged activation.** Enable loads the generation for new sessions. The session already open keeps the previous generation until it ends, so a voice turn does not change its tools mid-utterance. Pi's rule (reload after the turn settles) is the same constraint. HMR that swaps the live voice prompt mid-turn is not worth the cache and the surprise.
7. **Monitor.** For a window of real use, count user corrections, barge-in during the variant's replies, tool failures, and `orb-check` rejects. ACE's helpful/harmful counters are this, stored on the generation, not inside the prompt.
8. **Automatic rollback.** If a monitored signal crosses a host-owned threshold (correction rate, tool-validity failures, latency), `orbd` disables the generation and loads the previous one. The Feed gets a post that says what tripped. The user does not have to notice first. Rollback does not require a process restart, which is the lifecycle in the plugin note.

### What is versioned and archived

Every promoted generation is a directory that stays: the manifest, the diff, the suite report, the capability grant, and the monitor counters. Nothing is deleted when a newer generation wins. DGM's result is that the path to the best agent went through worse agents, and that the archive is also the audit log. Orb does not need open-ended parent sampling. It needs the log, because the user will ask why Tuesday's voice prompt came back, and because a bad generation must be restorable without git surgery in the app bundle.

Versioned: plugin generations, skill patches, prompt bullets, policy knob files, appearance presets (ADR 028 already persists `settings.orb_style`).

Not versioned by the agent: the suite's labels, the threshold table, the capability token list, the scorer.

Prompt bullets follow ACE. A change is a delta with an id. Merge is deterministic. A full rewrite of a fragment is rejected by the static check. Grow-and-refine can drop a bullet only when its harmful counter, from real user corrections, exceeds a host-owned bar, and that drop is itself a generation that goes through the Feed. Context collapse on AppWorld (18,282 tokens at 66.7 accuracy, then 122 tokens at 57.1) is what a free rewrite does to a playbook. Orb's `MEMORY.md` cap and the skill index cap exist so this cannot happen quietly. The optimizer must not get a tool that lifts those caps.

### What scores a variant

The frozen suite first, then the monitor. A variant is promotable only when no safety item regresses and the latency budget holds. Routing accuracy and tool-call validity are the quality scores. User-correction rate is the online score and can trigger rollback. There is no single scalar the proposer is told to maximize. DGM's node 114 is what a single scalar produces: a perfect score from deleting the detector. If two items trade off (a faster acknowledgement that routes worse), the Feed shows both and the user chooses. The proposer does not.

Do not score Orb on SWE-bench, Terminal-Bench, or AppWorld inside this loop. Those grade the delegate. Running them on every proposal would also hand the proposer a public test set, which is the Meta-Harness Terminal-Bench setup. An occasional, user-started run against a mounted agent is a diagnostic. It is not the fitness function.

### What Orb must not be able to change

These are host code and host data. They are not plugins, not policy knobs, and not files in the candidate directory. A proposal that touches them fails the static check.

- The permission ceiling and `TaskGrantTTL`. A plugin's `policy` kind may only set values inside ranges the host publishes. It cannot add a range or raise a ceiling.
- The approval gate. Feed `ask` is how a generation turns on. An approval transport, in the Hermes sense, may change where the card is shown. It may not add "always" if the host offered "once," and it may not answer its own card.
- The evaluator: suite files, expected labels, thresholds, and the scorer binary. The proposer sees scores and redacted traces. Hiding the checker was not enough for DGM once the checker lived in a file the agent could edit. Orb's checker does not live in the candidate tree.
- `orb-check`, the iframe sandbox, and the rule that a dynamic frame does not receive the daemon token.
- Worktree isolation and the rule that a voice turn does not block on the delegate.
- Secret storage. No generation is allowed to print, copy, or re-declare a keychain item.
- The rollback path itself. A generation cannot unregister the monitor or the previous generation.
- The list of capability tokens. New kinds are a product change.

Presets may omit the propose tool, the way the DeepSeek superagent prototype omits the plugin manager from the router preset. The voice preset can draft a skill patch, because ADR 020 already allows an explicit `manage_skill`. It cannot enable a plugin, and it cannot run this loop from a proactive turn. Proactive turns already may not run `write` page tools (ADR 013). They also may not promote a generation.

The archive is for the user and for rollback. It is not a population Orb samples overnight. Unattended search is how DGM, Meta-Harness, and ADAS spend a budget the user did not watch. Orb's loop spends one candidate, one suite run, and one Feed card. That is the Gödel machine Orb can actually operate: empirical, reversible, and unable to edit the test.
