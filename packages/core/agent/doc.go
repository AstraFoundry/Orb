// Package agent is Orb's Main Agent: its own loop on a BYOK model
// (llm.Model) that understands intent, keeps global context (conversation,
// memory, perception, every task and agent session), plans, and dispatches
// work across mounted agents through the gateway — the master in the
// DeepSeek SuperAgent master–slave scheme. The realtime layer hands it work
// through spawn_thinking; it never blocks the conversation and reports back
// through task results and deliveries. See docs/decisions/007.
package agent
