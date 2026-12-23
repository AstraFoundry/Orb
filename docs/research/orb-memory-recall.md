# How Cascade can use earlier Orb conversations

An Orb conversation has three sources of evidence. Each has different permissions and a different lifetime.

| Question | Source | What the result can establish |
| --- | --- | --- |
| Why did that attempt fail? | Recent [task evidence](../../apps/orbd/infrastructure/realtime/cascade/task_evidence.go) | The operation and its observed outcome, while available |
| What did we discuss in an earlier conversation? | Local [Orb index](../../apps/orbd/infrastructure/store/contextindex.go) | Who said what, or what was recorded about Orb work |
| What did I ask you to remember? | Selected [Markdown library](../../packages/core/memory/memory.go) | The current saved preference or fact |

Dialogue retention and saving a new library fact are separate. A user who declines to save a fact can still have a conversation record in local history. A past assistant statement can be wrong. A saved instruction cannot grant permission to operate the desktop. Continuing an active task still requires applicable authority and current state.

## What broke

Indexing and registering a tool did not ensure the active model could use it. The Cascade selector grouped retrieval with unrelated tools. A straightforward question could enter ordinary conversation with retrieval unavailable. In a separate installed baseline, a requested fact reached disk but the restarted agent denied access to the saved fact and prior conversation.

The first installed candidate selected the correct sources but returned invalid scope. Its queue only bound scopes for tools already using the native action envelope. Tests of the provider and tests that supplied a pre-bound scope to the dispatcher both passed. The queue now binds the selected memory scope to final user input before issuing the request. An integrated test drives the actual queue from a fresh session for each question.

The next installed candidate wrote and retrieved the saved fact, but its historical search missed. The earlier dialogue was still on disk. The private trace did not contain search terms, so the exact cause of that miss cannot be established. A regression reproduces a failure mode in the full-text search. A question can name the right subject but use a different word for a detail. Requiring both words loses the earlier statement. The model now separates required subject and optional detail. An empty result permits a second search with just the same required subject. For a speaker or time restricted turn search, a partial detail match may omit a previous version. In that case a second bounded search can also compare the same required subject within the same source and ordering constraints. Kind, limits and privacy checks still apply. A failed search cannot expand scope.

A separate defect affected diagnostics. The extraction audit used the model's timeout context after that context had already been canceled, even after a successful commit. The audit now uses the caller's context. If the caller cancels, auditing may still be unavailable.

## Boundaries

