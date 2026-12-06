package bootstrap

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// agentPath is PATH extended with where agent CLIs install themselves, since
// an app launched from Finder starts with a minimal PATH.
func agentPath() string {
	home, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "bin"),
		filepath.Join(home, ".opencode", "bin"),
		filepath.Join(home, ".kimi-code", "bin"),
		"/opt/homebrew/bin", "/usr/local/bin",
	}
	nvm, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin"))
	sort.Sort(sort.Reverse(sort.StringSlice(nvm)))
	dirs = append(dirs, nvm...)
	return strings.Join(append(dirs, os.Getenv("PATH")), string(os.PathListSeparator))
}

// lookPath finds a command on the extended PATH.
func lookPath(name string) string {
	for _, d := range filepath.SplitList(agentPath()) {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}
