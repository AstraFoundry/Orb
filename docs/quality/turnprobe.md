# Synthetic turn driver

Use only synthetic text. The test-tagged process opens one text-only Cascade session with fake speech and hearing. It never connects to the resident daemon, a real worker, microphone or display. JSONL goes over standard input and output. Keep private transcripts out of both streams.

1. Send `{"kind":"user","text":"Hello"}`.
2. On a model event inspect its tools and schemas, omit unsupported optional fields and send one model reply. A structured decision can use `{"kind":"model","call":"select_context","args":{"mode":"conversation"}}`. An ordinary answer can use `{"kind":"model","text":"Hello."}`. Tool arguments are JSON objects.
3. Observe text in order. Only a tool event may trigger the observer's disposable host. Check the tool name, arguments and replacement flag. Reply with a receipt containing the actual synthetic outcome, for example `{"kind":"receipt","args":{"status":"highlighted","finish":true}}`. Never forward a proposal to unrestricted tools.
4. Require a done event, inspect interrupted and the resulting host state, then send the next user turn or close input. Use an external wall clock and enforce a process deadline including stalled input. A missing receipt or truncated run cannot count as success.

Same-account runs are diagnostics. For hidden acceptance keep orchestration, scoring, clocks, outcomes and the case set outside the product account. A scripted decision tests the execution path downstream of the model. Verify actual intent recognition, speech quality, interruption and visibility independently.

For organization studies, run `make research-skills SKILLS_ROOT=/path/to/skills` from this checkout using a trusted AstraFoundry/skills checkout containing the revision in `research-skills.rev`. The five installed skills are local. Keep private cases and grader code in the independent evaluator. Run ordinary checks without installing organization tooling.

Use a separate clone when the default skills branch differs from the pin.

```sh
git clone --no-checkout git@github.com:AstraFoundry/skills.git .workspace/research-skills
git -C .workspace/research-skills switch --detach "$(cat research-skills.rev)"
make research-skills SKILLS_ROOT=.workspace/research-skills
```
