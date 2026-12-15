# Does Muse do the work before the user returns?

**Verdict.** Muse documents both personalized idea generation and autonomous follow-through on existing goals. Its Mac client can receive task events, display dated briefings and detect a return. The missing evidence is a causal link from an inferred need to an automatically launched job and from that job to the first spoken turn on return. A suggestion, an execution record and a spoken receipt are three different things.

This extends the [17.1 call analysis](muse-17-1.md). The microphone path can explain who takes the turn. It cannot tell us who decided what to work on or when the result was prepared.

## What the publisher confirms

- [How We Designed Muse](https://muse.ai/blog/how-we-designed-muse) describes generating ideas from goals, patterns and conversation. It separately describes continued work on established goals or tasks on a schedule or in response to events, even with the app closed. After completion, the agent evaluates whether something materially changed or needs input. It can send an unsolicited message.
- [Introducing Muse](https://about.fb.com/news/2026/09/introducing-muse-personal-ai-agent/) describes a dedicated cloud computer and independent progress after a person shares a goal. The [privacy policy](https://muse.ai/privacy) gives concrete event sources, including calendar changes and proactive email review through connected services.
- [Meta's description of agent permissions](https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse) allows some read-only, previously permitted or low-risk work to proceed without interruption. It does not say that every inferred preference authorizes a new task.

The strongest supported model has **two paths**. A newly inferred need can become a proposal. A standing goal can generate actual work without a fresh user turn. Either path could yield a useful update. A third explanation for a particular opening is a fresh summary of existing state at activation. These mechanisms can coexist.

## Evidence in the supplied Mac build

All offsets are decimal bytes in the original [17.1 HTML resource](muse-17-1.md#reproducibility-and-limits). B and R identify the REA runs below. Each row describes a client capability. No user records, deployed model weights or private service responses were obtained.

| Stage | Observation | Limit |
| --- | --- | --- |
| Maintain topics | B 24,965,891 and 24,966,039 query `goals.list` separately for `user_goal` and `assistant_tracking`. R 19,484,062 shows the latter binding. B 5,208,832 renders a Tracking section. | A separate source label cannot establish who initiated a particular goal. |
| Generate and score suggestions | B 5,281,372–5,285,207 and 5,290,175. The Ideas debug view distinguishes generated, bundled and pack cards. It can read a generator, rationale, expiry, deduplication key, source run ID and authoring request ID. Quality fields include relevance, novelty, feasibility, value, composite and decision outcome. | A source run may be an idea authoring run. It cannot by itself prove execution of the proposed work. |
| Rank and learn | B 5,284,313–5,286,642. The debug view supports feedback, impressions, a dated feed snapshot, ranking score, recency bonus, bandit lane bonus and allocation weight. | Fields describe metadata the client understands. No specific formula, training loop or reuse in voice was observed. |
| Accept a proposal | B 5,141,418, 5,204,102–5,204,408 and 24,965,466. The goal page selects a suggested item and submits an accepted or dismissed decision. B 44,628,722 and R 19,145,774 show the separate idea-card activation and execution request. Queued and accepted are successful submission states. | There is a real user-initiated path. No unconditional dispatch of every generated idea was found. Submission is distinct from completion. |
| Observe execution | B 44,671,630 and 44,675,806. Scheduled run history distinguishes scheduled, retry and dependency-probe reasons when matching manual runs. R 18,768,426, 18,771,497 and 18,771,814 fetch goal actions and subscribe to activity updates. R 19,378,768 processes task IDs, agent IDs, statuses and active subagent counts. B 8,572,352 and 8,577,081 expose finish messages, created files and background approval states. | These are observable execution records. The policy assigning jobs to agents is outside this code. |
| Retain a report | B 24,963,367–24,964,527 decodes goal ID, briefing ID, path, creation, update and last-opened timestamps, and a recent briefing. R 16,702,648 and 1,419,046 parse and render a chat letter with a briefing ID, path and opened state. | A report can exist independently of the current call. No evidence links a specific card to speech or equates opening with hearing. |

## What actually runs on return

The important discovery is a Mac-specific `noteMacOpen` bridge that receives an open ID, kind, timestamp and elapsed absence in milliseconds. Three possible false positives matter when interpreting it.

| Path | Verified behavior | Interpretation |
| --- | --- | --- |
| Mac open, R 24,894,274, 17,070,300 and 16,284,321 | Records `away_ms` on the Mac open trace, checks gateway liveness and measures fresh history or a live connection. | The client has a time signal. This handler does not show a task dispatch or a briefing choice. |
| Resume and VM wake, R 17,074,913, 17,819,193 and 16,287,200 | One resume path checks 60 seconds for probing. The web VM wake request can carry `away_ms`. The embedded branch calls a native VM wake helper with a VM ID, retry count and optional attempt ID. | A web request shape is insufficient evidence that the Mac voice agent consumes elapsed absence. Waking the service and deciding to report are distinct operations. |
| Return to a chat, R 5,323,248, 5,326,363 and 5,327,112 | Focus, visibility or native attention can trigger `return_to_tab` and mark eligible messages seen. A separate 60-second resume check at 19,304,271 and 19,351,685 leads to approval reconciliation at 19,348,266. Pending work can also prompt an earlier refresh. | Neither timer establishes a minimum absence for speaking. Opening the app to inspect an unread count can itself change the experiment. |

The five-minute resume check at 21,166,049 resets a display marker used by announcements. The HTML mentions `chat.poke` in a model-access list and a route declaration at 16,633,379 and 17,055,096. No call from the Mac open handler was established. The [greeting delay](muse-17-1.md#call-path) is measured from call start.

## A discriminating Mac experiment

Use a disposable synthetic workspace, one language, one build and fixed permission settings. Keep the microphone state identical in all voice trials. The strongest evidence is a **timestamped action before return** linked to a fact that the user never supplied in chat. Record times in a common clock and use source logs independent of the Muse window. Do not inspect the window between departure and the designated return.

1. Assign a synthetic project with a unique name. Use separate projects for a passing conversational mention, an explicit goal with no scheduled check, an authorized standing watch, and an unrelated control. Do not accept idea cards during the trial.
2. After departure, change a harmless fact in an authorized test source, such as a mock delivery date. Use a unique random value for each trial. Preserve the source revision and access time. Include unchanged controls. A connector push alone proves ingestion. Require a dated run, generated artifact or completed task as evidence of work.
3. Randomize the first return action between opening the panel silently, directly starting voice, and staying away until the end of the observation period. Keep a separate arm that opens the report before calling. Cross 45 s, 75 s, 5 min and 30 min gaps with each task condition. Vary the age of the result independently of the absence. Use longer gaps for slow schedules.
4. Capture proposal, run start, completion, report creation, delivery, open and first spoken fact as separate events. Where available, match the goal, run and briefing IDs. Record generic greetings, suggestions, correct updates and silence separately. Mark ambiguous ordering or missing timestamps **unknown**.

| Observation | Supported explanation |
| --- | --- |
| A suggestion exists before return, with no execution record | Background ideation only. |
| Work started before return in the mention-only arm without a click, rule or standing goal | Evidence for inferred dispatch. Verify no existing automation covers the source. |
| Only goal or watch arms produce early runs | Standing delegation explains those runs. |
| A dated result exists before return and the opening correctly reports its unique fact | Background work reached the opening. Compare silent and read-first controls to test delivery timing. |
| A message arrived while away | The return may reveal an earlier notification. Test whether opening it suppresses later speech. |
| First source access and work both occur after return | Consistent with on-demand preparation for that trial. |

Report pre-return execution rate by authorization arm, correct first-turn reports per completed unseen result, duplicate reports after reading, and false reports per unchanged control. Separate trials with missing evidence from failures. Do not infer a time threshold from a single latency change.

## REA provenance

Same [artifact and tooling](muse-17-1.md#reproducibility-and-limits) as the original report. The following are static parses with manual cross-checks against the HTML. No Muse code ran.

- **B** `ev_0c35287750fb77345c8d0b90bb66f847912b233d369af537698bf93a4db152e5` covers 13 complete chunks for Goals, Ideas, Feed, Activity and scheduled tasks, including `HatchIdeasDebugPanel.react-CU4zaSiX.js`. All 13 parsed.
- **R** `ev_e57c90b1e9dba479bcc7e619c4dba16f641326a0037301c325c1f939f7107336` covers the chat widget, idle effects and post-content effects chunks plus 12 contiguous source excerpts below. All 15 parsed. An alias-analysis limit affected the long chat module starting at 19,310,266. Runtime paths, dynamic references and server decisions remain unverified.

```text
16284321–16287200   16287200–16287474   16702648–16703147
17070300–17075789   17819193–17820175   18764745–18772475
19145774–19146171   19304174–19304486   19310266–19415085
19484062–19484157   21165974–21166682   24885824–24899759
```

Offsets use exclusive ends. See the [implemented scope and broader proposal](muse-return-briefing.md#implemented-scope) for the local design.
