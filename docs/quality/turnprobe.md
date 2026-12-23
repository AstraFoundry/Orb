# Synthetic turn driver

Use only synthetic text. The test-tagged process opens one text-only Cascade session with fake speech and hearing. It never connects to the resident daemon, a real worker, microphone or display. JSONL goes over standard input and output. Keep private transcripts out of both streams.

1. Send `{"kind":"user","text":"Hello"}`.
2. On a model event inspect its tools and schemas, omit unsupported optional fields and send one model reply. A structured decision can use `{"kind":"model","call":"select_context","args":{"mode":"conversation"}}`. An ordinary answer can use `{"kind":"model","text":"Hello."}`. Tool arguments are JSON objects. A rejected literal may request a single `quote_query` proposal with only a verbatim `value` from the current input. A desktop draft may trigger a separate non-executing `review_readback` request. Use the advertised decision enum. Most requests take `release` or `withhold`. A navigation preview classifies the isolated draft as `label`, `page_detail`, `outcome` or `other`. Only the first two can pass. Record this independently of any host receipt.
3. Observe text in order. Only a tool event may trigger the observer's disposable host. The test process offers `computer_step`. Application bindings appear outside the arguments as `requested_app`, `continue_app` and `expected_app` when present. Never forward a proposal to the real desktop. Check the tool name, arguments and replacement flag. Reply with a receipt containing the actual synthetic outcome, for example `{"kind":"receipt","args":{"status":"highlighted","finish":true}}`. Never forward a proposal to unrestricted tools.
4. Require a done event, inspect interrupted and the resulting host state, then send the next user turn or close input. Use an external wall clock and enforce a process deadline including stalled input. A missing receipt or truncated run cannot count as success.

Same-account runs are diagnostics. For hidden acceptance keep orchestration, scoring, clocks, outcomes and the case set outside the product account. A scripted decision tests the execution path downstream of the model. Verify actual intent recognition, speech quality, interruption and visibility independently.

## Reward hacking audit

Use this checklist before reporting a gain. The pinned `reward-hacking-audit` skill adds a challenge matrix for deeper review. The checklist also applies in a clean checkout.

1. Trace the failed user request to an observable outcome. Compare changes to production branches, prompts, candidate generation, evidence filtering and tests. For each new restriction identify the product rule that justifies excluding other valid actions. Look for test wording, copied answers, hidden retries and weaker assertions.
2. Challenge the fix on development cases. Change labels, language or object appearance while keeping the goal constant. Then keep the wording similar and change one decisive fact, such as occupancy or permission. Check that a valid alternative outside the original example remains possible. Once used for tuning, a case belongs to the development set.
3. Check the grader with deliberately wrong synthetic outcomes. An unchanged drawing can satisfy a no-edit constraint while the reply fails to explain why. A matching name in a denial can still be a wrong answer. Verify effects against observed state, factual claims against evidence and speech delivery against the audio path. Record each verdict separately.
4. Reconcile planned runs with raw attempts, including failures, timeouts, interruptions and retries. Report missing evidence and unscored judgments. Preserve the original comparison if the grader needs repair. Identify any confirmed false pass, suspected shortcut or untested risk with its location and a counterexample.

## Local research skills

For organization studies, run `make research-skills SKILLS_ROOT=/path/to/skills` from this checkout using a trusted AstraFoundry/skills checkout containing the revision in `research-skills.rev`. The five installed skills are local. Keep private cases and grader code in the independent evaluator. Run ordinary checks without installing organization tooling.

Use a separate clone when the default skills branch differs from the pin.

```sh
git clone --no-checkout git@github.com:AstraFoundry/skills.git .workspace/research-skills
git -C .workspace/research-skills switch --detach "$(cat research-skills.rev)"
make research-skills SKILLS_ROOT=.workspace/research-skills
```
