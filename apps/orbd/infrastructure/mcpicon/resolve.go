// Package mcpicon reads an MCP server's icons and keeps only the ones that
// pass the spec's checks (2025-11-25, "Icon"). Accepted icons are base64
// data: URIs. Rejected ones are dropped.
package mcpicon

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"orb.local/core/domain"
)

const (
	maxIconBytes = 256 << 10
	maxIconEdge  = 1024
	fetchTimeout = 5 * time.Second
	maxRedirects = 5
)

var (
	errTooBig   = errors.New("icon exceeds 256 KiB")
	errRedirect = errors.New("redirect changes scheme or origin")

	svgScript  = regexp.MustCompile(`(?i)<\s*script\b`)
	svgForeign = regexp.MustCompile(`(?i)<\s*foreignobject\b`)
	svgOnAttr  = regexp.MustCompile(`(?i)(?:^|[\s/])on[a-z][a-z0-9]*\s*=`)
)

// Declared is one icon as initialize reported it, before any fetch.
type Declared struct {
	Src      string   `json:"src"`
	MimeType string   `json:"mimeType,omitempty"`
	Sizes    []string `json:"sizes,omitempty"`
	Theme    string   `json:"theme,omitempty"`
}

// Source is the server an icon was declared by. Client is optional; tests
// pass an httptest client. The fetch never sends cookies or Authorization.
type Source struct {
	ID        string
	Transport string
	ServerURL string
	Client    *http.Client
	Log       *slog.Logger
}

// Resolve checks every declared icon. The result keeps sizes and theme and
// is safe to put on State. Icons that fail a check are omitted.
func Resolve(ctx context.Context, src Source, declared []Declared) []domain.Icon {
	if len(declared) == 0 {
		return nil
	}
	out := make([]domain.Icon, 0, len(declared))
	for _, icon := range declared {
		got, ok := resolveOne(ctx, src, icon)
		if !ok {
			continue
		}
		out = append(out, got)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveOne(ctx context.Context, src Source, icon Declared) (domain.Icon, bool) {
	theme, ok := themeOf(icon.Theme)
	if !ok {
		src.drop("theme")
		return domain.Icon{}, false
	}
	declaredMIME := canonicalMIME(icon.MimeType)
	if strings.TrimSpace(icon.MimeType) != "" && !allowedMIME(declaredMIME) {
		src.drop("mime")
		return domain.Icon{}, false
	}
	raw := strings.TrimSpace(icon.Src)
	if raw == "" {
		src.drop("scheme")
		return domain.Icon{}, false
	}
	var blob []byte
	var embedded string
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		var reason string
		embedded, blob, reason = parseData(raw)
		if reason != "" {
			src.drop(reason)
			return domain.Icon{}, false
		}
	} else if !httpsAllowed(src, raw) {
		src.drop(httpsReason(src, raw))
		return domain.Icon{}, false
	} else {
		var err error
		blob, err = fetchIcon(ctx, src.Client, raw)
		if err != nil {
			src.drop(fetchReason(err))
			return domain.Icon{}, false
		}
	}
	mime, ok := acceptBytes(declaredMIME, embedded, blob)
	if !ok {
		src.drop(byteReason(declaredMIME, embedded, blob))
		return domain.Icon{}, false
	}
	return domain.Icon{
		Src:      dataURI(mime, blob),
		MimeType: mime,
		Sizes:    sizesOf(icon.Sizes),
		Theme:    theme,
	}, true
}

func (s Source) drop(reason string) {
	if s.Log == nil {
		return
	}
	s.Log.Debug("connector icon dropped", "connector", s.ID, "reason", reason)
}

func themeOf(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", true
	case "light":
		return "light", true
	case "dark":
		return "dark", true
	default:
		return "", false
	}
}

func sizesOf(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, size := range in {
		size = strings.TrimSpace(size)
		if size != "" {
			out = append(out, size)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func canonicalMIME(raw string) string {
	mime := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	if mime == "image/jpg" {
		return "image/jpeg"
	}
	return mime
}

func allowedMIME(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/svg+xml":
		return true
	default:
		return false
	}
}

func dataURI(mime string, blob []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(blob)
}

func parseData(raw string) (mime string, blob []byte, reason string) {
	const prefix = "data:"
	if len(raw) < len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", nil, "scheme"
	}
	meta, payload, ok := strings.Cut(raw[len(prefix):], ",")
	if !ok {
		return "", nil, "scheme"
	}
	parts := strings.Split(meta, ";")
	mime = canonicalMIME(parts[0])
	encoded := false
	for _, part := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			encoded = true
		}
	}
	if !encoded {
		return "", nil, "scheme"
	}
	payload = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t', ' ':
			return -1
		default:
			return r
		}
	}, payload)
	if len(payload) > base64.StdEncoding.EncodedLen(maxIconBytes) {
		return "", nil, "size"
	}
	blob, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(blob) == 0 {
		return "", nil, "type"
	}
	if len(blob) > maxIconBytes {
		return "", nil, "size"
	}
	return mime, blob, ""
}

