package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/coder/acp-go-sdk"
	"orb.local/core/domain"
)

const geminiProblem = "Gemini CLI now runs through Antigravity"
const didntAnswer = "Didn't answer"

// problemErr is a user-facing sentence that still unwraps to the cause.
type problemErr struct {
	text  string
	cause error
}

func (e *problemErr) Error() string { return e.text }

func (e *problemErr) Unwrap() error { return e.cause }

func asProblem(err error) error {
	if err == nil {
		return nil
	}
	var pe *problemErr
	if errors.As(err, &pe) {
		return err
	}
	return &problemErr{text: readable(err), cause: err}
}

func readable(err error) string {
	if err == nil {
		return "The agent failed."
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return didntAnswer
	}
	var re *acp.RequestError
	if !errors.As(err, &re) {
		return clip(err.Error(), 200)
	}
	msg := strings.TrimSpace(re.Message)
	dataText := vendorText(re.Data)
	blob := strings.ToLower(msg + " " + dataText + " " + string(re.Data))
	if strings.Contains(blob, "usage_limit_exceeded") || strings.Contains(blob, "usage limit") {
		if human(msg) {
			return clip(msg, 240)
		}
		if human(dataText) {
			return clip(dataText, 240)
		}
		return "Codex usage limit reached."
	}
	if human(msg) {
		return clip(msg, 240)
	}
	if human(dataText) {
		return clip(dataText, 240)
	}
	if msg != "" && !genericRPC(msg) {
		return clip(msg, 240)
	}
	return "The agent failed."
}

func human(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && !genericRPC(s)
}

func genericRPC(msg string) bool {
	switch strings.ToLower(strings.TrimSpace(msg)) {
	case "internal error", "invalid params", "invalid request", "parse error",
		"method not found", "authentication required", "request cancelled",
		"error", "unknown":
		return true
	default:
		return false
	}
}

func vendorText(raw json.RawMessage) string {
	raw = bytesTrim(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	return walkVendor(v, 0)
}

func walkVendor(v any, depth int) string {
	if depth > 4 {
		return ""
	}
	switch t := v.(type) {
	case string:
		if genericRPC(t) || strings.Contains(t, "usage_limit_exceeded") {
			return ""
		}
		return strings.TrimSpace(t)
	case map[string]any:
		for _, key := range []string{"message", "error", "detail", "details", "error_description"} {
			if s, ok := t[key].(string); ok && human(s) {
				return strings.TrimSpace(s)
			}
		}
		for _, val := range t {
			if s := walkVendor(val, depth+1); s != "" {
				return s
			}
		}
	case []any:
		for _, val := range t {
			if s := walkVendor(val, depth+1); s != "" {
				return s
			}
		}
	}
	return ""
}

func bytesTrim(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func rpcCode(err error) (int, bool) {
	var re *acp.RequestError
	if !errors.As(err, &re) {
		return 0, false
	}
	return re.Code, true
}

func isAuthRequired(err error) bool {
	code, ok := rpcCode(err)
	return ok && code == -32000
}

func geminiBlocked(id domain.AgentID, err error) bool {
	if id != "gemini" || !isAuthRequired(err) {
		return false
	}
	var re *acp.RequestError
	if !errors.As(err, &re) {
		return false
	}
	blob := strings.ToLower(re.Message + " " + string(re.Data))
	return strings.Contains(blob, "antigravity") || strings.Contains(blob, "no longer supported")
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return strings.TrimSpace(s)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return clip(s, 180)
}
