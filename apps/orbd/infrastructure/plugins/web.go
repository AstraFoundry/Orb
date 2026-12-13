package plugins

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/surface"
)

// PluginCSP is the policy for a plugin web entry (ui-contract §3.2).
// frame-ancestors allows the desktop shell, which is served at mygo://localhost/.
const PluginCSP = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'none'; frame-ancestors mygo://localhost"

func (m *Manager) webPath(id domain.PluginID, n int, rel string) string {
	rel = filepath.ToSlash(rel)
	sig := m.sign(id, n, rel)
	return "/surface/plugin/" + string(id) + "/" + strconv.Itoa(n) + "/" + rel + "?sig=" + sig
}

func (m *Manager) sign(id domain.PluginID, n int, rel string) string {
	mac := hmac.New(sha256.New, m.key)
	_, _ = mac.Write([]byte(string(id) + "/" + strconv.Itoa(n) + "/" + rel))
	return hex.EncodeToString(mac.Sum(nil))
}

func (m *Manager) signatureOK(id domain.PluginID, n int, rel, sig string) bool {
	want := m.sign(id, n, rel)
	got, err := hex.DecodeString(sig)
	expected, err2 := hex.DecodeString(want)
	if err != nil || err2 != nil || len(got) != len(expected) {
		return false
	}
	return hmac.Equal(got, expected)
}

// Handler adapts ServeHTTP to net/http.
func (m *Manager) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m != nil {
			m.ServeHTTP(w, r)
		}
	})
}

// ServeHTTP handles /surface/plugin/ and /surface/plugin-mcp/.
// handled is false when the path belongs to another route.
func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) bool {
	if m == nil || r.Method != http.MethodGet && r.Method != http.MethodPost {
		return false
	}
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/surface/plugin-mcp/"), strings.HasPrefix(path, "/plugin-mcp/"):
		m.servePluginMCP(w, r)
		return true
	case strings.HasPrefix(path, "/surface/plugin/"):
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return true
		}
		m.serveEntry(w, r)
		return true
	default:
		return false
	}
}

func (m *Manager) serveEntry(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/surface/plugin/")
	parts := strings.Split(rest, "/")
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" {
		http.NotFound(w, r)
		return
	}
	id := domain.PluginID(parts[0])
	n, err := strconv.Atoi(parts[1])
	if err != nil || n <= 0 {
		http.NotFound(w, r)
		return
	}
	rel := strings.Join(parts[2:], "/")
	if rel == "" || strings.Contains(rel, "..") || filepath.IsAbs(rel) {
		http.NotFound(w, r)
		return
	}
	sig := r.URL.Query().Get("sig")
	if !m.signatureOK(id, n, rel, sig) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	m.mu.Lock()
	st := m.state.Plugins[id]
	liveN := st.Live
	declared := m.entryDeclaredLocked(id, rel)
	m.mu.Unlock()
	if liveN != n || !declared {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	file := filepath.Join(m.archiveDir(id, n), filepath.FromSlash(rel))
	data, err := os.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := surface.ValidateDynamicAsset(data); err != nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Security-Policy", PluginCSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (m *Manager) entryDeclaredLocked(id domain.PluginID, rel string) bool {
	live := m.running[id]
	if live == nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	for _, page := range live.manifest.Contributes.Pages {
		if page.Entry != "" && filepath.ToSlash(page.Entry) == rel {
			return true
		}
	}
	for _, block := range live.manifest.Contributes.Blocks {
		if block.Entry != "" && filepath.ToSlash(block.Entry) == rel {
			return true
		}
	}
	return false
}
