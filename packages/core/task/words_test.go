package task

import "testing"

func TestPermissionWordsRequireBareDecision(t *testing.T) {
	for _, text := range []string{
		"Always?", "始终允许？", "好？", "No?", "Yes?!", "？允许", "allow once?",
		"\"always\"", "'yes'", "“always”", "‘拒绝’", "“始终允许”。", "「好」",
		"always...", "okay…", "yes,", "allow\nalways", "Not always.", "Try once?",
	} {
		if value, ok := PermissionWords(text); ok || value != "" {
			t.Errorf("%q settled a permission with %q", text, value)
		}
	}
	for text, want := range map[string]string{
		" YES. ": "allow-once", "好！": "allow-once", "只一次": "allow-once",
		"Always allow.": "allow-always", "始终允许。": "allow-always",
		" don't! ": "reject", "Do  not.": "reject", "拒绝": "reject",
	} {
		if value, ok := PermissionWords(text); !ok || value != want {
			t.Errorf("%q got %q, want %q", text, value, want)
		}
	}
}
