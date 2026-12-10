package project

import (
	"path"
	"strings"
)

// IconExt reports whether a file is an image the shell can show. It only
// checks a file the superagent chose; finding the icon is the superagent's
// job (it looks in the project's folders itself), never a list of
// well-known paths here.
func IconExt(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".svg", ".jpg", ".jpeg", ".webp", ".ico", ".gif":
		return true
	}
	return false
}
