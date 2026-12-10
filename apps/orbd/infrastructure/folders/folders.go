// Package folders gives the Main Agent a read-only look into the user's
// folders, so it names projects and finds their icons itself (ADR 023).
// It serves only folders inside the user's home, never secrets, and bounds
// how much one call returns.
package folders

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"orb.local/core/agent"
)

const (
	maxEntries   = 300
	maxTextBytes = 16 << 10
)

// errOutside is the one sentence the model gets for a path it may not read.
var errOutside = errors.New("that path is outside the folders Orb may look in")

// Folders reads under Home. An empty Home is the user's home folder.
type Folders struct {
	Home string
}

var _ agent.Folders = Folders{}

// skipped folders are listed but not walked into: they are large and say
// nothing about what a project is.
var skipped = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "DerivedData": true, ".build": true,
	"dist": true, "target": true, ".next": true, ".venv": true, "__pycache__": true, ".cache": true,
}

// private names are never listed or read.
func private(name string) bool {
	n := strings.ToLower(name)
	switch {
	case n == ".ssh" || n == ".gnupg" || n == ".aws" || n == ".kube" || n == ".docker" || n == "keychains" || n == "cookies":
		return true
	case strings.HasPrefix(n, ".env") || strings.HasPrefix(n, "id_rsa") || strings.HasPrefix(n, "id_ed25519"):
		return true
	case strings.HasSuffix(n, ".pem") || strings.HasSuffix(n, ".key") || strings.HasSuffix(n, ".p12") || strings.HasSuffix(n, ".keychain-db"):
		return true
	case strings.Contains(n, "credential") || strings.Contains(n, "secret") || strings.Contains(n, "token"):
		return true
	}
	return false
}

func (f Folders) home() (string, error) {
	home := f.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", errOutside
		}
		home = h
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	return home, nil
}

// resolve checks a path: absolute, inside home after symlinks, with no
// private part and nothing under ~/Library.
func (f Folders) resolve(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("give an absolute path")
	}
	home, err := f.home()
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", errors.New("that path does not exist")
	}
	rel, err := filepath.Rel(home, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errOutside
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if parts[0] == "Library" {
		return "", errOutside
	}
	for _, p := range parts {
		if private(p) {
			return "", errOutside
		}
	}
	return real, nil
}

// List returns what is under dir, depth levels deep, breadth first, at most
// maxEntries entries.
func (f Folders) List(ctx context.Context, dir string, depth int) ([]agent.FolderEntry, error) {
	root, err := f.resolve(dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, errors.New("that path is not a folder")
	}
	depth = min(max(depth, 1), 3)
	out := []agent.FolderEntry{}
	level := []string{root}
	for d := 0; d < depth && len(level) > 0; d++ {
		var next []string
		for _, folder := range level {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			entries, err := os.ReadDir(folder)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if private(e.Name()) || e.Type()&fs.ModeSymlink != 0 {
					continue
				}
				full := filepath.Join(folder, e.Name())
				entry := agent.FolderEntry{Path: full, Dir: e.IsDir()}
				if !e.IsDir() {
					if info, err := e.Info(); err == nil {
						entry.Size = info.Size()
					}
				} else if !skipped[e.Name()] {
					next = append(next, full)
				}
				out = append(out, entry)
				if len(out) == maxEntries {
					return out, nil
				}
			}
		}
		level = next
	}
	return out, nil
}

// ReadText returns the start of a text file, up to maxTextBytes.
func (f Folders) ReadText(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	real, err := f.resolve(path)
	if err != nil {
		return "", err
	}
	file, err := os.Open(real)
	if err != nil {
		return "", errors.New("that file cannot be read")
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("that path is not a file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxTextBytes))
	if err != nil {
		return "", errors.New("that file cannot be read")
	}
	// The limit may cut the last character; up to three trailing bytes of
	// it do not make the file binary.
	text := data
	for i := 0; i < 3 && len(text) > 0 && !utf8.Valid(text); i++ {
		text = text[:len(text)-1]
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(text) {
		return "", errors.New("that file is not text")
	}
	return string(data), nil
}
