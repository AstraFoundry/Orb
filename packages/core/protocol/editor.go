package protocol

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// TextUnits matches the AX length bound even when an edit adds non-BMP characters.
func TextUnits(value string) int {
	units := 0
	for _, r := range value {
		units += utf16.RuneLen(r)
	}
	return units
}

// ValidEditorDocument keeps both the old and new line reviewable. Newlines can exist in
// the surrounding document but are never selected or sent as input.
func ValidEditorDocument(value string) bool {
	if len(value) > 4096 || !utf8.ValidString(value) || TextUnits(value) > 1024 || strings.TrimSpace(value) == "" {
		return false
	}
	for line := range strings.SplitSeq(value, "\n") {
		if utf8.RuneCountInString(line) > 120 || strings.ContainsFunc(line, UnsafeEditorCharacter) {
			return false
		}
	}
	return true
}

// UnsafeEditorCharacter rejects controls and hidden separators in a line.
func UnsafeEditorCharacter(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}
