package borrow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

func readLimited(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(n)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > n {
		b = b[:n]
	}
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}), nil
}

// stripJSONC removes // and /* */ comments that sit outside strings so
// Qwen-style settings files parse as JSON.
func stripJSONC(s string) string {
	var b strings.Builder
	inStr := false
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(s) {
			if s[i+1] == '/' {
				i += 2
				for i < len(s) && s[i] != '\n' {
					i++
				}
				if i < len(s) {
					b.WriteByte('\n')
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < len(s) {
					i++
				}
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

func unmarshalJSONC(b []byte, dest any) error {
	return json.Unmarshal([]byte(stripJSONC(string(b))), dest)
}

func unmarshalTOML(b []byte, dest any) error {
	return toml.Unmarshal(b, dest)
}

func splitFrontmatter(s string) (map[string]string, string) {
	s = strings.TrimPrefix(s, "\uFEFF")
	if !strings.HasPrefix(s, "---") {
		return nil, s
	}
	rest := s[3:]
	if strings.HasPrefix(rest, "\r\n") {
		rest = rest[2:]
	} else if strings.HasPrefix(rest, "\n") {
		rest = rest[1:]
	} else {
		return nil, s
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, s
	}
	block := rest[:end]
	body := rest[end+len("\n---"):]
	body = strings.TrimPrefix(body, "\r\n")
	body = strings.TrimPrefix(body, "\n")
	return parseFrontmatter(block), body
}

func parseFrontmatter(block string) map[string]string {
	out := map[string]string{}
	lines := strings.Split(block, "\n")
	var key string
	var folded bool
	var buf []string
	flush := func() {
		if key == "" {
			return
		}
		out[key] = strings.TrimSpace(strings.Join(buf, " "))
		key, buf, folded = "", nil, false
	}
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if folded && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			buf = append(buf, strings.TrimSpace(line))
			continue
		}
		if folded {
			flush()
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" || strings.ContainsAny(k, " \t") {
			continue
		}
		v = strings.TrimSpace(v)
		if v == ">" || v == "|" {
			key = k
			folded = true
			continue
		}
		out[k] = unquote(v)
	}
	flush()
	return out
}

func unquote(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func firstHeading(s string) string {
	var fallback string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			return strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
		if fallback == "" {
			fallback = line
		}
	}
	return fallback
}

func asMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	default:
		return nil
	}
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	default:
		return ""
	}
}

func stringList(v any) []string {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		return strings.Fields(t)
	case []any:
		out := make([]string, 0, len(t))
		for _, el := range t {
			out = append(out, scalarString(el))
		}
		return out
	case []string:
		return append([]string(nil), t...)
	default:
		return nil
	}
}

func stringMap(v any) map[string]string {
	m := asMap(v)
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		out[k] = scalarString(val)
	}
	return out
}

func commandOf(m map[string]any) (string, []string) {
	switch c := m["command"].(type) {
	case string:
		return c, stringList(m["args"])
	case []any:
		parts := stringList(c)
		extra := stringList(m["args"])
		if len(parts) == 0 {
			return "", extra
		}
		return parts[0], append(parts[1:], extra...)
	default:
		return "", stringList(m["args"])
	}
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := scalarString(m[k]); s != "" {
			return s
		}
	}
	return ""
}

func enabledOf(m map[string]any) bool {
	v, ok := m["enabled"]
	if !ok {
		return true
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return !strings.EqualFold(t, "false")
	default:
		return true
	}
}

func transportOf(m map[string]any) string {
	switch strings.ToLower(firstString(m, "type", "transport")) {
	case "http", "remote":
		return "http"
	case "sse":
		return "sse"
	case "stdio", "local":
		return "stdio"
	}
	cmd, args := commandOf(m)
	if firstString(m, "url") != "" && cmd == "" && len(args) == 0 {
		return "http"
	}
	return "stdio"
}

func headerMap(m map[string]any) map[string]string {
	out := stringMap(m["headers"])
	extra := stringMap(m["http_headers"])
	if out == nil && extra == nil {
		return nil
	}
	if out == nil {
		out = map[string]string{}
	}
	for k, v := range extra {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return out
}

func envMap(m map[string]any) map[string]string {
	out := stringMap(m["env"])
	if out == nil {
		out = map[string]string{}
	}
	for _, name := range stringList(m["env_vars"]) {
		if _, ok := out[name]; !ok {
			out[name] = ""
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseServerJSON(raw json.RawMessage) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w", err)
	}
	return m, nil
}
