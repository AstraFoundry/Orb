package task

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// ReadOnly reports whether a permission is a read under the allow-reads
// policy: an ACP read, search, or think; a fetch of an HTTP URL with no
// side effects; or an execute whose command only reads. The check is
// conservative: redirects, pipes into shells, command substitution, and
// sudo are refused even when the rest of the line looks harmless.
func ReadOnly(kind, title, detail string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	text := strings.TrimSpace(detail)
	if text == "" {
		text = strings.TrimSpace(title)
	}
	switch kind {
	case "read", "search", "think":
		return true
	case "fetch":
		return fetchReadOnly(text)
	case "execute", "other", "":
		return text != "" && ReadOnlyCommand(text)
	default:
		return false
	}
}

// ReadOnlyCommand reports whether a shell command line only reads.
// Compound commands (&&, ||, ;) are allowed only when every part is.
func ReadOnlyCommand(line string) bool {
	parts, ok := splitShell(line)
	if !ok || len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		argv := tokenize(part)
		if len(argv) == 0 || !readOnlyArgv(argv[0], argv[1:]) {
			return false
		}
	}
	return true
}

var httpURL = regexp.MustCompile(`https?://[^\s<>"']+`)

func fetchReadOnly(text string) bool {
	low := strings.ToLower(text)
	for _, bad := range []string{
		"-x post", "-x put", "-x delete", "-x patch",
		"--data", " -d ", "--request", "--upload",
		"method=post", "method=put", "method=delete", "method=patch",
	} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	found := httpURL.FindAllString(text, -1)
	if len(found) == 0 {
		return false
	}
	for _, raw := range found {
		raw = strings.TrimRight(raw, ".,);]")
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil {
			return false
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return false
		}
	}
	return true
}

// never is a command that is refused even as `--version`.
var never = map[string]bool{
	"sudo": true, "su": true, "doas": true,
	"rm": true, "mv": true, "cp": true, "dd": true, "tee": true,
	"chmod": true, "chown": true, "chgrp": true, "ln": true, "install": true,
	"xargs": true, "eval": true, "exec": true, "source": true, "env": true,
	".": true,
}

// interpreters are refused unless the arguments are only a version or help flag.
var interpreters = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "fish": true, "ksh": true,
	"python": true, "python3": true, "perl": true, "ruby": true, "node": true,
	"osascript": true,
}

var readCmds = map[string]bool{
	"ls": true, "dir": true, "cat": true, "head": true, "tail": true,
	"pwd": true, "whoami": true, "uname": true, "which": true, "whereis": true,
	"type": true, "file": true, "stat": true, "wc": true, "echo": true,
	"printf": true, "true": true, "false": true, "date": true, "id": true,
	"printenv": true, "basename": true, "dirname": true, "realpath": true,
	"readlink": true,
}

func readOnlyArgv(cmd string, args []string) bool {
	base := commandBase(cmd)
	if base == "" || never[base] {
		return false
	}
	// A command named by path (./build.sh, /tmp/x) is a file the agent may
	// have written; only names resolved on PATH are trusted to just read.
	if strings.ContainsAny(strings.Trim(strings.TrimSpace(cmd), `"'`), `/\`) {
		return false
	}
	if versionOnly(base, args) {
		return true
	}
	if interpreters[base] {
		return false
	}
	switch base {
	case "command":
		return len(args) == 2 && (args[0] == "-v" || args[0] == "-V") && commandBase(args[1]) != "" && !strings.ContainsAny(args[1], "|&;<>$`")
	case "git":
		return gitReadOnly(args)
	case "go":
		return goReadOnly(args)
	}
	if listsModels(base, args) {
		return true
	}
	return readCmds[base] && !writeArgs(args)
}

