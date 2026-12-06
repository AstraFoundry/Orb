// Package agent implements Orb's Main Agent on a BYOK model.
//
// Like DeepSeek SuperAgent's prompts/orchestrator.md and src/executor/dsh.ts,
// the Main Agent routes scoped work to subordinate agents and uses their
// reports for the final handoff. qwen-audio-agent's
// server/src/frontend/tools/spawn-thinking-tool.mjs supplies the admission
// boundary, and server/src/core/work-conversation-context.mjs supplies bounded
// reference dialogue. Qwen-Live-Harness's src/memory/tools.ts and
// src/orchestrator/live-session.ts inform context injection and final-result
// delivery.
//
// Orb puts its own reasoning model between realtime and multiple mounted
// agents. The task manager runs the worker after admission and owns the receipt,
// permissions and cancellation. The worker joins dispatched turns inside
// that task, while realtime remains independent and delivers only its result.
// Submitting a subordinate turn releases task admission, as qwen-audio-agent's
// docs/architecture/deep-dive.md §7 does once delegation is established, and
// the receipt stays delegated until final synthesis.
package agent
