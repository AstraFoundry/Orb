package mcpicon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"orb.local/core/domain"
)

// Cache stores resolved icons under Dir, keyed by connector id and a hash of
// the icons initialize declared. A server that cannot be asked again still
// has its last file.
type Cache struct {
	Dir string
	Log *slog.Logger
}

type storedIcons struct {
	Icons []domain.Icon `json:"icons"`
}

// Icons returns the cached resolution of declared, fetching whatever is missing.
func (c *Cache) Icons(ctx context.Context, id string, src Source, declared []Declared) []domain.Icon {
	hash := declaredHash(declared)
	if c != nil && c.Dir != "" {
		if icons, ok := c.read(c.hashPath(id, hash)); ok {
			return icons
		}
	}
	icons := Resolve(ctx, src, declared)
	if c != nil && c.Dir != "" {
		if err := c.write(id, hash, icons); err != nil && c.Log != nil {
			c.Log.Debug("connector icon cache", "connector", id, "err", "write failed")
		}
	}
	return cloneIcons(icons)
}

// Last returns the most recent resolved icons for id, or nil when there are none.
func (c *Cache) Last(id string) []domain.Icon {
	if c == nil || c.Dir == "" || id == "" {
		return nil
	}
	icons, ok := c.read(filepath.Join(c.dir(id), "latest.json"))
	if !ok {
		return nil
	}
	return icons
}

func (c *Cache) hashPath(id, hash string) string {
	return filepath.Join(c.dir(id), hash+".json")
}

func (c *Cache) dir(id string) string {
	return filepath.Join(c.Dir, segment(id))
}

func (c *Cache) read(path string) ([]domain.Icon, bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var file storedIcons
	if json.Unmarshal(body, &file) != nil || !validCached(file.Icons) {
		return nil, false
	}
	return cloneIcons(file.Icons), true
}

func (c *Cache) write(id, hash string, icons []domain.Icon) error {
	body, err := json.Marshal(storedIcons{Icons: icons})
	if err != nil {
		return err
	}
	body = append(body, '\n')
	if err := writeFile(c.hashPath(id, hash), body); err != nil {
		return err
	}
	return writeFile(filepath.Join(c.dir(id), "latest.json"), body)
}

func writeFile(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func validCached(icons []domain.Icon) bool {
	for _, icon := range icons {
		if icon.Theme != "" && icon.Theme != "light" && icon.Theme != "dark" {
			return false
		}
		if len(icon.Sizes) > 16 {
			return false
		}
		for _, size := range icon.Sizes {
			if len(size) == 0 || len(size) > 32 {
				return false
			}
		}
		mime, blob, reason := parseData(icon.Src)
		if reason != "" {
			return false
		}
		got, ok := acceptBytes(icon.MimeType, mime, blob)
		if !ok || got != icon.MimeType || icon.Src != dataURI(got, blob) {
			return false
		}
	}
	return true
}

func declaredHash(list []Declared) string {
	canon := make([]Declared, len(list))
	for i, icon := range list {
		icon.Src = strings.TrimSpace(icon.Src)
		icon.MimeType = canonicalMIME(icon.MimeType)
		icon.Theme = strings.ToLower(strings.TrimSpace(icon.Theme))
		icon.Sizes = sizesOf(icon.Sizes)
		if icon.Sizes == nil {
			icon.Sizes = []string{}
		}
		canon[i] = icon
	}
	body, _ := json.Marshal(canon)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func segment(id string) string {
	sum := sha256.Sum256([]byte(id))
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := b.String()
	if len(name) > 48 {
		name = name[:48]
	}
	if name == "" {
		name = "connector"
	}
	return name + "-" + hex.EncodeToString(sum[:6])
}

func cloneIcons(in []domain.Icon) []domain.Icon {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.Icon, len(in))
	for i, icon := range in {
		icon.Sizes = append([]string(nil), icon.Sizes...)
		out[i] = icon
	}
	return out
}