func commandBase(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" || cmd == "." {
		return cmd
	}
	cmd = strings.Trim(cmd, `"'`)
	base := cmd
	if i := strings.LastIndexAny(cmd, `/\`); i >= 0 {
		base = cmd[i+1:]
	}
	return strings.ToLower(base)
}

// versionOnly reports a version or help invocation. Bare `help` or
// `version` words are left to the per-tool rules (git, go): for make, just
// or npm they name a target that runs arbitrary code. Short -v/-V mean
// verbose for many tools (pytest -v runs the suite), so they count only
// for tools where they print the version.
func versionOnly(base string, args []string) bool {
	if len(args) != 1 {
		return false
	}
	switch args[0] {
	case "--version", "-version", "--help", "-help", "-h":
		return true
	case "-v":
		return shortV[base]
	case "-V":
		return shortV[base] || shortCapV[base]
	}
	return false
}

// shortV are tools whose -v prints the version and exits.
var shortV = map[string]bool{
	"node": true, "npm": true, "npx": true, "pnpm": true, "yarn": true, "bun": true,
	"deno": true, "ruby": true, "claude": true, "codex": true, "cursor-agent": true,
	"gemini": true, "opencode": true, "ollama": true, "gcc": true, "clang": true,
}

// shortCapV are tools whose -V (only) prints the version.
var shortCapV = map[string]bool{"python": true, "python3": true, "rustc": true, "cargo": true}

func gitReadOnly(args []string) bool {
	i := 0
	for i < len(args) {
		switch args[i] {
		case "--no-pager", "--paginate":
			i++
			continue
		case "-C":
			if i+1 >= len(args) {
				return false
			}
			i += 2
			continue
		default:
			if strings.HasPrefix(args[i], "-") {
				return false
			}
			goto sub
		}
	}
	return false
sub:
	name := args[i]
	rest := args[i+1:]
	if writeArgs(rest) {
		return false
	}
	switch name {
	case "status", "log", "diff", "show", "rev-parse", "describe", "ls-files", "blame", "shortlog", "version", "help":
		return true
	case "branch":
		return !hasAny(rest, "-d", "-D", "-m", "-M", "--delete", "--move", "--set-upstream-to")
	case "remote":
		return len(rest) == 0 || rest[0] == "-v" || rest[0] == "--verbose"
	default:
		return false
	}
}

func goReadOnly(args []string) bool {
	if len(args) == 0 || writeArgs(args[1:]) {
		return false
	}
	switch args[0] {
	case "version", "list", "doc", "help":
		return true
	case "env":
		for _, arg := range args[1:] {
			if arg == "-w" || arg == "-u" || strings.Contains(arg, "=") {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// listsModels allows a model listing: `<tool> models`, `<tool> --list-models`,
// `<tool> models list`, `ollama list|ps`. Every argument has to be part of
// the listing, so `kubectl delete models` stays refused.
func listsModels(cmd string, args []string) bool {
	if len(args) == 0 || len(args) > 3 {
		return false
	}
	if cmd == "ollama" && len(args) == 1 && (args[0] == "list" || args[0] == "ps") {
		return true
	}
	named := false
	for _, arg := range args {
		switch low := strings.ToLower(arg); {
		case low == "models" || low == "list-models" || low == "--list-models":
			named = true
		case low == "list" || low == "ls" || low == "--json":
		default:
			return false
		}
	}
	return named
}

func writeArgs(args []string) bool {
	for _, arg := range args {
		low := strings.ToLower(arg)
		switch {
		case low == "-o" || low == "--output" || strings.HasPrefix(low, "--output="):
			return true
		case strings.HasPrefix(low, "--out=") || low == "--outfile" || strings.HasPrefix(low, "--outfile="):
			return true
		case low == "--delete" || low == "--force" || strings.HasPrefix(low, "--exec"):
			return true
		}
	}
	return false
}

func hasAny(args []string, flags ...string) bool {
	for _, arg := range args {
		for _, flag := range flags {
			if arg == flag {
				return true
			}
		}
	}
	return false
}

// splitShell splits a command on &&, ||, ;, and newlines. ok is false when
// the line redirects, pipes, substitutes, backgrounds, or uses sudo's tricks.
func splitShell(line string) ([]string, bool) {
	var parts []string
	var cur strings.Builder
	inSingle, inDouble := false, false
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteRune(r)
			continue
		}
		if r == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteRune(r)
			continue
		}
		if inSingle || inDouble {
			cur.WriteRune(r)
			continue
		}
		switch r {
		case '\\', '`':
			return nil, false
		case '$':
			if i+1 < len(rs) && (rs[i+1] == '(' || rs[i+1] == '{') {
				return nil, false
			}
			cur.WriteRune(r)
		case '|':
			if i+1 < len(rs) && rs[i+1] == '|' {
				parts = append(parts, cur.String())
				cur.Reset()
				i++
				continue
			}
			return nil, false
		case '&':
			if i+1 < len(rs) && rs[i+1] == '&' {
				parts = append(parts, cur.String())
				cur.Reset()
				i++
				continue
			}
			return nil, false
		case '>', '<':
			return nil, false
		case ';', '\n':
			parts = append(parts, cur.String())
			cur.Reset()
		case '#':
			parts = append(parts, cur.String())
			return dropEmpty(parts), true
		default:
			cur.WriteRune(r)
		}
	}
	if inSingle || inDouble {
		return nil, false
	}
	parts = append(parts, cur.String())
	return dropEmpty(parts), true
}

func dropEmpty(parts []string) []string {
	out := parts[:0]
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			out = append(out, part)
		}
	}
	return out
}

// NotableCommand picks the part of a shell line worth showing: a version or
// help invocation when the line has one, otherwise the last part. intent is
// version, help, or run.
func NotableCommand(line string) (shown, intent string) {
	parts, ok := splitShell(line)
	if !ok || len(parts) == 0 {
		return clipCommand(strings.TrimSpace(line)), "run"
	}
	pick := parts[len(parts)-1]
	for _, part := range parts {
		argv := tokenize(part)
		if len(argv) > 1 && versionOnly(commandBase(argv[0]), argv[1:]) {
			pick = part
			break
		}
	}
	argv := tokenize(pick)
	shown = clipCommand(strings.Join(argv, " "))
	return shown, commandIntent(argv)
}

func commandIntent(argv []string) string {
	if len(argv) < 2 {
		return "run"
	}
	help, version := false, false
	for _, arg := range argv[1:] {
		switch strings.ToLower(arg) {
		case "--help", "-help", "-h", "help":
			help = true
		case "--version", "-version", "-v", "-V", "version":
			version = true
		}
	}
	switch {
	case version:
		return "version"
	case help:
		return "help"
	default:
		return "run"
	}
}

func clipCommand(s string) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) > 80 {
		return string(rs[:80]) + "…"
	}
	return string(rs)
}

func tokenize(line string) []string {
	var out []string
	var cur strings.Builder
	inSingle, inDouble := false, false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range line {
		switch {
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case unicode.IsSpace(r) && !inSingle && !inDouble:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}