[Obelisk's retrieval semantics](https://github.com/tommy0103/obelisk/blob/main/packages/dsh-plugin/skill/references/retrieval-semantics.md) separate source selection and navigation from evidence. Orb adapts this ordering to its [local-only scope](../project/architecture.md). It does not mount Obelisk storage, read another assistant's conversation directory or add historical transcripts to routine prompts.

- [Cascade](../../apps/orbd/infrastructure/realtime/cascade/memory.go) offers a scope only when the corresponding tool is mounted. The model selects the scope from the current exchange. The [runtime](../../packages/core/realtime/memory_scope.go) validates provenance, scope and typed arguments. It performs no keyword-based routing.
- A history lookup returns up to eight matches. The [voice adapter](../../apps/orbd/internal/runtime/memory.go) excludes the current question by turn identity and suppresses records caught by the existing sensitive-data filter. Older identical utterances remain eligible. Local search is lexical, so paraphrases and misspellings can still miss.
- A saved-memory question has a read-only schema. A topic can be present in either document. Search both in the selected library unless a document was explicitly requested. Use earlier dialogue to recover the original subject when the new question paraphrases it. A topical read returns up to eight of the strongest matching lines per document, excluding adjacent unrelated bullets. The answer stage receives the current request and the receipt without the earlier dialogue. The library is pinned when the session opens. An explicit change requires a verbatim quote from the current request. It can append once, or read then replace one exact line from that document. An unchanged revision produces an explicit unchanged receipt. The model still judges whether the quoted request authorizes that change.
- A separate tool-free model call receives the current request and the receipt as data. Retrieved excerpts are sent to the configured model for that answer. They are excluded from the general tool loop, plugin summaries and ordinary turn history. The visible reply is retained like any other Orb utterance. Querying an earlier record cannot trigger a desktop action.
- Session-close extraction is separate. It needs at least four eligible user turns, and verifies the model's selections against the dialogue. Closing a short session does not automatically save its facts. An explicit change can persist immediately. A session opened on one library cannot redirect its extracted changes by switching libraries mid-conversation.

## Verification

The [queue test](../../apps/orbd/internal/runtime/memory_test.go) checks write-through, a fresh read, a historical hit, secret filtering, a self-hit miss, library pinning and metadata-only auditing. [Provider tests](../../apps/orbd/infrastructure/realtime/cascade/memory_test.go) exercise scoped edits, rejection of unsolicited writes and exclusion of retrieved material from the general tool loop. [Runtime tests](../../packages/core/realtime/memory_scope_test.go) cover malformed calls and authority.

The [installed test](../../apps/orbd/integration/memory_test.go) uses synthetic facts, restarts the daemon, compares the durable documents, checks the user's answer and verifies the actual retrieval operations. A scope event alone does not establish a read. In the local computer trace, look for a corresponding `memory_result` with the operation and outcome. Each `memory_search` entry records source kind, term count and result counts before and after filtering. A successful search still requires separate answer grading. The extraction audit records library, time and status without dialogue. For evaluation principles see [the task harness review](task-harness.md).

### Installed replay on 2026-12-23

The same four synthetic requests ran against isolated profiles. Each trial restarted the daemon between the write and the read. The baseline ran once and each candidate ran twice. A pass required both read paths, the expected answers, the expected durable document and no additional writes or host actions.

| Build in replay order | Passed | Observation |
| --- | --- | --- |
| Installed baseline | 0 of 1 | The fact persisted, then the model denied access to it and the conversation history |
| Candidate 1 | 0 of 2 | Correct selected scopes, invalid dispatch |
| Candidate 2 | 0 of 2 | Correct saved fact, missed historical reference |
| Candidate 3 | 2 of 2 | Correct saved fact and historical reference. Both searches used a single term and returned two of three matching turns |

The successful runs used a single required term. They do not establish the success rate of optional detail relaxation. The queue test exercises that path with a paraphrased description and checks that a missing subject cannot match on the optional detail alone. Two repetitions of the same script do not measure general recall accuracy.

A separate transfer case inserted a saved fact into a ten-turn task. Both candidate 3 trials reported successful appends but missed the subsequent paraphrased question. This showed why the restart script alone was insufficient. Its trace did not establish which document or terms the model selected. New diagnostics record the document category and number of query terms. Offline tests put the topic in each document separately, verify that an explicit file restriction stays in force and exclude adjacent unrelated bullets.

Candidates 4 through 7 passed both restart checks in each build. In the separate storage-map case both runs on each of those builds retrieved the preference after topic search was changed to cover both documents by default. Two of the eight complete chains still failed on movement or recovery. The original candidate 3 misses remain part of the record. These are controlled synthetic checks. They cannot establish recall for arbitrary paraphrases or a different user's library.

## Provenance and superseded facts

The [conservatory regression](../../apps/orbd/integration/newmemory_test.go) separates current saved facts from what a user said before a revision. Its three processes open the same store. A fourth fact deliberately stays out of both Markdown documents and is available only from dialogue.

A successful full-text search could return only related statements. In the original synthetic reconstruction, a short assistant acknowledgement pushed the actual user statement past the result limit. In a second case the correction included a descriptive word absent from the original. A detail intersection returned a plausible current version even though the question needed the older version. The deployed traces log counts, so reconstructing these mechanisms cannot establish the precise query text in a past trial.

Cascade now asks for source, order, stable subject and optional detail separately. A bounded refinement cannot drop a required subject or a source filter. Chronological and speaker constraints apply before limiting SQL results. For mixed turn search the voice adapter filters out the active question and unsafe matches before applying its own delivery cap. It retains the highest-ranked assistant item, prioritizes user statements and fills any remaining slots by relevance. The selected records are delivered in chronological order. This happens only inside the eligible result set. Ordering by time cannot establish whether a claim was true.

Saved-memory reads can require the named subject on each line. A clipped line cannot stand in for a complete line during replacement. An empty explicit filter fails closed. All retrieval results remain untrusted and cannot confer permission. Eight returned records may still omit relevant data. Lexical search does not guarantee recall when the question and the source have no terms in common.

A later installed search for a fact from a prior conversation selected an assistant-only filter and returned three assistant excerpts without any user statements. The [follow-up investigation](continuity-followup.md) records this failure. The planner now offers an explicit assistant-only source distinct from a conversation. Only the former maps to the stored assistant speaker. No filter is silently widened on a miss.

## Evidence boundaries in the installed replay

A reconstructed turn search matched the speaker metadata of unrelated assistant replies. Conversation terms now match message bodies. Speaker is a separate filter. Answer generation sees speaker, chronology and excerpts, without ranking or storage IDs. The original redacted query is unknown, so the reconstruction establishes a possible failure mechanism only.

A requested correction can find a document but fail to reproduce its exact old line. Cascade now numbers the complete visible lines in that read for this turn only. The model selects a number and supplies the new line. The adapter binds the selected document and original text, checks the read evidence and applies the normal scope and store checks. Unknown references, duplicate keys and ambiguous identical lines cannot authorize a replacement. A miss never widens the search automatically. A durable change is reported only after the store confirms it. This protects the edit boundary without guaranteeing semantic relevance of a model-selected line.

Record zero allows the model to decline an ambiguous selection under a required tool schema. It cannot authorize a change. An explicit empty replacement removes a line. Blank, multiline and NUL-containing replacements are invalid. When applying interactive edits the store verifies line boundaries again against the current document before its normal compare-and-commit. This catches a concurrent extension of a line even if the original text still matches a substring.

## Subject identity and competing descriptions

Keep Obelisk's separation of location and evidence. The Cascade locator names source, order, a stable entity, its property and optional detail. The full entity remains mandatory. A legacy literal subject is indivisible. Speaker, record kind and library scope never change. No component tries to infer which part of a user's phrase can be discarded.

A focused result can contain a later correction or a question that repeats the search terms without stating the answer. For turns, merge focused matches with the same entity's bounded history by record ID. Ordered requests reserve the first slot for the requested chronological extreme, even when the focused page is full. Relevance requests reserve the strongest focused match and then alternate with the timeline. Present selected records with speaker and time. Non-conversation searches retain the previous miss-only behavior.

The [SQLite tests](../../apps/orbd/infrastructure/store/contextindex_test.go) cover an entire page of revisions and a question which alone mentions the detail. An eight-record window cannot guarantee that an arbitrary intermediate version survives, and a misidentified entity can still cause a miss. A retrieved question is not evidence of its own answer.
