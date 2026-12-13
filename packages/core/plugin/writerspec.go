package plugin

// WriterSpec is the part of the plugin spec a writer needs. It is a compact
// copy of docs/plugins/spec.md and self-improvement.md, kept here so the
// orb_plugin_spec tool does not read the docs tree.
func WriterSpec() string {
	return writerSpec
}

const writerSpec = `Orb plugin spec (v1), for writing a draft.

A plugin is a folder with orb-plugin.json (spec 1, id, name, version, description, permissions, contributes).
The id is lowercase letters, digits and dashes. Ids starting with orb. are reserved. Protected built-ins (orb.approval, orb.plugins, orb.evals) take no patches and cannot be rewritten.
Drafts live in plugins/.drafts/<id>/ and are never loaded. One draft per plugin. At most three check or eval rounds; after that the draft is reported, not proposed.

Contributions:
- prompts: a Markdown list in one slot (voice.persona, voice.instructions, agent.main, agent.worker, surface.writing, memory.consolidate). Each bullet ends with <!-- id: name -->. A new generation adds, edits or drops bullets. It does not replace the fragment. An Orb-written generation keeps at least half of the previous bullet ids. Needs harness.
- patches: settings of another plugin, inside that plugin's schema. Protected targets are refused. Needs harness when the target is built in.
- connectors: a local command inside the folder (needs exec) or an https URL (needs network:<host>). secret names a Keychain entry and needs secrets:<entry>. The host passes it; the plugin never reads the Keychain.
- hooks: a command on tool.before, tool.after, turn.user, turn.done, task.done, goal.opened, goal.done, feed.posted, session.start. tool.before may return {"decision":"deny","reason":"…"}. Hooks narrow; they never widen. Needs exec.
- triggers: cron, interval, once, file_watch, url_watch, session_finished. They start disarmed.
- cards, pages, blocks, tools, themes: need window. A page is ui/*.json (Orb View: stack, text, stat, button, …) or one HTML file with no network. A tool has a name, a description, risk read|write|destructive, and an action.
- evals: evals/*.jsonl, one JSON object per line: {"id","say" or "view","expect":{"tool","args","reply_max_chars","contains","valid"}}. At most 60.

Permissions are asked in the Feed, never in chat: exec, network:<host>, files.read, files.write, feed, speak, settings, harness, window, secrets:<entry>.

A candidate goes on only when it regresses no frozen case and improves its own target. New plugins and new permissions are always asked. auto may ship a passing change that asks for nothing new. A proactive turn may draft and must not propose. Do not edit the frozen suite, the history, or the Self-improvement setting.
`
