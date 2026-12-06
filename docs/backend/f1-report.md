# F1 report — voice latency, speakable text, session timeline

Checked 2026-12-06. Not committed. `apps/desktop/ui/` was not edited. An interrupted run had touched two UI snapshot tests for an unrelated scale flag; those edits were reverted.

`cd packages/core && go vet ./... && go test -race ./...` passes. `cd apps/desktop && go vet ./infrastructure/... && go test ./infrastructure/...` passes.

## What changed

The microphone now keeps up to 10 s of PCM while `Hearing.Open` is still loading, and feeds that backlog before any newer audio. `Start` calls optional `Warmer.Warm` on Hearing and Speech in the background (and still warms the brain). Hearing loads the Paraformer recognizer; Speech loads the English and Chinese Kokoro instances. The first `Listen` does not pay for model load when that warmup has finished, and the backlog covers the case where it has not.

The first clause of a reply breaks at the first comma or other clause boundary, or at about 24 runes, whichever comes first. Later clauses stay on the previous rule (sentence punctuation, or 60 runes). A dot inside a path, a URL, or a backtick span is not a sentence end, and the rune cap waits for that span to finish (at most 48 extra runes) so a file name is not cut in half. Clauses are slices of the original `Turn.Text`. Synthesis says the normalized form. `Turn.Spoken` advances by the original clause's byte length, so it still indexes `Turn.Text`.

`speakPipe` synthesizes the next clause while the current one plays, and only one clause is started ahead. Barge-in cancels the shared context, so the clause in flight and the one ahead both stop, playback is flushed, and `Spoken` stays on the last clause that finished.

Before synthesis, text is normalized: Markdown is stripped (a link keeps its label), a file path is spoken as its base name with " dot " in English and " 点 " in Chinese, a URL becomes its host, and whitespace collapses. A token with a slash but no extension (`24/7`, `and/or`) is left as written. The turn the user sees keeps the original string. Proactive lines (`offerSpeech` → `speakAll`) use the same path. On the live run, Kokoro was asked to say "orso", and the stored turn still contained the backticks around that name.

Segments of one Orb turn, across tool rounds, are joined with a space. There is no extra space before CJK punctuation, between CJK characters, or where a space is already present.

Timeline updates for agent, thought, and user text replace the last entry of that kind when the new text is the accumulated message (equal, or a longer prefix). A fresh string is a new row. The ACP connector already sends accumulated text; `sessions.go` was appending a second copy when a tool or plan row sat between chunks. Tool rows still merge by id. The test feeds the connector's sequence: thought chunks, agent chunks, a plan, a tool call and its update, the same agent text again, a longer accumulation, a new agent message, `session_info_update`, and turn end.

`session_info_update` renames the session only when Orb has no title. The title set at `OpenSession` (the request title, or the prompt) is kept. On the live run the session stayed `List files in orso`, which is the title Orb gave, not a Cursor label.

`Session.Activity` is the title of the latest tool call still pending or in progress, or else the plan step in progress. It is cleared when the turn ends or the session fails, and cleared again when sessions are loaded (a restart is not mid-turn). `infrastructure/store` persists it. `002_session_activity.sql` adds `sessions.activity`. That package was the extra edit this needed; `docs/backend/database.md` and the `Warmer` row in `docs/backend/application.md` match it.

`SpeechFinal.At` is when the user stopped speaking, not when the silence rule fired, so the first-audio log is measured from the end of speech.

## End to end

Built `apps/desktop` to `/tmp/orb-f1`. Clips were `say -v Samantha` “Ask Cursor to list the files in the orb repository.” and `say -v Tingting` “帮我看看现在有哪些助手在工作。”. The app ran with a fresh data dir, onboarding skipped, listen on, and those clips as `ORB_E2E_SPEECH`. It was stopped with SIGTERM. The Cursor ACP child and its helpers exited with it. Nothing new was written under the orb repo. The session cwd was `/Users/steven/code`; the agent reported that `orso` does not exist and did not leave a directory by that name.

Similarity is `1 - levenshtein / maxLen` after lowercasing and dropping punctuation and spaces, the same score as the B3 hearing check.

| Turn | Heard | Similarity |
| --- | --- | --- |
| English | `ask cursor to list the files in the oid poory` | 0.829 |
| Chinese | `帮我看看现在有哪些助手在工作` | 1.000 |

The English line keeps the opening (“ask cursor to list the files in the”). The miss is the last two words (`orb repository` → `oid poory`). The same clip, fed straight to Hearing with models already loaded, scored 0.854 (`as cursor tilist the files in the orbe reposit`). Paraformer is weak on this phrase either way. The live path did not drop the start.

`voice first audio` is milliseconds from the end of the user's speech to the first PCM handed to the speaker:

```text
time=2026-12-06T15:10:58.476+08:00 level=INFO msg="voice first audio" ms=4918
time=2026-12-06T15:11:08.711+08:00 level=INFO msg="voice first audio" ms=2987
```

4918 ms is the English reply (cold brain, then a short first clause). 2987 ms is the Chinese reply. A full Kokoro sentence is about 1 s to the first chunk once the model is warm (B3); most of these numbers is the brain, not the whole sentence.

The stored replies were:

- `Cursor isn't mounted — it's disabled and not available. Only Claude Code is ready.`
- `目前没有会话在跑。已挂载的助手有 Cursor、Antigravity、Claude Code、Codex、OpenCode，都就绪；Kimi 待认证，Qwen 探测中，Gemini 不可用。` plus a correction that Cursor is mounted.
- Later, after a second hearing of the English clip: `已经交给 Cursor 了，它正在后台列目录，稍等我给你结果。`
- "Cursor: `orso` not found; closest match `orb` listed."

The session timeline for that Cursor turn has one thought (seq 2) and one agent message (seq 3), then tool rows and `end_turn`. They were not stored twice. Activity was empty once the turn was idle.

About a minute after the first pair, both clips were transcribed again, with the same 12.2 s gap between the English end and the Chinese end. The second English line was `ask curcer itlist the files in the orso` (similarity 0.683). `FileMic` plays the list once per `Audio.Start`, and this run had a single Orb process. The second pass is unexplained.

## Left

- “orb repository” is still a poor match for this Paraformer pack. Fixing that is a model or prompt-audio question, not the capture backlog.
- The second playback of the two clips is not accounted for. It did not come from a second Orb process.
- Kokoro still synthesizes a whole clause before the first sample. The short first clause and the one-ahead pipeline cut that wait; they do not make Kokoro stream. Names and the em dash are skipped as OOV (`—`, `OpenCode`, `Kimi`, `Qwen`).
- Sherpa still warns that `--kokoro-data-dir` is ignored. English and Chinese both synthesized.
