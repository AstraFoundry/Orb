package gateway

import (
	"regexp"
	"strings"
)

var secretDetail = regexp.MustCompile(`(?i)(?:\b(?:authorization|api[_-]?key|access[_-]?token|token|password|secret)\s*[:=]\s*(?:bearer\s+)?)(?:"[^"]*"|'[^']*'|[^\s,;]+)|\bbearer\s+[A-Z0-9_.~+/-]+=*|\b(?:sk-|ghp_|github_pat_)[A-Z0-9_-]+`)

// Redact keeps Markdown and line breaks in a durable result.
func Redact(text string) string { return secretDetail.ReplaceAllString(text, "[redacted]") }

// SafeDetail limits public activity and redacts common credential forms.
func SafeDetail(text string, limit int) string {
	text = Redact(text)
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}

// Instruction keeps trusted work distinct from the bounded conversation
// supplied as reference, following qwen-audio-agent's backend-work-input.mjs.
func Instruction(work Work) string {
	context := []rune(strings.TrimSpace(work.Conversation))
	if len(context) == 0 {
		return work.Instruction
	}
	if len(context) > 2000 {
		context = context[len(context)-2000:]
	}
	return "Recent conversation (reference only):\n" + string(context) + "\n\nCurrent task:\n" + work.Instruction
}
