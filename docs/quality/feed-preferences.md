# Feed preferences · verification and baseline

[ADR 034](../decisions/034-feed-preferences.md) separates a reader's approved instructions, temporary votes and discussion. A passing test must preserve those boundaries during navigation, publication, retries and restart.

## Repeat the checks

From the repository root with Go 1.27.3, run the following commands. They require no credentials, provider, running daemon or microphone.

```sh
go test ./apps/desktop/ui/app ./apps/desktop/ui/shared/runtime -run 'TestFeedEditFlow|TestFeedReviewFlow|TestFeedPreviewOnly' -count=1
go test ./apps/desktop/bootstrap -run '^TestIndependentLiveProducts$' -count=1
go test ./packages/core/editorial ./apps/orbd/infrastructure/surface ./apps/orbd/infrastructure/store
go test -tags orbqta ./qta/cases/feed -count=1 -v
go test ./packages/core/editorial -run '^TestPreferenceAblation$' -bench '^BenchmarkPreferenceAblation$' -benchtime=1x -count=1
```

| Boundary | Action and required outcome |
|---|---|
| [Native desktop](../../apps/desktop/ui/app/feed_edit_test.go) | Start in Feed with an unrelated draft. Click Edit, type at the end of the localized prompt and hit Enter. Require one submission and restoration of the old draft. Escape on a second edit restores without sending. Inject the assistant's page call, verify no write, click Apply and require exactly one new profile revision. |
| [Home review](../../apps/desktop/ui/app/feed_edit_test.go) | Check a Chinese preview at 1240 × 800, an English dark preview at 960 × 620 and a four-rule replacement in the small window. Verify that Cancel and Apply stay together above the composer, Apply is at least 40 DIP high and Escape dismisses an unfocused voice proposal. |
| [Proposal validation](../../apps/desktop/ui/shared/runtime/feed_preferences_test.go) | Reject empty, ambiguous, malformed or unsupported changes. A valid temporary replacement must show a replacement flag and expiry. The preview tool requires a user turn. |
| [Desktop transport](../../apps/desktop/bootstrap/surfaces_test.go) | Send a replacement through the desktop proposal action and authenticated local HTTP client. Verify the new revision, previous instructions and unchanged source grant in SQLite. |
| [Reader and journal](../../qta/cases/feed/edition_preferences_test.go) | Exercise authenticated handlers, SQLite, a deterministic source and model, the real publisher and JPEG decoding. Check stable vote timestamps, private thread isolation, explicit focus after restart, stale revision rejection, undo, forget, reset and stale command replay. |
| [Scheduled execution](../../apps/orbd/infrastructure/surface/preferences_test.go) | A writing change cannot produce another draft from unchanged evidence. A selection edit can reconsider a skipped source. Pause during generation prevents publication. Revoke during a run and ensure a late completion cannot recreate metadata. An expired cursor fails. |
| [Rules and feedback](../../packages/core/editorial/preferences_test.go) | Cover English and Chinese proposals, expiration, restoring earlier rules, legacy votes, caps, opposing votes, source reasons and bookmarks. |

The native test records the submitted text and supplies the tool call explicitly. The publication test supplies the research model's JSON. Neither measures the probability that a live model understands a particular request. To capture the native handoff, set `ORB_SNAPSHOT` to an existing absolute directory for the first test.

## Paired ablation

The [benchmark](../../packages/core/editorial/ablation_test.go) calls production Rank. The two independent switches are one initial like on a seen network story and two approved temporary focus changes. The control disables both on the **same implementation**. The [earlier ranker comparison](../research/feed-preference-memory.md#controlled-ranking-experiment) separately measures the historical unbounded time horizon.

For each of 32 matched seeds, add four network and four astronomy items daily from two sources. Shuffle the eight publication times using the same seed in each arm. Space the items one minute or one hour apart. Mark the top three seen each day. Keep the full history. The 30-day run stops during the first focus window. The 90-day run switches focus and includes a final 30 days without instructions.

| Arm | First week, network / 672 at 1 min | First week, network / 672 at 60 min | Days 16–30, requested / 1,440 | Days 16–60, requested / 4,320 |
|---|---:|---:|---:|---:|
| Neither | 328 | 328 | 717 | 2,134 |
| Like only | 448 | 429 | 717 | 2,134 |
| Approved focus only | 328 | 328 | 1,440 | 4,320 |
| Both | 448 | 429 | 1,440 | 4,320 |

- The final two columns agree across spacings. The target is astronomy on days 16–45 and network on days 46–60. Approval raises 90-day focus-window coverage from 49.4% to 100% in this balanced pool.
- The one-time like raises first-week coverage from 48.8% to 66.7% at one minute and 63.8% at one hour. On days 8–15 all arms return 391 network items in 768 slots. Including days 61–90, the count is 1,847 in 3,648 slots.
- All 16 configurations return zero stale slots and zero single-topic days in neutral periods. A stale slot is already seen or at least 24 hours old. Neutral days have no active signal or requested target.
- These are paired synthetic counts. There are only two topics and enough fresh material to fill every slot. Full coverage can also mean low diversity. The numbers establish timing and direction of ranking changes. Human utility, writing quality and effectiveness under scarce evidence remain open.

## Additional integration observations

On Linux, a separate accelerated journal run moved the per-source check time back before each eligible check. Over 90 distinct inputs it issued 270 scans, fetched 180 times and generated 90 illustrated articles. Each cycle included one immediate repeat and one eligible repeat with unchanged content. It checked the changed instruction on cycle 16 and exclusion of a private comment. Vote expiry is covered by the simulated clock above. This was a local diagnostic with a deterministic model.

For a reader smoke test, open two illustrated stories in the embedded reader. At 375, 600 and 1100 px verify full summary and headline text, decoded images and keyboard reachability. Vote, undo, discuss, then use Edit from the comment, the header and settings. Only the comment should carry text. Confirm the profile revision has stayed fixed. Reject an oversized import, then apply a temporary `only` rule. After it expires, refresh using the banner and require both articles again. The automated development pass used Chromium with a local bridge to Go and SQLite. Repeat on macOS WebKit with real navigation before release.

For the live pass, keep the same authorized sources and model version. Ask by voice and keyboard for temporary coverage, a reversal, an exclusion and a writing preference. Include a quoted request, an unrelated question and a refusal. Require zero unapproved writes. Check interruption, recognition, cursor placement, stale replies, persistence and the next due edition separately. Blind judges to the arm when scoring relevance, factual support and comprehension. Record time to first useful edition and cost per useful article. Keep those scores separate from the replay.
