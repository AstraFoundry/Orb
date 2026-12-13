package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// ErrOutside is a path that leaves the plugin folder.
var ErrOutside = errors.New("path escapes the plugin folder")

const maxFileBytes = 1 << 20

// RelPath is a path inside a plugin folder. ".." and absolute paths fail.
func RelPath(name string) (string, error) {
	return cleanRel(name)
}

func cleanRel(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") {
		return "", fmt.Errorf("%w", ErrOutside)
	}
	if strings.HasPrefix(name, "/") || path.IsAbs(name) {
		return "", fmt.Errorf("%w", ErrOutside)
	}
	if len(name) >= 2 && name[1] == ':' {
		return "", fmt.Errorf("%w", ErrOutside)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("%w", ErrOutside)
		}
	}
	clean := path.Clean(name)
	if clean == "." {
		return ".", nil
	}
	if !fs.ValidPath(clean) {
		return "", fmt.Errorf("%w", ErrOutside)
	}
	return clean, nil
}

func readInside(fsys fs.FS, name string) ([]byte, error) {
	return readLimited(fsys, name, maxFileBytes)
}

func readLimited(fsys fs.FS, name string, limit int) ([]byte, error) {
	rel, err := cleanRel(name)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return nil, fmt.Errorf("%w", ErrOutside)
	}
	if err := linksStay(fsys, rel, 0); err != nil {
		return nil, err
	}
	info, err := fs.Stat(fsys, rel)
	if err != nil {
		return nil, fmt.Errorf("plugin: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("plugin: %s is a directory", rel)
	}
	if limit > 0 && info.Size() > int64(limit) {
		return nil, fmt.Errorf("plugin: %s is larger than %d bytes", rel, limit)
	}
	data, err := fs.ReadFile(fsys, rel)
	if err != nil {
		return nil, fmt.Errorf("plugin: %w", err)
	}
	if limit > 0 && len(data) > limit {
		return nil, fmt.Errorf("plugin: %s is larger than %d bytes", rel, limit)
	}
	return data, nil
}

func statInside(fsys fs.FS, name string) (fs.FileInfo, error) {
	rel, err := cleanRel(name)
	if err != nil {
		return nil, err
	}
	if err := linksStay(fsys, rel, 0); err != nil {
		return nil, err
	}
	info, err := fs.Stat(fsys, rel)
	if err != nil {
		return nil, fmt.Errorf("plugin: %w", err)
	}
	return info, nil
}

// linksStay rejects a symlink whose target leaves the folder. A filesystem
// without ReadLinkFS has no symlinks to follow (fstest.MapFS).
func linksStay(fsys fs.FS, name string, depth int) error {
	if name == "." || name == "" {
		return nil
	}
	if depth > 8 {
		return fmt.Errorf("%w", ErrOutside)
	}
	rfs, ok := fsys.(fs.ReadLinkFS)
	if !ok {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		info, err := rfs.Lstat(cur)
		if err != nil {
			return fmt.Errorf("plugin: %w", err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		target, err := rfs.ReadLink(cur)
		if err != nil {
			return fmt.Errorf("plugin: %w", err)
		}
		target = strings.ReplaceAll(target, "\\", "/")
		if path.IsAbs(target) || strings.HasPrefix(target, "/") {
			return fmt.Errorf("%w", ErrOutside)
		}
		parent := path.Dir(cur)
		if parent == "." {
			parent = ""
		}
		resolved := path.Clean(path.Join(parent, target))
		if resolved == ".." || strings.HasPrefix(resolved, "../") || strings.HasPrefix(resolved, "/") {
			return fmt.Errorf("%w", ErrOutside)
		}
		if err := linksStay(fsys, resolved, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func asProblem(file string, err error) (string, string) {
	if errors.Is(err, ErrOutside) {
		return "Keep this path inside the plugin folder.", "Use a relative path with no .. and no symlink that leaves the folder."
	}
	if errors.Is(err, fs.ErrNotExist) {
		return file + " is not in the plugin folder.", "Add the file, or fix the path."
	}
	var message = err.Error()
	message = strings.TrimPrefix(message, "plugin: ")
	return "Could not read " + file + ".", message
}