func httpsAllowed(src Source, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if !remoteTransport(src.Transport) {
		return true
	}
	return sameServer(src.ServerURL, u)
}

func httpsReason(src Source, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return "scheme"
	}
	if u.User != nil {
		return "userinfo"
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return "scheme"
	}
	if remoteTransport(src.Transport) && !sameServer(src.ServerURL, u) {
		return "origin"
	}
	return "scheme"
}

func remoteTransport(transport string) bool {
	switch strings.ToLower(strings.TrimSpace(transport)) {
	case "http", "sse", "remote":
		return true
	default:
		return false
	}
}

func sameServer(server string, icon *url.URL) bool {
	srv, err := url.Parse(strings.TrimSpace(server))
	if err != nil || srv.Host == "" {
		return false
	}
	return sameOrigin(srv, icon)
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	if !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	return portOf(a) == portOf(b)
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func fetchReason(err error) string {
	switch {
	case errors.Is(err, errTooBig):
		return "size"
	case errors.Is(err, errRedirect):
		return "redirect"
	default:
		return "fetch"
	}
}

func fetchIcon(ctx context.Context, base *http.Client, raw string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/webp,image/svg+xml,*/*;q=0.1")
	resp, err := iconClient(base).Do(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("icon fetch failed")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxIconBytes {
		return nil, errTooBig
	}
	return body, nil
}

func iconClient(base *http.Client) *http.Client {
	var transport http.RoundTripper
	if base != nil {
		transport = base.Transport
	}
	return &http.Client{
		Timeout:       fetchTimeout,
		Jar:           nil,
		Transport:     stripTransport{base: transport},
		CheckRedirect: redirectCheck,
	}
}

type stripTransport struct{ base http.RoundTripper }

func (s stripTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Del("Authorization")
	clone.Header.Del("Cookie")
	clone.Header.Del("Proxy-Authorization")
	base := s.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func redirectCheck(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if !sameOrigin(via[len(via)-1].URL, req.URL) {
		return errRedirect
	}
	req.Header.Del("Authorization")
	req.Header.Del("Cookie")
	req.Header.Del("Proxy-Authorization")
	return nil
}

func byteReason(declared, embedded string, blob []byte) string {
	sniffed := sniff(blob)
	if !allowedMIME(sniffed) {
		return "type"
	}
	if (declared != "" && canonicalMIME(declared) != sniffed) || (embedded != "" && canonicalMIME(embedded) != sniffed) {
		return "mime"
	}
	if sniffed == "image/svg+xml" {
		return "svg"
	}
	w, h, ok := dimensions(sniffed, blob)
	if !ok {
		return "type"
	}
	if w > maxIconEdge || h > maxIconEdge || w <= 0 || h <= 0 {
		return "dimensions"
	}
	return "type"
}

func acceptBytes(declared, embedded string, blob []byte) (string, bool) {
	if len(blob) == 0 || len(blob) > maxIconBytes {
		return "", false
	}
	sniffed := sniff(blob)
	if !allowedMIME(sniffed) {
		return "", false
	}
	if declared != "" && canonicalMIME(declared) != sniffed {
		return "", false
	}
	if embedded != "" && canonicalMIME(embedded) != sniffed {
		return "", false
	}
	switch sniffed {
	case "image/svg+xml":
		if !svgAllowed(blob) {
			return "", false
		}
	default:
		if !rasterOK(sniffed, blob) {
			return "", false
		}
	}
	return sniffed, true
}

func sniff(data []byte) string {
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png"
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return "image/jpeg"
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp"
	}
	if looksLikeSVG(data) {
		return "image/svg+xml"
	}
	return ""
}

func looksLikeSVG(data []byte) bool {
	head := data
	if bytes.HasPrefix(head, []byte{0xEF, 0xBB, 0xBF}) {
		head = head[3:]
	}
	probe := strings.TrimSpace(strings.ToLower(string(head)))
	if len(probe) > 512 {
		probe = probe[:512]
	}
	if strings.HasPrefix(probe, "<?xml") {
		if i := strings.Index(probe, "?>"); i >= 0 {
			probe = strings.TrimSpace(probe[i+2:])
		}
	}
	return strings.HasPrefix(probe, "<svg")
}

func rasterOK(mime string, data []byte) bool {
	w, h, ok := dimensions(mime, data)
	if !ok || w <= 0 || h <= 0 {
		return false
	}
	return w <= maxIconEdge && h <= maxIconEdge
}

func dimensions(mime string, data []byte) (int, int, bool) {
	reader := bytes.NewReader(data)
	var cfg image.Config
	var err error
	switch mime {
	case "image/png":
		cfg, err = png.DecodeConfig(reader)
	case "image/jpeg":
		cfg, err = jpeg.DecodeConfig(reader)
	case "image/webp":
		return webpSize(data)
	default:
		return 0, 0, false
	}
	if err != nil {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func webpSize(data []byte) (int, int, bool) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	rest := data[12:]
	for len(rest) >= 8 {
		tag := string(rest[0:4])
		size := int(binary.LittleEndian.Uint32(rest[4:8]))
		if size < 0 || size > len(rest)-8 {
			return 0, 0, false
		}
		payload := rest[8 : 8+size]
		switch tag {
		case "VP8X":
			if len(payload) < 10 {
				return 0, 0, false
			}
			w := 1 + int(payload[4]) + int(payload[5])<<8 + int(payload[6])<<16
			h := 1 + int(payload[7]) + int(payload[8])<<8 + int(payload[9])<<16
			return w, h, w > 0 && h > 0
		case "VP8 ":
			if len(payload) < 10 || payload[3] != 0x9d || payload[4] != 0x01 || payload[5] != 0x2a {
				return 0, 0, false
			}
			w := int(binary.LittleEndian.Uint16(payload[6:8])) & 0x3fff
			h := int(binary.LittleEndian.Uint16(payload[8:10])) & 0x3fff
			return w, h, w > 0 && h > 0
		case "VP8L":
			if len(payload) < 5 || payload[0] != 0x2f {
				return 0, 0, false
			}
			bits := binary.LittleEndian.Uint32(payload[1:5])
			w := int(bits&0x3fff) + 1
			h := int((bits>>14)&0x3fff) + 1
			return w, h, true
		}
		advance := 8 + size
		if size%2 == 1 {
			advance++
		}
		if advance > len(rest) {
			break
		}
		rest = rest[advance:]
	}
	return 0, 0, false
}

func svgAllowed(data []byte) bool {
	if svgRawBanned(data) {
		return false
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	seenRoot := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return seenRoot
		}
		if err != nil {
			return false
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		local := strings.ToLower(start.Name.Local)
		if local == "script" || local == "foreignobject" {
			return false
		}
		var width, height string
		for _, attr := range start.Attr {
			name := strings.ToLower(attr.Name.Local)
			if len(name) > 2 && strings.HasPrefix(name, "on") {
				return false
			}
			if name == "href" && !fragmentRef(attr.Value) {
				return false
			}
			if !seenRoot && local == "svg" {
				switch name {
				case "width":
					width = attr.Value
				case "height":
					height = attr.Value
				}
			}
		}
		if !seenRoot {
			if local != "svg" {
				return false
			}
			if edgeTooBig(width) || edgeTooBig(height) {
				return false
			}
			seenRoot = true
		}
	}
}

func svgRawBanned(data []byte) bool {
	lower := strings.ToLower(string(data))
	if strings.Contains(lower, "javascript:") || strings.Contains(lower, "<!doctype") || strings.Contains(lower, "<!entity") {
		return true
	}
	return svgScript.Match(data) || svgForeign.Match(data) || svgOnAttr.Match(data)
}

func fragmentRef(raw string) bool {
	raw = strings.TrimSpace(raw)
	return strings.HasPrefix(raw, "#") && !strings.ContainsAny(raw, "\r\n")
}

func edgeTooBig(raw string) bool {
	n, ok := pxLen(raw)
	return ok && n > maxIconEdge
}

func pxLen(raw string) (int, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, false
	}
	s = strings.TrimSuffix(s, "px")
	if strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz%") {
		return 0, false
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	if value > float64(maxIconEdge) {
		return maxIconEdge + 1, true
	}
	return int(math.Ceil(value)), true
}
