package acp

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// catalogEntry is one launch Orb knows how to start. The command is a PATH
// name plus arguments; Known resolves the name to an absolute path.
type Command struct {
	ID   string
	Name string
	Argv []string
}

// catalog is the launch list from the live probe, not a scan of PATH.
// Qwen's build on this Mac is broken-prone: it often never answers initialize.
var catalog = []Command{
	{ID: "cursor", Name: "Cursor", Argv: []string{"cursor-agent", "acp"}},
	{ID: "agy", Name: "Antigravity", Argv: []string{"agy", "acp"}},
	{ID: "claude", Name: "Claude Code", Argv: []string{"claude-code-acp"}},
	{ID: "codex", Name: "Codex", Argv: []string{"codex-acp"}},
	{ID: "opencode", Name: "OpenCode", Argv: []string{"opencode", "acp"}},
	{ID: "kimi", Name: "Kimi", Argv: []string{"kimi", "acp"}},
	{ID: "qwen", Name: "Qwen", Argv: []string{"qwen", "--experimental-acp"}},
	{ID: "gemini", Name: "Gemini", Argv: []string{"gemini", "--acp"}},
}

// Commands returns the local ACP mounts supported by Orb.
func Commands() []Command {
	out := make([]Command, len(catalog))
	for i, command := range catalog {
		out[i] = command
		out[i].Argv = append([]string(nil), command.Argv...)
	}
	return out
}

// searchDirs lists directories a Finder-launched app should still look in.
// A GUI process inherits a minimal PATH, so the catalog binaries and the
// node they exec often live outside it.
func (c *Adapter) searchDirs() []string {
	home := c.cfg.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "bin"),
			filepath.Join(home, ".opencode", "bin"),
			filepath.Join(home, ".kimi-code", "bin"),
			filepath.Join(home, ".claude", "local"),
		)
		dirs = append(dirs, nvmBins(home)...)
	}
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	return dedupDirs(dirs)
}

func nvmBins(home string) []string {
	matches, err := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin"))
	if err != nil || len(matches) == 0 {
		return nil
	}
	sort.Slice(matches, func(i, j int) bool {
		return versionLess(nodeVersion(matches[j]), nodeVersion(matches[i]))
	})
	return matches
}

func nodeVersion(bin string) string {
	return filepath.Base(filepath.Dir(bin))
}

func versionLess(a, b string) bool {
	ap := versionParts(a)
	bp := versionParts(b)
	n := len(ap)
	if len(bp) > n {
		n = len(bp)
	}
	for i := 0; i < n; i++ {
		var av, bv int
		if i < len(ap) {
			av = ap[i]
		}
		if i < len(bp) {
			bv = bp[i]
		}
		if av != bv {
			return av < bv
		}
	}
	return false
}

func versionParts(v string) []int {
	v = strings.TrimPrefix(v, "v")
	bits := strings.Split(v, ".")
	out := make([]int, 0, len(bits))
	for _, b := range bits {
		n, err := strconv.Atoi(b)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func dedupDirs(dirs []string) []string {
	seen := make(map[string]struct{}, len(dirs))
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	return out
}

func (c *Adapter) look(name string) (string, bool) {
	if name == "" || strings.ContainsRune(name, os.PathSeparator) {
		return "", false
	}
	for _, dir := range c.searchDirs() {
		p := filepath.Join(dir, name)
		if executable(p) {
			return p, true
		}
	}
	return "", false
}

func executable(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	return st.Mode()&0o111 != 0
}

// resolveArgv returns argv with its program replaced by an absolute path.
func (c *Adapter) resolveArgv(argv []string) ([]string, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, errMissing
	}
	bin := argv[0]
	if filepath.IsAbs(bin) {
		if executable(bin) {
			return append([]string{}, argv...), nil
		}
		return nil, errMissing
	}
	found, ok := c.look(bin)
	if !ok {
		return nil, errMissing
	}
	out := make([]string, len(argv))
	copy(out, argv)
	out[0] = found
	return out, nil
}

// childEnv is the process environment with host-session variables removed
// and PATH replaced by the directories a GUI launch can actually see.
func (c *Adapter) childEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	path := strings.Join(c.searchDirs(), string(os.PathListSeparator))
	out := make([]string, 0, len(base)+1)
	for _, e := range base {
		k, _, ok := strings.Cut(e, "=")
		if !ok || scrubKey(k) || k == "PATH" {
			continue
		}
		out = append(out, e)
	}
	out = append(out, "PATH="+path)
	return out
}

func scrubKey(k string) bool {
	return k == "CLAUDECODE" || k == "ELECTRON_RUN_AS_NODE" || strings.HasPrefix(k, "CLAUDE_CODE_")
}
