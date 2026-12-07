// Package memory keeps Orb's long-term context across sessions and agents:
// Markdown scopes in selectable libraries (`user` = the user's directives,
// `memory` = durable facts, never instructions), atomic read/append/replace
// operations, a session-end extractor that consolidates what explicit writes
// missed, and retrieval for the Main Agent's context. Retrieval injects at
// most 2000 runes per scope. A store that implements UndoStore can restore the
// previous committed pair. Aligned with
// qwen-audio-agent's memory module and Qwen-Live-Harness's memory libraries.
package memory
