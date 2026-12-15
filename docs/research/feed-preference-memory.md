# Feed preferences in a scheduled personal reader

This study supports [ADR 034](../decisions/034-feed-preferences.md). It examines Orb at `4256fbc`, the supplied Muse 17.1 Mac build, published research and four open-source implementations. The target is a single reader with few explicit votes and privately approved sources. A useful edition gives the reader a verified change they care about, in a form they can understand. A click alone cannot establish that outcome.

The historical control below predates the implementation. See the [production ranker replay](../quality/feed-preferences.md) for the new baseline.

## What the two clients establish

**Muse.** In the [inspected resource](muse-17-1.md#reproducibility-and-limits), the Feed editor explicitly says edits apply to future posts. The prompt contains coverage, exclusions, signals and tone. Byte positions below are decimal offsets in the original `Contents/Resources/hatch/index.html` with SHA-256 `6de01d4710a160e266373e6a21e84b53925c8781e3688880803296842f91df48`.

| Client evidence | What it establishes |
|---|---|
| 2,629,659 and 2,632,250, editor. 17,053,724 and 20,053,600–20,057,180, API and decoders | A separately editable Feed prompt has an ID, full text and timestamps. GET and PATCH share the prompt route. |
| 2,615,953, 2,707,624 and 20,056,816 | Regeneration accepts a prompt ID. The infinite stream requests a prompt ID. Neither request includes the contents of a general memory file. |
| 20,054,392 and 2,622,254 | Status includes next schedule, edition kind and run state. The conditional 2.5-second client poll watches progress. It gives no evidence of the server's generation frequency. |
| 2,638,753, 2,704,157 and 20,056,622 | Taps, views and reactions have separate requests. Their effect on writing and ranking is unknown. |
| 6,599,894, 6,602,296, 7,770,324 and 8,637,259 | The client subscribes to changes including USER.md and supports memory management. The package leaves the generator's storage and retrieval strategy unresolved. |

The [Ideas debug panel](muse-background-work.md#evidence-in-the-supplied-mac-build) belongs to a different client route. Its bandit fields do not establish a Feed ranking algorithm. No Muse backend, account or live recommendation history was accessed.

**Orb at `4256fbc`.** [Research.Scan and check](https://github.com/AstraFoundry/Orb/blob/4256fbc842d1dd8838d344f90966e7daebf41e88/apps/orbd/infrastructure/surface/research.go#L30) already reload the reader profile, observe a per-source interval and skip an unchanged digest. The model receives at most 20 recent items and 32 active votes ordered by **story date**. Voting today on an old story can miss this window. [Feedback](https://github.com/AstraFoundry/Orb/blob/4256fbc842d1dd8838d344f90966e7daebf41e88/packages/core/editorial/reader.go#L115) has a seen time but lacks a vote time. [Rank](https://github.com/AstraFoundry/Orb/blob/4256fbc842d1dd8838d344f90966e7daebf41e88/packages/core/editorial/reader.go#L170) uses all visible effective votes. Generation and ranking can therefore disagree. A preference edit wakes research but the interval and digest checks can still prevent reconsideration.

In the earlier 30-day SQLite fixture, requesting more network coverage in a comment produced 30 network slots out of 90, identical to read-only. One vote produced 90, undo restored 30, and explicitly selecting astronomy on day 16 produced zero network slots in the final 45. [Discussion](https://github.com/AstraFoundry/Orb/blob/4256fbc842d1dd8838d344f90966e7daebf41e88/apps/orbd/infrastructure/surface/research.go#L160) is separate from research. This protects ordinary conversation. The missing affordance is an explicit way to apply a request to future editions.

## Evidence that changes the design

| Primary research | Finding and application to Orb |
|---|---|
| [LSTUR, ACL 2019](https://aclanthology.org/P19-1033/) | News history has long and short horizons. Separate declared intent from recent behavior. The paper trained user representations across readers. Orb has no comparable training population. |
| [LaMP, ACL 2024](https://arxiv.org/abs/2304.11406) | Retrieving relevant profile items helps personalize language tasks. Include a bounded selection of matching Feed evidence for writing. Evaluate retrieval separately from output quality. |
| [PrefEval, ICLR 2025](https://arxiv.org/abs/2502.09597) and [PersonaMem, COLM 2025](https://arxiv.org/abs/2504.14225) | Preference adherence and changes of intent are separate challenges. Test explicit, indirect, irrelevant and superseded instructions after intervening sessions. |
| [LongMemEval, ICLR 2025](https://arxiv.org/abs/2410.10813) | Evaluate extraction, cross-session reasoning, time, updates and abstention. A correct decision can be to leave memory alone. |
| [Joachims et al., WSDM 2017](https://arxiv.org/abs/1608.04468) and [Chaney et al., RecSys 2018](https://arxiv.org/abs/1710.11214) | Position biases clicks. Simulated feedback loops can homogenize recommendations without increasing utility. Record exposure separately and test against a no-vote control. |
| [Li et al., WWW 2010](https://arxiv.org/abs/1003.0146) and [offline evaluation, WSDM 2011](https://arxiv.org/abs/1003.5956) | Contextual exploration has value under changing supply. Unbiased replay requires suitable randomized logging and support. Deterministic histories cannot estimate satisfaction for unseen stories. Defer a learned bandit. |
| [MIND, ACL 2020](https://aclanthology.org/2020.acl-main.331/) | Impression-level candidates and temporal history are useful for regression tests. Its English click labels cannot judge Chinese prose, visual comprehension or permission boundaries. |
| [FActScore, EMNLP 2023](https://arxiv.org/abs/2305.14251) and [W3C image guidance](https://www.w3.org/WAI/tutorials/images/complex/) | Check each material claim against evidence. Give complex visuals a short alternative and an accessible explanation of the information they convey. A successful JPEG decode tests transport only. |

## Open-source implementation review

| Reference inspected | Reuse decision |
|---|---|
| OpenClaw [memory provenance](https://github.com/openclaw/openclaw/blob/e968089c154303e134aa6510a2dc8fc9ea955fad/docs/concepts/memory.md) and [scheduled job migration](https://github.com/openclaw/openclaw/blob/e968089c154303e134aa6510a2dc8fc9ea955fad/docs/gateway/heartbeat.md) | Adopt source trust and task-specific instructions. Keep Orb's existing scanner and private journal. A periodic job has no reason to inherit every workspace document. |
| LangMem [profile updates](https://github.com/langchain-ai/langmem/blob/fe6d15e70d8bb0747683be4ac251f7841d8fafad/docs/docs/guides/manage_user_profile.md) and [semantic collections](https://github.com/langchain-ai/langmem/blob/fe6d15e70d8bb0747683be4ac251f7841d8fafad/docs/docs/guides/extract_semantic_memories.md) | Use a single revisioned instruction document and separate removable evidence. Keep writes behind the reader's validated commands. Avoid a second Python runtime and unconstrained model edits. |
| NewsBlur [classifiers and prompt rules](https://github.com/samuelclay/NewsBlur/blob/520c1e87e93b4a21c8a4b7c232daab1edcda83e2/apps/analyzer/models.py#L999-L1090) | Distinguish topic, source, focus and hide. Invalidate affected decisions when a rule changes. Use existing SQLite identities rather than introducing a document database. |
| Gorse [signal configuration](https://github.com/gorse-io/gorse/blob/4598cf33881d90d994be22915613a31d87be6921/config/config.toml#L171-L186) and [training window](https://github.com/gorse-io/gorse/blob/4598cf33881d90d994be22915613a31d87be6921/master/tasks.go#L328) | Separate read and positive feedback and support expiry. Its default TTL is zero. The cutoffs below are local experiments. A standalone collaborative service adds little for one reader. |

## Controlled ranking experiment

**Question.** Can one like help near-term selection without occupying all three slots for the entire month? The experiment runs a temporary copy of Orb's Go ranker. Only the topic boost changes. It isolates ordering, with no source fetch, text generation, GUI or simulated click reward.

**Protocol.** Start at noon UTC on March 1, 2026 with one seen network story liked at that instant on source A. On days 1 through 30 add eight items with unique authors and titles, four network followed by four astronomy, alternating A and B. Use the default profile with both sources allowed. Publication age is `(8 - position) × spacing`. Use positions 0 through 7 in order, then repeat with a fresh daily permutation from Go 1.27.3 `rand.New(rand.NewSource(seed)).Perm(8)` using one generator per run and seeds 0 through 31. Match seeds across policies. Keep all history, mark each day's top three seen, and start each policy from a clean state.

| Policy for a single positive vote of age d days | Network slots, ordered 1 min / 90 | Network slots, ordered 60 min / 90 | Single-topic days, shuffled 1 min / 960 | Single-topic days, shuffled 60 min / 960 |
|---|---:|---:|---:|---:|
| Read only | 30 | 30 | 0 | 0 |
| Original boost, 2 tanh(1) | 90 | 60 | 960 | 829 |
| Multiply original boost by 2^(-d/3) | 53 | 35 | 32 | 7 |
| Cap initial boost at 0.6 then decay | 48 | 31 | 0 | 0 |
| Also drop the signal after day 7 | 37 | 31 | 0 | 0 |

The original boost is about 1.52, larger than the adjacent same-topic penalty of 1. A cap below that penalty reduced concentration. In the dense shuffled case the capped and expiring policy placed 448 network articles in 672 first-week slots, against 328 in control. Days 8–30 matched control at 1,114 of 2,208 slots. Clearing the vote on day 4 restored the control counts in each remaining window. Explicitly choosing astronomy then yielded zero network slots for the remaining 27 days in both spacings.

**Limits.** These are synthetic orderings of the same two topics. The fixed ordering favors astronomy by recency. With hourly spacing a weak signal barely changes that order. Complete concentration can be appropriate for a declared focus. This experiment cannot select universal weights, establish improved satisfaction, or test multiple simultaneous votes. Use the parameters as a starting comparison and retain the original policy as a control.
