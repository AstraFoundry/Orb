package borrow

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// sensitiveFlag matches an argv flag whose following argument is a secret.
var sensitiveFlag = regexp.MustCompile(`(?i)(^|[^a-z])(access[-_]?token|api[-_]?key|token|secret|password|authorization)([^a-z]|$)`)

// inlineSecret matches KEY=value or KEY: value inside a single argument.
var inlineSecret = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|token|secret|password|authorization)\s*[:=]\s*"?([^"\s]+)"?`)

type kept struct {
	account string
	value   string
}

func redactArgs(server string, args []string) ([]string, []kept) {
	out := append([]string(nil), args...)
	var secrets []kept
	for i, arg := range args {
		if i > 0 && isSensitiveFlag(args[i-1]) && !strings.HasPrefix(arg, "-") {
			out[i] = "<redacted>"
			secrets = append(secrets, kept{account: argAccount(server, i), value: arg})
			continue
		}
		loc := inlineSecret.FindStringSubmatchIndex(arg)
		if loc == nil {
			continue
		}
		val := arg[loc[4]:loc[5]]
		if val == "" || val == "<redacted>" {
			continue
		}
		out[i] = arg[:loc[4]] + "<redacted>" + arg[loc[5]:]
		secrets = append(secrets, kept{account: argAccount(server, i), value: val})
	}
	return out, secrets
}

func isSensitiveFlag(arg string) bool {
	if !strings.HasPrefix(arg, "-") {
		return false
	}
	name := arg
	if strings.HasPrefix(name, "--") {
		name = name[2:]
	} else if strings.HasPrefix(name, "-") {
		name = name[1:]
	}
	if i := strings.IndexAny(name, "=:"); i >= 0 {
		name = name[:i]
	}
	return sensitiveFlag.MatchString(name)
}

func envSecrets(server string, env map[string]string) (keys []string, secrets []kept) {
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if env[k] == "" {
			continue
		}
		secrets = append(secrets, kept{
			account: envAccount(server, k),
			value:   env[k],
		})
	}
	return keys, secrets
}

func headerSecrets(server string, headers map[string]string) (keys []string, secrets []kept) {
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if headers[k] == "" {
			continue
		}
		secrets = append(secrets, kept{
			account: headerAccount(server, k),
			value:   headers[k],
		})
	}
	return keys, secrets
}

func envAccount(name, key string) string {
	return fmt.Sprintf("mcp/%s/%s", sanitizeAccount(name), key)
}

func headerAccount(name, key string) string {
	return fmt.Sprintf("mcp/%s/header/%s", sanitizeAccount(name), key)
}

func argAccount(name string, index int) string {
	return fmt.Sprintf("mcp/%s/arg/%d", sanitizeAccount(name), index)
}

func sanitizeAccount(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\n", "")
	name = strings.ReplaceAll(name, "\r", "")
	return name
}
