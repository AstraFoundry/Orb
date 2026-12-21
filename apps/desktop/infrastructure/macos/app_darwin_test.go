package macos

import "testing"

// Resolve installed macOS apps without changing focus or launching them.
func TestResolveSystemApplication(t *testing.T) {
	for name, id := range map[string]string{
		"系统设置":                "com.apple.systempreferences",
		"System Settings":     "com.apple.systempreferences",
		"Safari":              "com.apple.Safari",
		"https://example.com": "",
		"/System/Applications/System Settings.app": "",
	} {
		if target := ResolveApp(t.Context(), name); target.Bundle != id {
			t.Errorf("%s: got %q, want %q", name, target.Bundle, id)
		}
	}
}
