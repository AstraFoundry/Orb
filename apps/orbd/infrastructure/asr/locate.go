package asr

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// ArionWorker is Arion's bundled speech.cpp worker, reused when Orb has none.
const ArionWorker = "/Applications/Arion.app/Contents/Resources/asr/speech"

// OrbWorker is a production Orb.app bundle resource.
const OrbWorker = "/Applications/Orb.app/Contents/Resources/asr/speech"

// Locate returns the first worker in candidates that is a regular file.
func Locate(candidates []string) string {
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return path
		}
	}
	return ""
}

// Candidates is where Orb looks for speech.cpp: its own bundle and the dev
// bundle, then a worker staged beside the source tree, then Arion's bundle.
func Candidates() []string {
	var out []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		out = append(out,
			filepath.Join(dir, "asr", "speech"),
			filepath.Join(dir, "..", "Resources", "asr", "speech"),
		)
	}
	out = append(out, OrbWorker)
	if root := repoRoot(); root != "" {
		desktop := filepath.Join(root, "apps", "desktop")
		out = append(out,
			filepath.Join(desktop, ".mygo", "dev", "darwin-arm64", "Orb Dev.app", "Contents", "Resources", "asr", "speech"),
			filepath.Join(desktop, "build", "darwin-arm64", "Orb.app", "Contents", "Resources", "asr", "speech"),
			filepath.Join(desktop, "resources", runtime.GOOS+"-"+runtime.GOARCH, "asr", "speech"),
		)
	}
	out = append(out, ArionWorker)
	return out
}

// Find is the worker Orb would launch.
func Find() string { return Locate(Candidates()) }

func repoRoot() string {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		starts = append(starts, filepath.Dir(exe))
	}
	for _, start := range starts {
		dir := start
		for range 12 {
			if _, err := os.Stat(filepath.Join(dir, "apps", "desktop", "mygo.json")); err == nil {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}

// Look resolves a worker path to an executable.
func Look(path string) (string, error) {
	resolved, err := exec.LookPath(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}
