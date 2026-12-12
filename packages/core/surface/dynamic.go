package surface

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// These checks reject common unsafe constructs in author-provided HTML. The
// response CSP and sandbox independently enforce isolation at render time.
var dynamicRules = []struct {
	pattern *regexp.Regexp
	message string
}{
	{regexp.MustCompile(`(?is)<script\b(?:[^>"']|"[^"]*"|'[^']*')*?[\s/]src\s*[=/>]`), "Inline scripts in dynamic assets."},
	{regexp.MustCompile(`(?i)\bhttps?\s*:[\s\\/]*[/\\]|(?:href|src|srcset|action)\s*=\s*["']?\s*//|(?:url|fetch)\(\s*["'\x60]?\s*//`), "Remove external network URLs from the dynamic asset."},
	{regexp.MustCompile(`(?is)\b(?:localStorage|sessionStorage)\b|\bdocument\s*(?:\.\s*cookie\b|\[\s*["']cookie["']\s*\])`), "Remove cookie and browser storage access from the dynamic asset."},
	{regexp.MustCompile(`(?is)<(?:base|iframe|frame|object|embed)\b|<meta\b[^>]*\bhttp-equiv\b`), "Remove nested frames, base URLs, and HTTP directives from the dynamic asset."},
}

func ValidateDynamicAsset(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: dynamic HTML is empty", ErrInvalid)
	}
	source := strings.ReplaceAll(html.UnescapeString(string(data)), "\x00", "")
	for _, rule := range dynamicRules {
		if rule.pattern.MatchString(source) {
			return fmt.Errorf("%w: %s", ErrInvalid, rule.message)
		}
	}
	return nil
}

// SandboxToken confines the credential visible to an iframe to one asset.
func SandboxToken(secret, escapedPath string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("orb-sandbox-v1:" + escapedPath))
	return hex.EncodeToString(mac.Sum(nil))
}
