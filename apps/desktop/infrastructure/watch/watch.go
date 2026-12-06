// Package watch fingerprints URLs and directory trees for Orb's triggers.
// A repeat call reports the changed region (page text) or the changed files.
package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/desktop/infrastructure/datapath"
)

const (
	userAgent    = "Orb/0.1"
	maxBody      = 2 << 20
	excerptRunes = 280
	defaultFiles = 2000
	defaultDepth = 8
)

var (
	scriptRE = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	styleRE  = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	tagRE    = regexp.MustCompile(`(?s)<[^>]+>`)
	spaceRE  = regexp.MustCompile(`\s+`)
)

// Watcher observes pages and paths. It remembers the previous observation
// under <data>/watch-state.json so the next call can describe what changed.
type Watcher struct {
	// DataDir overrides the data directory. Tests pass a temp dir.
	DataDir  string
	Client   *http.Client
	MaxFiles int
	MaxDepth int

	mu sync.Mutex
}

type watchState struct {
	URLs  map[string]string              `json:"urls"`
	Paths map[string]map[string]fileSnap `json:"paths"`
}

type fileSnap struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"`
}

type fileInfo struct {
	rel   string
	size  int64
	mtime int64
}

// Fingerprint returns a content hash and a short excerpt.
// watch-url fetches the page (20s timeout, User-Agent Orb/0.1) and hashes
// its readable text. watch-path hashes file names, sizes, and modification
// times, bounded by MaxFiles and MaxDepth.
func (w *Watcher) Fingerprint(ctx context.Context, kind domain.TriggerKind, spec string) (string, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	switch kind {
	case domain.TriggerWatchURL:
		return w.fingerprintURL(ctx, spec)
	case domain.TriggerWatchPath:
		return w.fingerprintPath(ctx, spec)
	default:
		return "", "", fmt.Errorf("watch: %s is not a watch trigger", kind)
	}
}

