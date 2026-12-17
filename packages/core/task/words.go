package task

import (
	"strings"
	"unicode/utf8"
)

// PermissionWords reads a short reply as a permission answer when it clearly
// is one. ok is false when the words are steering, or anything longer than
// a bare decision.
func PermissionWords(text string) (value string, ok bool) {
	text = normalizeWords(text)
	if text == "" {
		return "", false
	}
	switch {
	case wordAlways[text]:
		return "allow-always", true
	case wordOnce[text]:
		return "allow-once", true
	case wordReject[text]:
		return "reject", true
	default:
		return "", false
	}
}

func normalizeWords(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	// Only a bare answer can settle a pending decision. A single sentence
	// ending is optional. Preserve questions, quotations and hesitation.
	if strings.ContainsAny(text, "\r\n") {
		return ""
	}
	if last, n := utf8.DecodeLastRuneInString(text); strings.ContainsRune(".!。！", last) {
		text = text[:len(text)-n]
	}
	return strings.Join(strings.Fields(text), " ")
}

var wordOnce = map[string]bool{
	"可以": true, "好": true, "行": true, "好的": true, "允许": true,
	"可以一次": true, "只一次": true, "只跑一次": true, "可以但只跑一次": true, "跑一次": true,
	"yes": true, "ok": true, "okay": true, "allow": true, "allow once": true,
	"once": true, "sure": true, "go ahead": true, "yep": true,
}

var wordAlways = map[string]bool{
	"始终允许": true, "一直允许": true, "都允许": true, "总是允许": true,
	"这个目标可以": true, "这个目标始终允许": true,
	"always": true, "always allow": true, "allow always": true,
	"for this goal": true, "always for this goal": true,
}

var wordReject = map[string]bool{
	"别跑": true, "不要": true, "不行": true, "拒绝": true, "别": true, "不准": true, "不用": true,
	"no": true, "don't": true, "do not": true, "reject": true, "deny": true, "stop": true, "nope": true,
}