func (w *Watcher) fingerprintURL(ctx context.Context, spec string) (string, string, error) {
	u, err := url.Parse(spec)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", fmt.Errorf("watch: %q is not an http(s) URL", spec)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec, nil)
	if err != nil {
		return "", "", fmt.Errorf("watch: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := w.client().Do(req)
	if err != nil {
		return "", "", fmt.Errorf("watch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("watch: %s returned HTTP %d", spec, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", "", fmt.Errorf("watch: %w", err)
	}
	text := readable(string(body))
	sum := hash(text)
	w.mu.Lock()
	defer w.mu.Unlock()
	state, err := w.load()
	if err != nil {
		return "", "", err
	}
	prev, ok := state.URLs[spec]
	excerpt := changedText(prev, text, ok)
	if state.URLs == nil {
		state.URLs = map[string]string{}
	}
	state.URLs[spec] = text
	if err := w.save(state); err != nil {
		return "", "", err
	}
	return sum, excerpt, nil
}

func (w *Watcher) fingerprintPath(ctx context.Context, spec string) (string, string, error) {
	spec, err := expand(spec)
	if err != nil {
		return "", "", err
	}
	maxFiles, maxDepth := w.limits()
	files, err := walkFiles(ctx, spec, maxFiles, maxDepth)
	if err != nil {
		return "", "", err
	}
	sum := hashFiles(files)
	w.mu.Lock()
	defer w.mu.Unlock()
	state, err := w.load()
	if err != nil {
		return "", "", err
	}
	prev, seen := state.Paths[spec]
	excerpt := ""
	if seen {
		excerpt = changedFiles(prev, files)
	}
	if state.Paths == nil {
		state.Paths = map[string]map[string]fileSnap{}
	}
	next := make(map[string]fileSnap, len(files))
	for _, f := range files {
		next[f.rel] = fileSnap{Size: f.size, Mtime: f.mtime}
	}
	state.Paths[spec] = next
	if err := w.save(state); err != nil {
		return "", "", err
	}
	return sum, excerpt, nil
}

func (w *Watcher) client() *http.Client {
	if w.Client != nil {
		return w.Client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (w *Watcher) limits() (int, int) {
	files, depth := w.MaxFiles, w.MaxDepth
	if files <= 0 {
		files = defaultFiles
	}
	if depth <= 0 {
		depth = defaultDepth
	}
	return files, depth
}

func (w *Watcher) statePath() (string, error) {
	dir := w.DataDir
	if dir == "" {
		var err error
		dir, err = datapath.Dir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "watch-state.json"), nil
}

func (w *Watcher) load() (watchState, error) {
	path, err := w.statePath()
	if err != nil {
		return watchState{}, err
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return watchState{}, nil
	}
	if err != nil {
		return watchState{}, fmt.Errorf("watch: %w", err)
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return watchState{}, nil
	}
	var state watchState
	if err := json.Unmarshal(b, &state); err != nil {
		return watchState{}, fmt.Errorf("watch: %w", err)
	}
	return state, nil
}

func (w *Watcher) save(state watchState) error {
	path, err := w.statePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("watch: %w", err)
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("watch: %w", err)
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("watch: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("watch: %w", err)
	}
	return nil
}

func readable(raw string) string {
	raw = scriptRE.ReplaceAllString(raw, " ")
	raw = styleRE.ReplaceAllString(raw, " ")
	raw = tagRE.ReplaceAllString(raw, " ")
	raw = html.UnescapeString(raw)
	return strings.TrimSpace(spaceRE.ReplaceAllString(raw, " "))
}

func changedText(prev, next string, hadPrev bool) string {
	if !hadPrev {
		return clip(next, excerptRunes)
	}
	if prev == next {
		return ""
	}
	pr, nr := []rune(prev), []rune(next)
	i := 0
	for i < len(pr) && i < len(nr) && pr[i] == nr[i] {
		i++
	}
	if i >= len(nr) {
		return clip("removed: "+string(pr[i:]), excerptRunes)
	}
	return clip(string(nr[i:]), excerptRunes)
}

func changedFiles(prev map[string]fileSnap, files []fileInfo) string {
	next := map[string]fileInfo{}
	for _, f := range files {
		next[f.rel] = f
	}
	var parts []string
	var names []string
	for name := range next {
		names = append(names, name)
	}
	for name := range prev {
		if _, ok := next[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		old, had := prev[name]
		cur, has := next[name]
		switch {
		case has && !had:
			parts = append(parts, "added "+name)
		case had && !has:
			parts = append(parts, "removed "+name)
		case had && has && (old.Size != cur.size || old.Mtime != cur.mtime):
			parts = append(parts, "changed "+name)
		}
	}
	return clip(strings.Join(parts, ", "), excerptRunes)
}

func walkFiles(ctx context.Context, root string, maxFiles, maxDepth int) ([]fileInfo, error) {
	info, err := os.Lstat(root)
	if err != nil {
		return nil, fmt.Errorf("watch: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("watch: %s is a symlink", root)
	}
	if !info.IsDir() {
		return []fileInfo{{rel: filepath.Base(root), size: info.Size(), mtime: info.ModTime().UnixNano()}}, nil
	}
	var out []fileInfo
	var rec func(dir string, depth int) error
	rec = func(dir string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(out) >= maxFiles {
			return nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			if len(out) >= maxFiles {
				return nil
			}
			name := e.Name()
			if name == ".git" || name == "node_modules" {
				continue
			}
			path := filepath.Join(dir, name)
			st, err := os.Lstat(path)
			if err != nil || st.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if st.IsDir() {
				if depth+1 >= maxDepth {
					continue
				}
				if err := rec(path, depth+1); err != nil {
					return err
				}
				continue
			}
			if !st.Mode().IsRegular() {
				continue
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				continue
			}
			out = append(out, fileInfo{rel: filepath.ToSlash(rel), size: st.Size(), mtime: st.ModTime().UnixNano()})
		}
		return nil
	}
	if err := rec(root, 0); err != nil {
		return nil, fmt.Errorf("watch: %w", err)
	}
	return out, nil
}

func hashFiles(files []fileInfo) string {
	sorted := append([]fileInfo(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].rel < sorted[j].rel })
	h := sha256.New()
	for _, f := range sorted {
		fmt.Fprintf(h, "%s\t%d\t%d\n", f.rel, f.size, f.mtime)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func expand(path string) (string, error) {
	if strings.HasPrefix(path, "~/") || path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("watch: %w", err)
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.Join(home, path[2:])
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("watch: %w", err)
	}
	return abs, nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

var _ interface {
	Fingerprint(context.Context, domain.TriggerKind, string) (string, string, error)
} = (*Watcher)(nil)
